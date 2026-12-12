package repoapi

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/authapi"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/Open-VCS/VersionLab/internal/websession"
	"github.com/google/uuid"
)

func TestRepositoryCustomProperties(t *testing.T) {
	t.Setenv("VERSIONLAB_PUBLIC_URL", "http://localhost:8080")
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "properties.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	id, _ := insertActiveRepository(t, db, seed, "public")
	root := t.TempDir()
	mux := newTestMux(t, db, &fakeCLI{}, root)
	path := "/api/v1/repos/" + id + "/custom-properties"
	empty := request(t, mux, http.MethodGet, path, "", nil)
	if empty.Code != http.StatusOK || empty.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("public read: %d %s", empty.Code, empty.Body)
	}
	start := decode[customPropertiesResponse](t, empty)
	if start.Properties == nil || len(start.Properties) != 0 || len(start.Revision) != 64 {
		t.Fatalf("initial values = %+v", start)
	}
	input := customPropertiesResponse{Revision: start.Revision, Properties: []customProperty{
		{Name: " Build Tier ", Value: "Production"}, {Name: "Automation", Value: false}, {Name: "Weight", Value: 1.25},
	}}
	for user, want := range map[string]int{"": http.StatusUnauthorized, seed.OutsiderID: http.StatusForbidden} {
		if rec := request(t, mux, http.MethodPut, path, user, input); rec.Code != want {
			t.Fatalf("unauthorized edit (%q) = %d %s", user, rec.Code, rec.Body)
		}
	}
	set := request(t, mux, http.MethodPut, path, seed.OwnerID, input)
	if set.Code != http.StatusOK {
		t.Fatalf("owner update = %d %s", set.Code, set.Body)
	}
	saved := decode[customPropertiesResponse](t, set)
	if saved.Revision == start.Revision || len(saved.Properties) != 3 ||
		saved.Properties[0].Name != "Build Tier" || saved.Properties[1].Value != false || saved.Properties[2].Value != 1.25 {
		t.Fatalf("saved values = %+v", saved)
	}
	mux = newTestMux(t, db, &fakeCLI{}, root)
	published := request(t, mux, http.MethodGet, path, seed.OutsiderID, nil)
	if published.Code != http.StatusOK || published.Body.String() != set.Body.String() {
		t.Fatalf("persisted values = %d %s", published.Code, published.Body)
	}
	if old := request(t, mux, http.MethodPut, path, seed.OwnerID, input); old.Code != http.StatusConflict {
		t.Fatalf("stale edit = %d %s", old.Code, old.Body)
	}

	if _, err := db.Exec("UPDATE repositories SET visibility = 'private', archived = TRUE WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	if hidden := request(t, mux, http.MethodGet, path, seed.OutsiderID, nil); hidden.Code != http.StatusNotFound {
		t.Fatalf("private field leakage = %d %s", hidden.Code, hidden.Body)
	}
	const rawSession, rawCSRF = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA"
	now := time.Now().UTC()
	if _, err := db.Exec(`INSERT INTO sessions (id,user_id,session_token,csrf_token,created_at,expires_at,last_rotated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, uuid.NewString(), seed.OwnerID, websession.IDDigest(rawSession), websession.CSRFDigest(rawCSRF),
		now.Format(time.RFC3339Nano), now.Add(time.Hour).Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	authMux := http.NewServeMux()
	RegisterWithCLI(authMux, db, func(r *http.Request) (string, error) { return authapi.UserID(r, db) }, &fakeCLI{}, root)
	submit := func(properties, csrf, origin string) *httptest.ResponseRecorder {
		body := `{"revision":"` + saved.Revision + `","properties":` + properties + `}`
		r := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: "versionlab_session", Value: rawSession})
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		authMux.ServeHTTP(w, r)
		return w
	}
	const origin = "http://localhost:8080"
	if denied := submit("[]", "", origin); denied.Code < 400 {
		t.Fatalf("empty CSRF allowed mutation: %d", denied.Code)
	}
	if denied := submit("[]", rawCSRF, "https://untrusted.example.com"); denied.Code < 400 {
		t.Fatalf("cross-origin mutation allowed: %d", denied.Code)
	}
	for _, wrong := range []string{
		`null`, `[{"name":"x","value":null}]`, `[{"name":"x","value":[]}]`, `[{"name":"x","value":{"a":1}}]`,
		`[{"name":"x","value":9007199254740992}]`, `[{"name":"-bad","value":5}]`,
		`[{"name":"x","value":5},{"name":" X ","value":false}]`, `[{"name":"x","value":"multiline\ntext"}]`,
	} {
		if invalid := submit(wrong, rawCSRF, origin); invalid.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid value %s: %d %s", wrong, invalid.Code, invalid.Body)
		}
	}
	// Archiving protects content, not administrator-owned metadata.
	cleared := submit("[]", rawCSRF, origin)
	if cleared.Code != http.StatusOK || len(decode[customPropertiesResponse](t, cleared).Properties) != 0 {
		t.Fatalf("archived metadata replacement = %d %s", cleared.Code, cleared.Body)
	}
}
