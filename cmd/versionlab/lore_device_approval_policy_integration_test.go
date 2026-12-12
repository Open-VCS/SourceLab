package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/loreauth"
)

func TestOfficialLoreDeviceApprovalPolicyKeepsEstablishedSignIns(t *testing.T) {
	cli, loreServer := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if cli == "" || loreServer == "" {
		t.Skip("set official Lore CLI and server paths")
	}
	site := newRestoreDrillSite(t, cli, loreServer, freePort(t), freePort(t), freePort(t))
	t.Cleanup(startMirrorProcess(t, site.root, site.webURL, site.config))
	admin := newSessionClient(t, site.webURL)
	admin.register(t, "device-admin", "device-admin@example.test", "disposable-device-fixture-password")
	var org, project struct{ ID string }
	drillJSON(t, admin, "POST", "/api/v1/teams", map[string]string{"name": "Device lab", "slug": "device-lab"}, &org, 201)
	drillJSON(t, admin, "POST", "/api/v1/teams/"+org.ID+"/projects", map[string]string{"name": "Project", "slug": "project"}, &project, 201)
	var repo struct {
		Remote string `json:"lore_remote_name"`
	}
	drillJSON(t, admin, "POST", "/api/v1/projects/"+project.ID+"/repos", map[string]any{
		"slug": "device-policy", "visibility": "private", "initialize_readme": true,
	}, &repo, 201)
	ca := filepath.Join(site.lore, "tls", "ca.crt")
	home := filepath.Join(site.root, "existing-device-home")
	e2eInteractiveLogin(t, cli, site.root, home, ca, site.webURL, site.loreURL, "auto", admin, true)

	type lifetimeRecord struct {
		ID        string
		Name      string
		CreatedAt time.Time `json:"created_at"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	readCredentials := func() []lifetimeRecord {
		t.Helper()
		var records []lifetimeRecord
		drillJSON(t, admin, "GET", "/api/v1/auth/lore-tokens", nil, &records, 200)
		return records
	}
	before := readCredentials()
	if len(before) != 1 {
		t.Fatalf("expected one existing credential, got %d", len(before))
	}
	checkLifetime := func(v lifetimeRecord, want time.Duration) {
		t.Helper()
		actual := v.ExpiresAt.Sub(v.CreatedAt)
		if actual > want || actual < want-3*time.Second {
			t.Fatalf("%s credential lifetime %s, want %s", v.Name, actual, want)
		}
	}
	checkLifetime(before[0], 24*time.Hour)

	const config = "/api/v1/admin/configuration"
	set := func(allowed bool) {
		t.Helper()
		var initial instanceconfig.Snapshot
		drillJSON(t, admin, "GET", config, nil, &initial, 200)
		drillJSON(t, admin, "PATCH", config, map[string]any{"revision": initial.Revision, "changes": map[string]bool{
			instanceconfig.AllowLoreDeviceApprovalKey: allowed,
		}}, nil, 200)
	}
	rfc := func(path string, form url.Values, status int, into any) {
		t.Helper()
		client := &http.Client{Timeout: 5 * time.Second}
		res, err := client.PostForm(site.webURL+path, form)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != status {
			t.Fatalf("native endpoint %s = %d, want %d", path, res.StatusCode, status)
		}
		if into != nil {
			if err := json.NewDecoder(res.Body).Decode(into); err != nil {
				t.Fatal(err)
			}
		}
	}
	var code struct {
		User   string `json:"user_code"`
		Device string `json:"device_code"`
	}
	client := url.Values{"client_id": {"versionlab"}, "scope": {loreauth.ScopeRead}}
	rfc(loreauth.DeviceAuthorizationPath, client, 200, &code)
	drillJSON(t, admin, "POST", "/api/v1/auth/device/approve", map[string]string{"user_code": code.User}, nil, 200)
	set(false)
	rfc(loreauth.DeviceAuthorizationPath, client, 403, nil)
	rfc(loreauth.DeviceTokenPath, url.Values{"client_id": {"versionlab"}, "grant_type": {loreauth.DeviceGrantType}, "device_code": {code.Device}}, 400, nil)
	var approval struct {
		Reason string `json:"approval_blocked_reason"`
	}
	drillJSON(t, admin, "GET", "/api/v1/auth/device?user_code="+url.QueryEscape(code.User), nil, &approval, 200)
	if !strings.Contains(approval.Reason, "disabled") {
		t.Fatal("browser approval did not explain the restriction")
	}
	drillJSON(t, admin, "POST", "/api/v1/auth/device/approve", map[string]string{"user_code": code.User}, nil, 403)
	for _, mode := range []string{"auto", "oidc"} {
		ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
		command := exec.CommandContext(ctx, cli, "--json", "auth", "login", site.loreURL, "--no-browser", "--non-interactive")
		command.Dir = site.root
		command.Env = append(append(os.Environ(), e2eCLIEnv(filepath.Join(site.root, "blocked-"+mode), ca)...), "LORE_AUTH_MODE="+mode)
		out, err := command.CombinedOutput()
		timedOut := ctx.Err() != nil
		cancel()
		if timedOut || err == nil || strings.Contains(string(out), `"tagName":"authUrl"`) {
			t.Fatalf("stock %s client started unrestricted device sign-in: %v", mode, err)
		}
	}
	remote := site.loreURL + "/" + repo.Remote
	existingClone := filepath.Join(site.root, "existing-device-clone")
	e2eLoreRun(t, cli, site.root, home, ca, "clone", remote, existingClone)
	if _, err := os.Stat(filepath.Join(existingClone, "README.md")); err != nil {
		t.Fatal("previously approved stock Lore client lost its access")
	}
	set(true)
	var snapshot instanceconfig.Snapshot
	drillJSON(t, admin, "GET", config, nil, &snapshot, 200)
	drillJSON(t, admin, "PATCH", config, map[string]any{
		"revision": snapshot.Revision,
		"changes":  map[string]any{instanceconfig.LoreDeviceCredentialLifetimeKey: 3},
	}, nil, 200)
	var newCode struct {
		User      string `json:"user_code"`
		Device    string `json:"device_code"`
		ExpiresIn int    `json:"expires_in"`
	}
	rfc(loreauth.DeviceAuthorizationPath, client, 200, &newCode)
	if newCode.ExpiresIn != int(loreauth.DeviceAuthorizationLifetime.Seconds()) {
		t.Fatalf("approval window changed to %ds", newCode.ExpiresIn)
	}
	drillJSON(t, admin, "POST", "/api/v1/auth/device/approve", map[string]string{"user_code": newCode.User}, nil, 200)
	var issued struct {
		ExpiresIn int `json:"expires_in"`
	}
	rfc(loreauth.DeviceTokenPath, url.Values{"client_id": {"versionlab"}, "grant_type": {loreauth.DeviceGrantType}, "device_code": {newCode.Device}}, 200, &issued)
	if issued.ExpiresIn != 3*3600 {
		t.Fatalf("OAuth token advertised %d seconds, want 10800", issued.ExpiresIn)
	}
	for _, mode := range []string{"auto", "oidc"} {
		home := filepath.Join(site.root, "reenabled-"+mode)
		e2eInteractiveLogin(t, cli, site.root, home, ca, site.webURL, site.loreURL, mode, admin, true)
		clone := e2eLoreCommand(cli, site.root, home, ca, "clone", remote, filepath.Join(site.root, "policy-clone-"+mode))
		// Stock Lore stores native and OIDC credentials under distinct keys.
		clone.Env = append(clone.Env, "LORE_AUTH_MODE="+mode)
		if out, err := clone.CombinedOutput(); err != nil {
			t.Fatalf("stock %s clone failed: %v\n%s", mode, err, out)
		}
	}
	after := readCredentials()
	if len(after) != 4 {
		t.Fatalf("expected four credentials, got %d", len(after))
	}
	for _, record := range after {
		if record.ID == before[0].ID {
			if !record.ExpiresAt.Equal(before[0].ExpiresAt) {
				t.Fatal("existing credential was reissued")
			}
		} else {
			checkLifetime(record, 3*time.Hour)
		}
	}
}
