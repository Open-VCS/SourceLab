package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/loreauth"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/pquerna/otp/totp"
)

// TestOfficialLoreTLSDiscoveryPATClonePushAndScope is the host-side release
// lane for the native Lore path over TLS. It starts a real SourceLab server
// whose managed loreserver uses a generated CA and certificate, then drives the
// stock `lore` CLI from this test process (the host) exactly as a native client
// would:
//
//  1. OIDC discovery is fetched from the configured public URL, its issuer
//     matches that URL, and the token/device endpoints are present.
//  2. A SourceLab-issued PAT logs in with `--token-type lore` while the
//     generated CA is trusted through SSL_CERT_FILE. Certificate verification
//     is never disabled and a client without the CA cannot connect.
//  3. Clone, stage, commit, push, and pull/fetch move real content, checked
//     through a second clone and the SourceLab read API.
//  4. A read-only token may clone and pull but its push is refused; a
//     read-write token pushes the same repository.
//
// Gate:
//
//	SOURCELAB_TEST_LORE=/path/to/lore \
//	SOURCELAB_TEST_LORESERVER=/path/to/loreserver \
//	go test ./cmd/sourcelab -run TestOfficialLoreTLSDiscoveryPATClonePushAndScope -v
func TestOfficialLoreTLSDiscoveryPATClonePushAndScope(t *testing.T) {
	loreServer := os.Getenv("SOURCELAB_TEST_LORESERVER")
	loreCLI := os.Getenv("SOURCELAB_TEST_LORE")
	if loreServer == "" || loreCLI == "" {
		t.Skip("set SOURCELAB_TEST_LORESERVER and SOURCELAB_TEST_LORE to the pinned official Lore binaries")
	}
	requirePinnedLoreTools(t, loreCLI, loreServer)
	// The lane proves TLS verification with the generated CA. An ambient
	// insecure opt-in would defeat it, so refuse to run in that environment.
	for _, name := range []string{
		"SOURCELAB_LORE_TLS_INSECURE",
		"LORE_TLS_INSECURE",
		"LORE_INSECURE",
	} {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" && value != "0" && !strings.EqualFold(value, "false") {
			t.Fatalf("%s=%q disables certificate verification; unset it for the TLS E2E lane", name, value)
		}
	}

	const (
		orgID        = "33333333-3333-3333-3333-333333333333"
		projectID    = "44444444-4444-4444-4444-444444444444"
		legacySecret = "tls-e2e-integration-secret"
	)
	root := t.TempDir()
	dbPath := filepath.Join(root, "sourcelab.db")
	seedOrgProject(t, dbPath, orgID, projectID)

	// The managed child and the CLI must reach loopback directly. A CI proxy
	// environment must never intercept the local TLS/auth endpoints.
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")

	lorePort := freePort(t)
	healthPort := freePort(t)
	loreDataRoot := filepath.Join(root, "lore")
	// Drive production settings from a partial operator TOML, with the JWT
	// signing secret supplied only by the environment. Startup reconciles
	// this file before bringing up the unchanged official binaries.
	for _, name := range []string{
		"SOURCELAB_LORE_SERVER_BINARY", "SOURCELAB_LORE_DATA_ROOT", "SOURCELAB_LORE_BIND_HOST",
		"SOURCELAB_LORE_PORT", "SOURCELAB_LORE_HEALTH_PORT", "SOURCELAB_LORE_PUBLIC_URL",
		"SOURCELAB_LORE_EXPECTED_VERSION", "SOURCELAB_LORE_AUTH_URL",
		"SOURCELAB_LORE_AUTH_DISCOVERY_ISSUER", "SOURCELAB_LORE_AUTH_ISSUER",
		"SOURCELAB_LORE_AUTH_JWKS_URL", "SOURCELAB_LORE_TLS_CERT_FILE",
		"SOURCELAB_LORE_TLS_KEY_FILE", "SOURCELAB_LORE_TLS_CHAIN_FILE",
		"SOURCELAB_LORE_TLS_DIR", "SOURCELAB_LORE_TLS_GENERATE", "SOURCELAB_PUBLIC_URL",
		"SOURCELAB_DATABASE_URL", "SOURCELAB_LORE_REPO_ROOT", "SOURCELAB_LORE_BIN",
		"SOURCELAB_LORE_SIGNING_KEY_FILE", "SOURCELAB_CONTAINER_DEFAULTS",
	} {
		t.Setenv(name, "")
	}
	t.Setenv("SOURCELAB_LORE_JWT_SECRET", legacySecret)
	t.Setenv("SOURCELAB_TOTP_ENCRYPTION_KEY", strings.Repeat("42", 32))
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	// This exact URL is host-facing for discovery, JWKS, and auth_url.
	publicURL := fmt.Sprintf("http://localhost:%d", listener.Addr().(*net.TCPAddr).Port)
	configPath := filepath.Join(root, "sourcelab.toml")
	t.Setenv("SOURCELAB_CONFIG_FILE", configPath)
	fixture := fmt.Sprintf(`# Existing test installation
config_version = 1

[organisations] # Existing access group policy
allow_user_team_creation = false

[server]
bind_address = %q
public_url = %q

[database]
url = %q

[repositories]
root = %q

[lore]
cli_binary = %q
server_binary = %q
data_root = %q
public_url = %q
port = %d
health_port = %d

[security]
signing_key_directory = %q
`, listener.Addr().String(), publicURL, "sqlite://"+dbPath, filepath.Join(root, "workspaces"),
		loreCLI, loreServer, loreDataRoot, fmt.Sprintf("lores://localhost:%d", lorePort), lorePort, healthPort, root)
	if err := os.WriteFile(configPath, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadPersistentConfig()
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var serveLog lockedBuffer
	var serveErr error
	serveDone := make(chan struct{})
	go func() {
		serveErr = serve(ctx, cfg, serveOptions{stdout: io.Discard, stderr: &serveLog, listener: listener})
		close(serveDone)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-serveDone:
			if serveErr != nil {
				t.Errorf("serve: %v", serveErr)
			}
		case <-time.After(60 * time.Second):
			t.Error("serve did not stop")
		}
	})
	e2eWaitReady(t, publicURL+"/ready", serveDone, &serveErr, &serveLog)

	reconciled, err := os.ReadFile(configPath)
	if err != nil || !strings.Contains(string(reconciled), "config_version = "+strconv.FormatInt(instanceconfig.CurrentVersion, 10)) ||
		!strings.Contains(string(reconciled), "# Existing test installation") ||
		!strings.Contains(string(reconciled), "# Existing access group policy") ||
		strings.Contains(string(reconciled), "[organisations]") ||
		strings.Contains(string(reconciled), legacySecret) {
		t.Fatalf("startup did not safely reconcile the existing configuration: %v", err)
	}

	backups, err := filepath.Glob(configPath + ".bak-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("expected one startup migration backup: %v %v", backups, err)
	}
	backup, err := os.ReadFile(backups[0])
	if err != nil || !bytes.Equal(backup, []byte(fixture)) {
		t.Fatalf("startup migration backup did not preserve the legacy file: %v", err)
	}
	upgraded, err := instanceconfig.Open(configPath, instanceconfig.Options{
		ReadOnly: true, Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil || upgraded.Value(instanceconfig.AllowUserAccessGroupCreationKey) != false ||
		upgraded.Value(instanceconfig.AllowUserTeamCreationKey) != true {
		t.Fatalf("startup did not preserve old policy separately from the new top-level policy: %v", err)
	}

	// The supervisor must have generated transport TLS before any remote write.
	if _, err := os.Stat(filepath.Join(loreDataRoot, "tls", "ca.crt")); err != nil {
		t.Fatalf("generated CA missing after readiness (TLS not active?): %v", err)
	}

	// 1. OIDC discovery from the public URL.
	assertDiscoveryDocument(t, publicURL)

	caFile := filepath.Join(loreDataRoot, "tls", "ca.crt")
	if data, err := os.ReadFile(caFile); err != nil || !strings.Contains(string(data), "BEGIN CERTIFICATE") {
		t.Fatalf("generated CA %s is not a PEM certificate: %v", caFile, err)
	}
	if _, err := os.Stat(filepath.Join(loreDataRoot, "tls", "server.crt")); err != nil {
		t.Fatalf("generated leaf certificate missing: %v", err)
	}

	owner := newSessionClient(t, publicURL)
	ownerID := owner.register(t, "owner", "owner@example.com", "strong-test-password")
	insertMembership(t, dbPath, orgID, ownerID, "owner")

	code, body := owner.request(t, http.MethodPost, "/api/v1/projects/"+projectID+"/repos",
		map[string]string{"slug": "tls-e2e", "visibility": "private"})
	if code != http.StatusCreated {
		t.Fatalf("HTTP create = %d: %s", code, body)
	}
	var created struct {
		ID                string `json:"id"`
		LoreRemoteName    string `json:"lore_remote_name"`
		ProvisioningState string `json:"provisioning_state"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.ProvisioningState != "active" || created.LoreRemoteName == "" {
		t.Fatalf("created = %+v", created)
	}

	// Seed a baseline through the authenticated web path so the native clone
	// below starts from a committed revision.
	workspace := workspaceFor(t, dbPath, cfg.repoRoot, created.ID)
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("tls baseline\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body = owner.request(t, http.MethodPost, "/api/v1/repos/"+created.ID+"/commit",
		map[string]any{"message": "baseline", "files": []string{"README.md"}})
	if code != http.StatusOK {
		t.Fatalf("HTTP commit = %d: %s", code, body)
	}

	remote := fmt.Sprintf("lores://localhost:%d/%s", lorePort, created.LoreRemoteName)
	writeToken := owner.createManagedToken(t, "tls-write")
	readTokenID, readToken := owner.createManagedTokenWithScopes(t, "tls-read", "lore:read")
	if readTokenID == "" || readToken == "" {
		t.Fatal("read-only managed token was not issued")
	}

	// 2. PAT login against the public auth URL, trusting the generated CA.
	writeHome := filepath.Join(root, "write-home")
	e2eLoreLogin(t, loreCLI, root, writeHome, caFile, publicURL, remote, writeToken)

	// 3. Clone, stage, commit, push.
	writeClone := filepath.Join(root, "write-clone")
	e2eLoreRun(t, loreCLI, root, writeHome, caFile, "clone", remote, writeClone)
	e2eWriteFile(t, filepath.Join(writeClone, "e2e.txt"), "first revision\n")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "stage", "--scan", ".")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "commit", "add e2e file")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "push")

	// A second clone proves the pushed content is in the remote.
	pullClone := filepath.Join(root, "pull-clone")
	e2eLoreRun(t, loreCLI, root, writeHome, caFile, "clone", remote, pullClone)
	if content := e2eReadFile(t, filepath.Join(pullClone, "e2e.txt")); content != "first revision\n" {
		t.Fatalf("second clone content = %q", content)
	}

	// Advance the remote and pull through the same clone. `sync @LATEST` is the
	// stock fetch/pull path for an already-cloned repository.
	e2eWriteFile(t, filepath.Join(writeClone, "e2e.txt"), "second revision\n")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "stage", "e2e.txt")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "commit", "second revision")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "push")
	e2eLoreRun(t, loreCLI, pullClone, writeHome, caFile, "--repository", pullClone, "sync", "@LATEST")
	if content := e2eReadFile(t, filepath.Join(pullClone, "e2e.txt")); content != "second revision\n" {
		t.Fatalf("pulled content = %q", content)
	}

	// The SourceLab read API must agree with the native push.
	code, body = owner.request(t, http.MethodGet,
		"/api/v1/repos/"+created.ID+"/file?path=e2e.txt", nil)
	var preview struct {
		Content string `json:"content"`
	}
	if code != http.StatusOK || json.Unmarshal(body, &preview) != nil || preview.Content != "second revision\n" {
		t.Fatalf("web preview after native push = %d: %s", code, body)
	}

	// 4. Read-only token: clone and pull work, push is refused.
	readHome := filepath.Join(root, "read-home")
	e2eLoreLogin(t, loreCLI, root, readHome, caFile, publicURL, remote, readToken)
	readClone := filepath.Join(root, "read-clone")
	e2eLoreRun(t, loreCLI, root, readHome, caFile, "clone", remote, readClone)

	// Advance once more with the write token, then pull with the read token.
	e2eWriteFile(t, filepath.Join(writeClone, "e2e.txt"), "third revision\n")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "stage", "e2e.txt")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "commit", "third revision")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "push")
	e2eLoreRun(t, loreCLI, readClone, readHome, caFile, "--repository", readClone, "sync", "@LATEST")
	if content := e2eReadFile(t, filepath.Join(readClone, "e2e.txt")); content != "third revision\n" {
		t.Fatalf("read-only pull content = %q", content)
	}

	// Leave an unpushed local revision so the push is a real remote write.
	e2eWriteFile(t, filepath.Join(readClone, "e2e.txt"), "unauthorized revision\n")
	e2eLoreRun(t, loreCLI, readClone, readHome, caFile, "--repository", readClone, "stage", "e2e.txt")
	e2eLoreRun(t, loreCLI, readClone, readHome, caFile, "--repository", readClone, "commit", "unauthorized revision")
	output, pushErr := e2eLoreRunErr(loreCLI, readClone, readHome, caFile, "--repository", readClone, "push")
	if pushErr == nil {
		t.Fatalf("read-only token unexpectedly pushed:\n%s", output)
	}
	if !loreAuthorizationDenied(output) {
		t.Fatalf("read-only push failed without an authorization denial:\n%s", output)
	}
	t.Logf("read-only push denied:\n%s", output)

	// The denied push must not have advanced the remote.
	code, body = owner.request(t, http.MethodGet,
		"/api/v1/repos/"+created.ID+"/file?path=e2e.txt", nil)
	preview = struct {
		Content string `json:"content"`
	}{}
	if code != http.StatusOK || json.Unmarshal(body, &preview) != nil || preview.Content != "third revision\n" {
		t.Fatalf("remote changed after denied push: %d: %s", code, body)
	}

	// Certificate verification is live: the same login without the generated CA
	// cannot reach the lores:// endpoint.
	untrustedHome := filepath.Join(root, "untrusted-home")
	e2eLoreLogin(t, loreCLI, root, untrustedHome, "", publicURL, remote, writeToken)
	untrustedClone := filepath.Join(root, "untrusted-clone")
	untrustedOutput, untrustedErr := e2eLoreRunErr(loreCLI, root, untrustedHome, "", "clone", remote, untrustedClone)
	if untrustedErr == nil {
		t.Fatalf("clone succeeded without the generated CA; certificate verification is disabled:\n%s", untrustedOutput)
	}
	t.Logf("clone without the generated CA refused:\n%s", untrustedOutput)

	const nativeActivity = "/api/v1/user/work/activity?scope=repositories&kind=revisions"
	code, body = owner.request(t, http.MethodGet, nativeActivity, nil)
	if code != http.StatusOK || strings.Contains(string(body), "lore_revision_observed") {
		t.Fatalf("first observation should be a quiet baseline: %d: %s", code, body)
	}
	// A SourceLab pull request is opened against actual remote Lore branches,
	// not fixture branch names. Compare the stock native listing with the web
	// choices, then exercise the authenticated persistent pull API.
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "branch", "create", "review-preview")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "branch", "switch", "review-preview")
	e2eWriteFile(t, filepath.Join(writeClone, "review.txt"), "review preview\n")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "stage", "review.txt")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "commit", "candidate change")
	e2eLoreRun(t, loreCLI, writeClone, writeHome, caFile, "--repository", writeClone, "branch", "push", "review-preview")

	// Expire the opportunity-to-poll timer without sleeping in CI.
	db, err := store.Open(context.Background(), "sqlite://"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	res, err := db.Exec("UPDATE work_lore_native_cursors SET last_attempt=0 WHERE repository_id = ? AND initialized=TRUE", created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("native branch baseline not established (rows=%d): %v", n, err)
	}
	code, body = owner.request(t, http.MethodGet, nativeActivity, nil)
	if code != http.StatusOK || !strings.Contains(string(body), "lore_revision_observed") || !strings.Contains(string(body), "review-preview") {
		t.Fatalf("native branch push not reflected in Activity: %d: %s", code, body)
	}
	code, body = owner.request(t, http.MethodGet, "/api/v1/repos/"+created.ID+"/pull-branches", nil)
	var branches []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if code != http.StatusOK || json.Unmarshal(body, &branches) != nil || len(branches) < 2 {
		t.Fatalf("stock remote branch listing = %d: %s", code, body)
	}
	byName := make(map[string]string)
	for _, branch := range branches {
		byName[branch.Name] = branch.ID
	}
	code, body = owner.request(t, http.MethodPost, "/api/v1/repos/"+created.ID+"/pulls", map[string]string{
		"title": "Review candidate", "description": "A real Lore change",
		"source": byName["review-preview"], "target": byName["main"],
	})
	var pull struct {
		ID string `json:"id"`
	}
	if code != http.StatusCreated || json.Unmarshal(body, &pull) != nil || pull.ID == "" {
		t.Fatalf("opening pull against real Lore branches = %d: %s", code, body)
	}
	code, body = owner.request(t, http.MethodGet, "/api/v1/user/work/pulls/"+pull.ID, nil)
	if code != http.StatusOK || !strings.Contains(string(body), "Review candidate") || !strings.Contains(string(body), "review-preview") {
		t.Fatalf("pull detail = %d: %s", code, body)
	}

	path := "/api/v1/repos/" + created.ID + "/pulls/" + pull.ID + "/merge"
	code, body = owner.request(t, http.MethodGet, path, nil)
	if code != http.StatusOK || !strings.Contains(string(body), `"state":"ready"`) {
		t.Fatalf("native merge readiness = %d: %s", code, body)
	}
	code, body = owner.request(t, http.MethodPost, path, nil)
	var merge struct {
		State    string `json:"state"`
		Revision string `json:"revision"`
	}
	if code != http.StatusOK || json.Unmarshal(body, &merge) != nil || merge.State != "merged" || len(merge.Revision) != 64 {
		t.Fatalf("native merge = %d: %s", code, body)
	}
	code, body = owner.request(t, http.MethodGet, "/api/v1/user/work/pulls/"+pull.ID, nil)
	if code != http.StatusOK || !strings.Contains(string(body), `"state":"merged"`) || !strings.Contains(string(body), merge.Revision) {
		t.Fatalf("persisted merge state = %d: %s", code, body)
	}
	code, body = owner.request(t, http.MethodPost, path, nil)
	if code != http.StatusOK || !strings.Contains(string(body), merge.Revision) {
		t.Fatalf("retry did not return the recorded merge: %d: %s", code, body)
	}
	code, body = owner.request(t, http.MethodGet, "/api/v1/user/work/activity?scope=mine&kind=pulls", nil)
	if code != http.StatusOK || !strings.Contains(string(body), "pull_request_merged") {
		t.Fatalf("verified merge not reflected in Activity: %d: %s", code, body)
	}
	mergedClone := filepath.Join(root, "merged-clone")
	e2eLoreRun(t, loreCLI, root, writeHome, caFile, "clone", remote, mergedClone)
	if text := e2eReadFile(t, filepath.Join(mergedClone, "review.txt")); text != "review preview\n" {
		t.Fatalf("native clone did not include the merged revision: %q", text)
	}

	const ownerPassword = "strong-test-password"
	code, body = owner.request(t, http.MethodPost, "/api/v1/auth/totp/setup", map[string]string{"password": ownerPassword})
	var enrollment struct {
		Secret string `json:"secret"`
	}
	if code != 200 || json.Unmarshal(body, &enrollment) != nil || enrollment.Secret == "" {
		t.Fatalf("MFA setup HTTP %d", code)
	}
	otp, err := totp.GenerateCode(enrollment.Secret, time.Now().UTC())
	if err != nil {
		t.Fatal("could not generate test proof")
	}
	code, body = owner.request(t, http.MethodPost, "/api/v1/auth/totp/confirm", map[string]string{"password": ownerPassword, "code": otp})
	var after struct {
		Codes []string `json:"recovery_codes"`
	}
	if code != 200 || json.Unmarshal(body, &after) != nil || len(after.Codes) == 0 {
		t.Fatalf("MFA confirm HTTP %d", code)
	}
	owner = newSessionClient(t, publicURL)
	login := map[string]string{"email": "owner@example.com", "password": ownerPassword}
	code, body = owner.request(t, http.MethodPost, "/api/v1/auth/login", login)
	if code != 401 || !strings.Contains(string(body), "mfa_required") || owner.cookie("sourcelab_session") != "" {
		t.Fatalf("MFA password-only flow HTTP %d", code)
	}
	code, _ = owner.request(t, http.MethodPost, "/api/v1/auth/device/approve", map[string]string{"user_code": "TEST-CODE"})
	if code != 401 {
		t.Fatalf("unverified device approval HTTP %d", code)
	}
	login["mfa_code"] = after.Codes[0]
	code, _ = owner.request(t, http.MethodPost, "/api/v1/auth/login", login)
	owner.csrf = owner.cookie("sourcelab_csrf")
	if code != 200 || owner.csrf == "" {
		t.Fatalf("MFA login HTTP %d", code)
	}
	e2eLoreRun(t, loreCLI, root, writeHome, caFile, "clone", remote, filepath.Join(root, "post-mfa-pat-clone"))

	t.Run("interactive-pinned", func(t *testing.T) {
		e2eProveInteractiveLogin(t, loreCLI, root, caFile, publicURL, remote, created.LoreRemoteName, owner)
	})
	t.Run("oidc-device", func(t *testing.T) {
		e2eProveOIDCDeviceLogin(t, loreCLI, root, caFile, publicURL, remote, created.LoreRemoteName, owner)
	})
	for _, legacy := range []struct {
		name, version, env string
	}{
		{"interactive-0.14", "0.14.0", "SOURCELAB_TEST_LORE_014"},
		{"interactive-0.15", "0.15.0", "SOURCELAB_TEST_LORE_015"},
	} {
		t.Run(legacy.name, func(t *testing.T) {
			oldCLI := os.Getenv(legacy.env)
			if oldCLI == "" {
				t.Skipf("set %s to verify the Lore %s interactive client protocol", legacy.env, legacy.version)
			}
			requireLoreFixtureVersion(t, oldCLI, "lore", legacy.version)
			e2eProveInteractiveLogin(t, oldCLI, root, caFile, publicURL, remote, created.LoreRemoteName, owner)
		})
	}

}

// loreAuthorizationDenied reports whether the CLI output describes an
// authorization denial. Lore's wording varies between builds and environments:
// one build reports "permission denied" while another reports "Not authorized
// to access repository", so match the known denial phrasings case-insensitively
// instead of a single string. Benign warnings (for example, secure storage
// reporting PermissionDenied) are skipped so an unrelated push failure cannot
// satisfy the check, and the phrases stay authorization-specific.
func loreAuthorizationDenied(output string) bool {
	phrases := []string{
		"not authorized",
		"permission",
		"denied",
		"not allowed",
		"authorization",
		"forbidden",
		"insufficient scope",
		"401 unauthorized",
	}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(strings.ToLower(line), "[warn]") {
			continue
		}
		lower := strings.ToLower(line)
		for _, phrase := range phrases {
			if strings.Contains(lower, phrase) {
				return true
			}
		}
	}
	return false
}

// e2eWaitReady waits for readiness while surfacing an early serve failure and
// the managed child's output, which is otherwise buffered and discarded.
func e2eWaitReady(t *testing.T, endpoint string, serveDone <-chan struct{}, serveErr *error, logs *lockedBuffer) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	var body string
	for {
		select {
		case <-serveDone:
			t.Fatalf("serve stopped before readiness: %v\nloreserver output:\n%s", *serveErr, logs.String())
		default:
		}
		response, err := http.Get(endpoint)
		if err == nil {
			data, _ := io.ReadAll(response.Body)
			_ = response.Body.Close()
			body = string(data)
			if response.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("service never became ready: %s\nloreserver output:\n%s", body, logs.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// assertDiscoveryDocument fetches OIDC discovery from the public URL and checks
// the contract official Lore requires: issuer equality and the device/token
// endpoints used by native login.
func assertDiscoveryDocument(t *testing.T, publicURL string) {
	t.Helper()
	response, err := http.Get(publicURL + loreauth.DiscoveryPath)
	if err != nil {
		t.Fatalf("fetch discovery from %s: %v", publicURL, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("discovery status = %d: %s", response.StatusCode, body)
	}
	var document struct {
		Issuer                      string `json:"issuer"`
		JWKSURI                     string `json:"jwks_uri"`
		TokenEndpoint               string `json:"token_endpoint"`
		DeviceAuthorizationEndpoint string `json:"device_authorization_endpoint"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		t.Fatalf("decode discovery: %v\n%s", err, body)
	}
	if document.Issuer != publicURL {
		t.Errorf("discovery issuer = %q, want %q", document.Issuer, publicURL)
	}
	for name, endpoint := range map[string]string{
		"jwks_uri":                      document.JWKSURI,
		"token_endpoint":                document.TokenEndpoint,
		"device_authorization_endpoint": document.DeviceAuthorizationEndpoint,
	} {
		if endpoint == "" {
			t.Errorf("discovery %s is empty: %s", name, body)
			continue
		}
		if !strings.HasPrefix(endpoint, publicURL+"/") {
			t.Errorf("discovery %s = %q, want it under %q", name, endpoint, publicURL)
		}
	}
}

// e2eCLIEnv isolates every native client identity and trusts only the
// generated CA. No insecure transport flag or verification override is added.
func e2eCLIEnv(home, caFile string) []string {
	env := []string{
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
		"LORE_ACCESS_TOKEN=",
		"LORE_TOKEN=",
	}
	if runtime.GOOS == "windows" {
		env = append(env, "LORE_GLOBAL_PATH="+filepath.Join(home, "lore-global"),
			"LORE_AUTH_PATH="+filepath.Join(home, "lore-auth"), "LORE_AUTH_STORE=fallback")
	}
	if caFile != "" {
		env = append(env, "SSL_CERT_FILE="+caFile)
	}
	return env
}

func e2eLoreCommand(binary, dir, home, caFile string, args ...string) *exec.Cmd {
	command := exec.Command(binary, args...)
	command.Dir = dir
	command.Env = append(os.Environ(), e2eCLIEnv(home, caFile)...)
	return command
}

func e2eLoreRun(t *testing.T, binary, dir, home, caFile string, args ...string) {
	t.Helper()
	if output, err := e2eLoreRunErr(binary, dir, home, caFile, args...); err != nil {
		t.Fatalf("lore %s: %v\n%s", strings.Join(args, " "), err, output)
	}
}

func e2eLoreRunErr(binary, dir, home, caFile string, args ...string) (string, error) {
	output, err := e2eLoreCommand(binary, dir, home, caFile, args...).CombinedOutput()
	return string(output), err
}

func e2eLoreLogin(t *testing.T, binary, dir, home, caFile, authURL, remote, token string) {
	t.Helper()
	e2eLoreRun(t, binary, dir, home, caFile, "auth", "login", remote,
		"--token", token, "--token-type", "lore",
		"--auth-url", authURL, "--no-browser", "--non-interactive")
}

func e2eWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func e2eReadFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
