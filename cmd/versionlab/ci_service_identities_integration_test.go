package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/repoapi"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestOfficialLoreCIServiceIdentityLifecycle(t *testing.T) {
	bin, daemon := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if bin == "" || daemon == "" {
		t.Skip("official stock Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuthAndWeb(t, bin, daemon, false, os.Getenv("VERSIONLAB_TEST_SERVICE_ACCOUNTS_WEB"))
	repo := d.create(t, "ci-bot")
	pin := d.seed(t, repo, "input.txt", []byte("native pinned build input"))
	foreign := d.create(t, "other-ci-bot")
	path := "/api/v1/repos/" + repo.ID
	identities, credentials := path+"/revision-status-identities", path+"/revision-status-credentials"
	reader := newSessionClient(t, d.webURL)
	readerID := reader.register(t, "botobserver", "botobserver@example.test", "disposable-strong-password")
	if code, _ := d.owner.request(t, http.MethodPost, path+"/collaborators", map[string]string{"user_id": readerID, "role": "read"}); code != 201 {
		t.Fatalf("grant read: %d", code)
	}
	if code, _ := reader.request(t, http.MethodGet, identities, nil); code != 403 {
		t.Fatalf("reader listed CI identities: %d", code)
	}
	if code, _ := reader.request(t, http.MethodPost, identities, map[string]string{"name": "stdio-ci"}); code != 403 {
		t.Fatalf("reader created CI identity: %d", code)
	}
	if code, _ := d.owner.request(t, http.MethodPost, identities, map[string]string{"name": "Invalid name"}); code != 422 {
		t.Fatalf("invalid identity name accepted: %d", code)
	}
	const adminRoot = "/api/v1/admin/service-accounts"
	operator := newSessionClient(t, d.webURL)
	operatorID := operator.register(t, "serviceoperator", "serviceoperator@example.test", "disposable-strong-password")
	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE users SET is_admin=TRUE WHERE id=?", operatorID); err != nil {
		t.Fatal(err)
	}
	adminPath := adminRoot + "/" + repo.ID
	proof := operator.csrf
	operator.csrf = ""
	if code, _ := operator.request(t, http.MethodPost, adminPath, map[string]string{"name": "no-mutation-proof"}); code != 403 {
		t.Fatalf("central creation without CSRF proof: %d", code)
	}
	operator.csrf = proof
	if code, _ := newSessionClient(t, d.webURL).request(t, http.MethodGet, adminRoot, nil); code != 401 {
		t.Fatalf("anonymous service inventory: %d", code)
	}
	if code, _ := reader.request(t, http.MethodGet, adminRoot, nil); code != 403 {
		t.Fatalf("ordinary user listed central identities: %d", code)
	}
	if code, _ := reader.request(t, http.MethodPost, adminPath, map[string]string{"name": "observer-ci"}); code != 403 {
		t.Fatalf("ordinary user created central identity: %d", code)
	}
	if code, _ := operator.request(t, http.MethodGet, identities, nil); code != 403 {
		t.Fatalf("central operator improperly gained ordinary repo ACL: %d", code)
	}
	type botView struct {
		ID, Name   string
		DisabledAt int64 `json:"disabled_at"`
	}
	var bot botView
	code, raw := operator.request(t, http.MethodPost, adminPath, map[string]string{"name": "studio-ci"})
	if code != 201 || json.Unmarshal(raw, &bot) != nil || bot.ID == "" || bot.Name != "studio-ci" || bot.DisabledAt != 0 {
		t.Fatalf("could not create CI identity: %d %s", code, raw)
	}
	if code, _ := d.owner.request(t, http.MethodPost, identities, map[string]string{"name": bot.Name}); code != 409 {
		t.Fatalf("duplicate identity name accepted: %d", code)
	}
	if code, body := operator.request(t, http.MethodGet, adminRoot+"?q=studio", nil); code != 200 ||
		!strings.Contains(string(body), bot.ID) || !strings.Contains(string(body), repo.ID) {
		t.Fatalf("new identity missing from central inventory: %d %s", code, body)
	}
	if code, _ := operator.request(t, http.MethodPost, adminRoot+"/"+foreign.ID+"/"+bot.ID+"/disable", nil); code != 404 {
		t.Fatalf("central disable did not respect repository binding: %d", code)
	}
	in := func(context string) map[string]any {
		return map[string]any{"context": context, "expires_in_days": 20, "service_identity_id": bot.ID}
	}
	if code, _ := d.owner.request(t, http.MethodPost, "/api/v1/repos/"+foreign.ID+"/revision-status-credentials", in("ci/build")); code != 404 {
		t.Fatalf("foreign repository managed bot: %d", code)
	}
	if code, _ := d.owner.request(t, http.MethodPost, "/api/v1/repos/"+foreign.ID+"/revision-status-identities/"+bot.ID+"/disable", nil); code != 404 {
		t.Fatalf("foreign repository disabled bot: %d", code)
	}
	issue := func(context string) string {
		t.Helper()
		code, body := d.owner.request(t, http.MethodPost, credentials, in(context))
		var key struct{ Token string }
		if code != 201 || json.Unmarshal(body, &key) != nil || !strings.HasPrefix(key.Token, "sl_status_") {
			t.Fatalf("could not issue CI identity key: %d", code)
		}
		return key.Token
	}
	first, second := issue("ci/build"), issue("ci/test")
	native := d.loreURL + "/" + repo.Native
	home := filepath.Join(t.TempDir(), "lore")
	mirrorLogin(t, bin, t.TempDir(), home, d.ca, d.webURL, native, d.owner.createManagedToken(t, "ci-bot-test-native"))
	branch := mirrorField(t, mirrorCLI(t, bin, t.TempDir(), home, d.ca, "repository", "info", native), "repositoryData", "defaultBranch")
	dir := filepath.Join(t.TempDir(), "checkout")
	mirrorCLI(t, bin, t.TempDir(), home, d.ca, "clone", native, dir)
	bearerRequest := func(method, route, token string, body []byte) int {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, d.webURL+route, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		_, _ = io.Copy(io.Discard, res.Body)
		return res.StatusCode
	}
	input, _ := json.Marshal(map[string]string{"branch_id": branch, "revision": pin, "state": "success"})
	if code := bearerRequest(http.MethodGet, "/api/v1/auth/me", first, nil); code != 401 {
		t.Fatalf("CI secret acquired browser login: %d", code)
	}
	if code := bearerRequest(http.MethodPost, identities, first, []byte(`{"name":"not-a-session"}`)); code != 401 {
		t.Fatalf("CI secret acquired administration permissions: %d", code)
	}
	invalidNative := e2eLoreCommand(bin, dir, t.TempDir(), d.ca, "--non-interactive", "--remote", "branch", "info", branch)
	invalidNative.Env = append(invalidNative.Env, "LORE_ACCESS_TOKEN="+first)
	if err := invalidNative.Run(); err == nil {
		t.Fatal("status bearer was accepted as a native Lore token")
	}
	if _, err := db.Exec("UPDATE users SET suspended=TRUE WHERE id=(SELECT actor_id FROM revision_status_credentials WHERE service_identity_id=? LIMIT 1)", bot.ID); err != nil {
		t.Fatal(err)
	}
	if code := bearerRequest(http.MethodPost, repoapi.RevisionStatusIngestPath, first, input); code != 401 {
		t.Fatalf("CI identity bypassed revocation of issuing user: %d", code)
	}
	if _, err := db.Exec("UPDATE users SET suspended=FALSE WHERE id=(SELECT actor_id FROM revision_status_credentials WHERE service_identity_id=? LIMIT 1)", bot.ID); err != nil {
		t.Fatal(err)
	}
	if code := bearerRequest(http.MethodPost, repoapi.RevisionStatusIngestPath, first, input); code != 204 {
		t.Fatalf("scoped identity status on stock Lore rejected: %d", code)
	}
	firstID, _, _ := strings.Cut(strings.TrimPrefix(first, "sl_status_"), ".")
	if code, _ := d.owner.request(t, http.MethodDelete, credentials+"/"+firstID, nil); code != 204 {
		t.Fatalf("individual credential revoke: %d", code)
	}
	if code := bearerRequest(http.MethodPost, repoapi.RevisionStatusIngestPath, first, input); code != 401 {
		t.Fatalf("revoked individual credential accepted: %d", code)
	}
	if code := bearerRequest(http.MethodPost, repoapi.RevisionStatusIngestPath, second, input); code != 204 {
		t.Fatalf("individual revocation disabled other credentials: %d", code)
	}
	if code, _ := reader.request(t, http.MethodPost, identities+"/"+bot.ID+"/disable", nil); code != 403 {
		t.Fatalf("reader disabled bot: %d", code)
	}
	if code, _ := operator.request(t, http.MethodPost, adminPath+"/"+bot.ID+"/disable", nil); code != 204 {
		t.Fatalf("disable CI identity: %d", code)
	}
	if code := bearerRequest(http.MethodPost, repoapi.RevisionStatusIngestPath, second, input); code != 401 {
		t.Fatalf("disabled bot wrote with previously active credential: %d", code)
	}
	if code, _ := d.owner.request(t, http.MethodPost, credentials, in("ci/deploy")); code != 404 {
		t.Fatalf("owner reissued a key to a disabled identity: %d", code)
	}
	code, body := d.owner.request(t, http.MethodGet, credentials, nil)
	if code != 200 || string(bytes.TrimSpace(body)) != "[]" {
		t.Fatalf("disabled identity keys still listed: %d %s", code, body)
	}
	if code, _ := operator.request(t, http.MethodPost, adminPath+"/"+bot.ID+"/disable", nil); code != 204 {
		t.Fatalf("central disable was not idempotent: %d", code)
	}
	if script := os.Getenv("VERSIONLAB_TEST_SERVICE_ACCOUNTS_BROWSER"); script != "" {
		child := exec.CommandContext(t.Context(), "node", script, d.webURL, repo.ID)
		output, err := child.CombinedOutput()
		if err != nil {
			t.Fatalf("real service accounts browser: %v\n%s", err, output)
		}
		t.Log(string(output))
	}
	code, body = reader.request(t, http.MethodGet, path+"/revision-statuses?revision="+pin, nil)
	if code != 200 || strings.Count(string(body), `"service_identity_name":"studio-ci"`) != 2 {
		t.Fatalf("historical reports lost bot attribution: %d %s", code, body)
	}
	code, body = d.owner.request(t, http.MethodGet, path+"/audit-log", nil)
	if code != 200 || !strings.Contains(string(body), "disable_ci_service_identity") || strings.Contains(string(body), first) || strings.Contains(string(body), second) {
		t.Fatalf("incorrect CI identity audit: %d", code)
	}
}
