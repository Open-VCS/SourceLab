package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/repoapi"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestOfficialLoreRevisionStatusCredentialsAndNativePins(t *testing.T) {
	bin, daemon := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if bin == "" || daemon == "" {
		t.Skip("official stock 0.15.0 binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstance(t, bin, daemon)
	repo := d.create(t, "ci-status")
	old := d.seed(t, repo, "initial.txt", []byte("revision one"))
	newPin := d.seed(t, repo, "other.txt", []byte("revision two"))
	foreign := d.create(t, "foreign-ci-status")
	foreignPin := d.seed(t, foreign, "foreign.txt", []byte("not a reachable revision"))
	repoPath := "/api/v1/repos/" + repo.ID
	credentials := repoPath + "/revision-status-credentials"
	reader := newSessionClient(t, d.webURL)
	readerID := reader.register(t, "statusreader", "statusreader@example.test", "disposable-strong-password")
	if code, _ := d.owner.request(t, http.MethodPost, repoPath+"/collaborators", map[string]string{"user_id": readerID, "role": "read"}); code != http.StatusCreated {
		t.Fatalf("grant read: %d", code)
	}
	if code, _ := reader.request(t, http.MethodPost, credentials, map[string]any{"context": "ci/build", "expires_in_days": 30}); code != 403 {
		t.Fatalf("non-admin issued a credential: %d", code)
	}
	type issued struct{ ID, Token string }
	create := func(context string) issued {
		t.Helper()
		code, body := d.owner.request(t, http.MethodPost, credentials, map[string]any{"context": context, "expires_in_days": 30})
		var result issued
		if code != 201 || json.Unmarshal(body, &result) != nil || result.ID == "" || !strings.HasPrefix(result.Token, "sl_status_") {
			t.Fatalf("creation failed: %d", code)
		}
		return result
	}
	token := create("ci/build")
	other := create("ci/other")
	code, body := d.owner.request(t, http.MethodGet, credentials, nil)
	if code != 200 || strings.Contains(string(body), token.Token) || strings.Contains(string(body), "digest") {
		t.Fatal("GET credential listing returned secret material")
	}
	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var hash string
	if err := db.QueryRow("SELECT digest FROM revision_status_credentials WHERE id=?", token.ID).Scan(&hash); err != nil || len(hash) != 64 || strings.Contains(hash, token.Token) {
		t.Fatal("database did not store only the digest")
	}
	native := d.loreURL + "/" + repo.Native
	home := filepath.Join(t.TempDir(), "lore")
	mirrorLogin(t, bin, t.TempDir(), home, d.ca, d.webURL, native, d.owner.createManagedToken(t, "read-ci-fixture"))
	branch := mirrorField(t, mirrorCLI(t, bin, t.TempDir(), home, d.ca, "repository", "info", native), "repositoryData", "defaultBranch")
	dir := filepath.Join(t.TempDir(), "native")
	mirrorCLI(t, bin, t.TempDir(), home, d.ca, "clone", native, dir)
	verifyTip := func() string {
		return mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
	}
	if tip := verifyTip(); tip != newPin || newPin == old {
		t.Fatal("native branch did not advance distinctly")
	}

	client := &http.Client{Timeout: 12 * time.Second}
	machine := func(secret, pin, state, link string, wantedRepository ...string) int {
		t.Helper()
		post := map[string]string{"branch_id": branch, "revision": pin, "state": state, "description": "Test result", "target_url": link}
		if len(wantedRepository) > 0 {
			post["repository_id"] = wantedRepository[0]
		}
		raw, _ := json.Marshal(post)
		req, err := http.NewRequest(http.MethodPost, d.webURL+repoapi.RevisionStatusIngestPath, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		_, _ = io.Copy(io.Discard, res.Body)
		return res.StatusCode
	}
	if code := machine("", old, "success", ""); code != 401 {
		t.Fatalf("missing status secret: %d", code)
	}
	if code := machine(token.Token, old, "success", "https://ci.example.test/?secret=1"); code != 422 {
		t.Fatalf("secret-bearing URL accepted: %d", code)
	}
	if code := machine(token.Token, old, "success", "", foreign.ID); code != 401 {
		t.Fatalf("wrong status repository assertion was accepted: %d", code)
	}
	if code := machine(token.Token, old, "success", "https://ci.example.test/build/2", repo.ID); code != 204 {
		t.Fatalf("pinned older native result rejected: %d", code)
	}
	if code := machine(token.Token, old, "pending", ""); code != 429 {
		t.Fatalf("rate limit ignored: %d", code)
	}
	if code := machine(other.Token, foreignPin, "success", ""); code != 422 {
		t.Fatalf("foreign native revision accepted: %d", code)
	}
	// Both an unrelated secret and a normal browser session must be unable
	// to report via this dedicated write surface.
	if code, _ := d.owner.request(t, http.MethodPost, repoapi.RevisionStatusIngestPath, map[string]any{}); code != 401 {
		t.Fatalf("web session wrote a report: %d", code)
	}
	web, _ := http.NewRequest(http.MethodGet, d.webURL+"/api/v1/auth/me", nil)
	web.Header.Set("Authorization", "Bearer "+token.Token)
	res, err := client.Do(web)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("status bearer acquired a web session: %d", res.StatusCode)
	}

	invalidNative := e2eLoreCommand(bin, dir, t.TempDir(), d.ca, "--non-interactive", "--remote", "branch", "info", branch)
	invalidNative.Env = append(invalidNative.Env, "LORE_ACCESS_TOKEN="+token.Token)
	if err := invalidNative.Run(); err == nil {
		t.Fatal("status bearer was accepted by the native Lore server")
	}

	read := func(pin string) (string, int) {
		t.Helper()
		code, body := reader.request(t, http.MethodGet, repoPath+"/revision-statuses?revision="+pin, nil)
		var view struct {
			Revision string
			Items    []struct{ Context, State string }
		}
		if code != 200 || json.Unmarshal(body, &view) != nil || view.Revision != pin {
			t.Fatalf("invalid pinned status GET: %d %s", code, body)
		}
		if len(view.Items) == 0 {
			return "", 0
		}
		if len(view.Items) != 1 || view.Items[0].Context != "ci/build" {
			t.Fatalf("invalid status scopes: %+v", view)
		}
		return view.Items[0].State, len(view.Items)
	}
	if state, count := read(old); state != "success" || count != 1 {
		t.Fatal("old reviewed pin lacks result")
	}
	if _, count := read(newPin); count != 0 {
		t.Fatal("old result attached to the new pin")
	}
	anonymous, err := client.Get(d.webURL + repoPath + "/revision-statuses?revision=" + old)
	if err != nil {
		t.Fatal(err)
	}
	anonymous.Body.Close()
	if anonymous.StatusCode != 404 {
		t.Fatalf("private status was public: %d", anonymous.StatusCode)
	}

	// Keep the same persisted credential after restart and enable instance
	// authentication. The dedicated bearer route, not the browser session
	// middleware, must still govern the next report.
	d.stop()
	configPath := filepath.Join(d.root, "versionlab.toml")
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(raw), "require_authentication = false", "require_authentication = true", 1)
	if changed == string(raw) {
		t.Fatal("fixture has no authentication setting to replace")
	}
	mirrorWrite(t, configPath, []byte(changed))
	startMirrorProcess(t, d.root, d.webURL, configPath)
	expireThrottle := func(id string) {
		t.Helper()
		if _, err := db.Exec("UPDATE revision_status_credentials SET last_attempt=0 WHERE id=?", id); err != nil {
			t.Fatal(err)
		}
	}
	expireThrottle(token.ID)
	if code := machine(token.Token, newPin, "running", ""); code != 204 {
		t.Fatalf("machine route stopped working after restart/auth gate: %d", code)
	}
	if state, count := read(newPin); state != "running" || count != 1 {
		t.Fatal("new revision report not stored")
	}
	expireThrottle(token.ID)
	if code := machine(token.Token, newPin, "failure", ""); code != 204 {
		t.Fatalf("replace result failed: %d", code)
	}
	if state, count := read(newPin); state != "failure" || count != 1 {
		t.Fatal("last accepted report did not replace prior status")
	}
	if code, _ := d.owner.request(t, http.MethodDelete, credentials+"/"+token.ID, nil); code != 204 {
		t.Fatalf("revoke: %d", code)
	}
	if code := machine(token.Token, newPin, "success", ""); code != 401 {
		t.Fatalf("revoked credential could submit: %d", code)
	}
	if _, err := db.Exec("UPDATE revision_status_credentials SET expires_at=1 WHERE id=?", other.ID); err != nil {
		t.Fatal(err)
	}
	if code := machine(other.Token, newPin, "success", ""); code != 401 {
		t.Fatalf("expired credential could submit: %d", code)
	}
	code, body = d.owner.request(t, http.MethodGet, repoPath+"/audit-log", nil)
	if code != 200 || !strings.Contains(string(body), "report_revision_status") || !strings.Contains(string(body), "revoke_revision_status_credential") ||
		strings.Contains(string(body), token.Token) || strings.Contains(string(body), "Test result") {
		t.Fatalf("incorrect audit status: %d", code)
	}
}
