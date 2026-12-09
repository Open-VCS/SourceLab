package main

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/repometadata"
	"github.com/google/uuid"
)

func TestRepositoryMetadataCredentialBoundary(t *testing.T) {
	h, db := newGateTestApp(t)
	setRequireAuthentication(t, db, true)
	signed := registerUser(t, h, "metadataowner@example.test", "metadataowner")
	var account struct {
		User struct{ ID string }
	}
	if err := json.Unmarshal(signed.Body.Bytes(), &account); err != nil || account.User.ID == "" {
		t.Fatal("failed to obtain authenticated fixture account")
	}
	otherAccount := registerUser(t, h, "guest@example.test", "guest")
	var guest struct {
		User struct{ ID string }
	}
	if err := json.Unmarshal(otherAccount.Body.Bytes(), &guest); err != nil || guest.User.ID == "" {
		t.Fatal("missing guest fixture account")
	}
	session := cookieNamed(signed, "sourcelab_session")
	csrf := cookieNamed(signed, "sourcelab_csrf")
	if session == nil || csrf == nil {
		t.Fatal("missing real session cookies")
	}
	var other, requested, project, org = uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	execSQL := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	execSQL("INSERT INTO organisations(id,slug,name,created_at) VALUES (?,?,?,?)", org, "scope-org", "Scope org", "2026-12-01T00:00:00Z")
	execSQL("INSERT INTO projects(id,organisation_id,slug,name,created_at) VALUES (?,?,?,?,?)", project, org, "scope-project", "Scope Project", "2026-12-01T00:00:00Z")
	for id, slug := range map[string]string{requested: "example", other: "other-repo"} {
		execSQL(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,description,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
			VALUES (?,?,?,?,?,'description from SourceLab','private',?,?, 'active','2026-12-01T00:00:00Z')`,
			id, project, uuid.NewString(), account.User.ID, slug, strings.Repeat("b", 32), "metadataowner/"+slug)
	}
	do := func(method, path, body, token string, cookie, writeCSRF bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost:8080")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie {
			req.AddCookie(session)
			req.AddCookie(csrf)
		}
		if writeCSRF {
			req.Header.Set("X-CSRF-Token", csrf.Value)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	expect := func(w *httptest.ResponseRecorder, code int) {
		t.Helper()
		if w.Code != code {
			t.Fatalf("HTTP %d, want %d: %s", w.Code, code, w.Body.String())
		}
	}
	metadata := repometadata.Path(requested)
	tokens := "/api/v1/repos/" + requested + "/metadata-tokens"
	create := `{"name":"Inventory bot","expires_in_days":30}`
	expect(do(http.MethodGet, metadata, "", "", true, false), http.StatusUnauthorized)
	expect(do(http.MethodPost, tokens, create, "", true, false), http.StatusUnauthorized)
	expect(do(http.MethodPost, tokens, `{"name":"x","expires_in_days":3,"scope":"admin"}`, "", true, true), http.StatusBadRequest)
	w := do(http.MethodPost, tokens, create, "", true, true)
	expect(w, http.StatusCreated)
	var issued struct{ ID, Token, Scope string }
	if err := json.Unmarshal(w.Body.Bytes(), &issued); err != nil || !strings.HasPrefix(issued.Token, repometadata.Prefix) || issued.Scope != repometadata.Scope {
		t.Fatal("did not receive one-time repository metadata token")
	}
	var digest string
	if err := db.QueryRow("SELECT digest FROM repository_metadata_tokens WHERE id=?", issued.ID).Scan(&digest); err != nil ||
		!repometadata.Matches(issued.Token, digest) || digest == issued.Token {
		t.Fatal("token is not stored as a digest")
	}
	w = do(http.MethodGet, tokens, "", "", true, false)
	expect(w, http.StatusOK)
	if strings.Contains(w.Body.String(), issued.Token) || strings.Contains(w.Body.String(), digest) || !strings.Contains(w.Body.String(), issued.ID) {
		t.Fatal("management listing exposed credentials or omitted metadata")
	}
	expect(do(http.MethodGet, repometadata.Path(other), "", issued.Token, false, false), http.StatusUnauthorized)
	expect(do(http.MethodGet, metadata, "", "sl_status_invalid", false, false), http.StatusUnauthorized)
	expect(do(http.MethodGet, metadata, "", issued.Token+"trailing", false, false), http.StatusUnauthorized)
	expect(do(http.MethodGet, "/api/v1/repos/"+requested, "", issued.Token, false, false), http.StatusUnauthorized)
	expect(do(http.MethodGet, "/api/v1/repos/"+requested+"/settings", "", issued.Token, false, false), http.StatusUnauthorized)
	expect(do(http.MethodGet, "/api/v1/repos/"+requested+"/raw?path=test", "", issued.Token, false, false), http.StatusUnauthorized)
	expect(do(http.MethodGet, "/api/v1/auth/me", "", issued.Token, false, false), http.StatusUnauthorized)
	expect(do(http.MethodPost, tokens, create, issued.Token, false, false), http.StatusUnauthorized)
	expect(do(http.MethodPost, metadata, `{}`, issued.Token, false, false), http.StatusUnauthorized)
	expect(do(http.MethodPost, "/api/v1/ci/revision-status", `{}`, issued.Token, false, false), http.StatusUnauthorized)
	w = do(http.MethodGet, metadata, "", issued.Token, false, false)
	expect(w, http.StatusOK)
	var m repometadata.Metadata
	if json.Unmarshal(w.Body.Bytes(), &m) != nil || m.ID != requested || m.Slug != "example" || m.Visibility != "private" ||
		m.Owner != "metadataowner" || m.Description != "description from SourceLab" || m.LoreRepositoryID != strings.Repeat("b", 32) ||
		w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("unexpected repository metadata projection: %+v", m)
	}
	if cli := os.Getenv("SOURCELAB_TEST_METADATA_CLI"); cli != "" {
		server := httptest.NewTLSServer(h)
		defer server.Close()
		ca := filepath.Join(t.TempDir(), "fixture-ca.pem")
		certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
		if err := os.WriteFile(ca, certificate, 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), cli, "metadata", server.URL, requested)
		cmd.Env = append(os.Environ(), "SSL_CERT_FILE="+ca)
		cmd.Stdin = strings.NewReader(issued.Token + "\n")
		output, err := cmd.Output()
		if err != nil || json.Unmarshal(output, &m) != nil || m.ID != requested || m.Slug != "example" || strings.Contains(string(output), issued.Token) {
			t.Fatalf("actual CLI did not return expected TLS metadata: %v", err)
		}
	}
	verifyMCPRevocation := runRepositoryMetadataMCP(t, builtMetadataMCP(t), h, requested, other, issued.Token)
	execSQL("UPDATE repositories SET owner_id=? WHERE id=?", guest.User.ID, requested)
	expect(do(http.MethodGet, metadata, "", issued.Token, false, false), http.StatusUnauthorized)
	execSQL("UPDATE repositories SET owner_id=?, archived=TRUE WHERE id=?", account.User.ID, requested)
	expect(do(http.MethodGet, metadata, "", issued.Token, false, false), http.StatusUnauthorized)
	expect(do(http.MethodPost, tokens, create, "", true, true), http.StatusConflict)
	execSQL("UPDATE repositories SET archived=FALSE WHERE id=?", requested)
	execSQL("UPDATE users SET suspended=TRUE WHERE id=?", account.User.ID)
	expect(do(http.MethodGet, metadata, "", issued.Token, false, false), http.StatusUnauthorized)
	execSQL("UPDATE users SET suspended=FALSE WHERE id=?", account.User.ID)
	expect(do(http.MethodGet, metadata, "", issued.Token, false, false), http.StatusOK)
	revoke := tokens + "/" + issued.ID
	expect(do(http.MethodDelete, revoke, "", "", true, false), http.StatusUnauthorized)
	expect(do(http.MethodDelete, revoke, "", "", true, true), http.StatusNoContent)
	expect(do(http.MethodGet, metadata, "", issued.Token, false, false), http.StatusUnauthorized)

	verifyMCPRevocation()

	w = do(http.MethodPost, tokens, create, "", true, true)
	expect(w, http.StatusCreated)
	if err := json.Unmarshal(w.Body.Bytes(), &issued); err != nil {
		t.Fatal("failed to issue second metadata token")
	}
	execSQL("UPDATE repository_metadata_tokens SET expires_at=1 WHERE id=?", issued.ID)
	expect(do(http.MethodGet, metadata, "", issued.Token, false, false), http.StatusUnauthorized)
}
