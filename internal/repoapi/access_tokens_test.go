package repoapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRepositoryAccessTokenManagementPermissionsAndPersistence(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "private")
	publicID, _ := insertActiveRepository(t, db, seed, "public")
	path := "/api/v1/repos/" + repoID + "/access-tokens"
	publicPath := "/api/v1/repos/" + publicID + "/access-tokens"
	const secret = "one-time-test-secret"
	calls := 0
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, nil, Options{
		IssueRepositoryToken: func(userID, username, jti string, expiry time.Time) (string, error) {
			calls++
			if userID != seed.OwnerID || username != "owner" || !strings.HasPrefix(jti, "repo_") ||
				time.Until(expiry) < 23*time.Hour || time.Until(expiry) > 24*time.Hour {
				t.Fatalf("incorrect issuance: user %s, username %s, expiry %v", userID, username, expiry)
			}
			return secret, nil
		},
	})
	input := map[string]any{"name": "Daily mirror", "expires_in_days": 1}
	for _, tc := range []struct {
		method, path, caller string
		want                 int
	}{
		{http.MethodGet, path, "", http.StatusUnauthorized},
		{http.MethodGet, path, seed.OutsiderID, http.StatusForbidden},
		{http.MethodGet, publicPath, seed.OutsiderID, http.StatusForbidden},
		{http.MethodPost, path, seed.OutsiderID, http.StatusForbidden},
		{http.MethodDelete, path + "/" + uuid.NewString(), seed.OutsiderID, http.StatusForbidden},
	} {
		rec := request(t, mux, tc.method, tc.path, tc.caller, input)
		if rec.Code != tc.want {
			t.Fatalf("%s: status %d, want %d", tc.method, rec.Code, tc.want)
		}
	}
	for _, invalid := range []map[string]any{
		{"name": "", "expires_in_days": 1},
		{"name": "no expiry"},
		{"name": "too long expiry", "expires_in_days": 366},
		{"name": "control\x00", "expires_in_days": 1},
		{"name": strings.Repeat("x", 101), "expires_in_days": 1},
	} {
		if result := request(t, mux, http.MethodPost, path, seed.OwnerID, invalid); result.Code != http.StatusUnprocessableEntity {
			t.Fatalf("accepted an invalid token request: %d", result.Code)
		}
	}
	if calls != 0 {
		t.Fatal("invalid requests reached the issuer")
	}
	result := request(t, mux, http.MethodPost, path, seed.OwnerID, input)
	if result.Code != http.StatusCreated || result.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create: status %d, cache %q", result.Code, result.Header().Get("Cache-Control"))
	}
	created := decode[struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}](t, result)
	if created.Token != secret || created.ID == "" {
		t.Fatal("missing token or metadata")
	}
	if got := request(t, mux, http.MethodGet, path, seed.OwnerID, nil); got.Code != http.StatusOK ||
		strings.Contains(got.Body.String(), secret) || !strings.Contains(got.Body.String(), created.ID) {
		t.Fatal("listing must return metadata only")
	}
	if got := request(t, mux, http.MethodDelete, publicPath+"/"+created.ID, seed.OwnerID, nil); got.Code != http.StatusNotFound {
		t.Fatalf("cross-repo revoke: %d", got.Code)
	}
	if got := request(t, mux, http.MethodDelete, path+"/"+created.ID, seed.OwnerID, nil); got.Code != http.StatusNoContent {
		t.Fatalf("revoke: status %d", got.Code)
	}
	if got := request(t, mux, http.MethodDelete, path+"/"+created.ID, seed.OwnerID, nil); got.Code != http.StatusNotFound {
		t.Fatalf("double revoke: status %d", got.Code)
	}
	var revoked string
	if err := db.QueryRow(`SELECT revoked_at FROM repository_lore_tokens WHERE id = ?`, created.ID).Scan(&revoked); err != nil || revoked == "" {
		t.Fatal("revocation wasn't persisted")
	}
}

func TestMirrorWriteTokensRequireExplicitAdminOptIn(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, _ := insertActiveRepository(t, db, seed, "private")
	path := "/api/v1/repos/" + id + "/access-tokens"
	mux := http.NewServeMux()
	var jti string
	RegisterWithOptions(mux, db, testUserID, nil, Options{IssueRepositoryToken: func(_, _, key string, _ time.Time) (string, error) {
		jti = key
		return "disposable-secret", nil
	}})
	in := map[string]any{"name": "mirror test", "expires_in_days": 1, "mode": "mirror_write"}
	if rec := request(t, mux, http.MethodPost, path, seed.OutsiderID, in); rec.Code != http.StatusForbidden || jti != "" {
		t.Fatalf("outsider creation: %d", rec.Code)
	}
	in["mode"] = "admin"
	if rec := request(t, mux, http.MethodPost, path, seed.OwnerID, in); rec.Code != http.StatusUnprocessableEntity || jti != "" {
		t.Fatalf("invalid mode: %d", rec.Code)
	}
	in["mode"] = "mirror_write"
	if rec := request(t, mux, http.MethodPost, path, seed.OwnerID, in); rec.Code != http.StatusCreated || !strings.HasPrefix(jti, "repow_") {
		t.Fatalf("creation: %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, path, seed.OwnerID, nil); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"mode":"mirror_write"`) ||
		strings.Contains(rec.Body.String(), jti) || strings.Contains(rec.Body.String(), "disposable-secret") {
		t.Fatal("listing disclosed credentials or omitted mode")
	}
	if _, err := db.Exec("UPDATE repositories SET archived=true WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, http.MethodGet, path, seed.OwnerID, nil); !strings.Contains(rec.Body.String(), `"can_create_mirror_write":false`) {
		t.Fatal(rec.Body.String())
	}
	if rec := request(t, mux, http.MethodPost, path, seed.OwnerID, in); rec.Code != http.StatusConflict {
		t.Fatalf("archived creation: %d", rec.Code)
	}
}
