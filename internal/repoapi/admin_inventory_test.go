package repoapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

type inventoryTestAccount struct {
	id      string
	cookies []*http.Cookie
	csrf    string
}

func TestInstanceRepositoryInventoryPreservesPrivateACL(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "inventory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	origin := srv.URL
	t.Setenv("SOURCELAB_PUBLIC_URL", origin)
	authapi.Register(mux, db)
	registerRoutes := func() {
		identity := func(r *http.Request) (string, error) { return authapi.UserID(r, db) }
		fake := &revisionFake{byPath: map[string]map[string][]byte{"README.md": {latestRevision: []byte("secret project text")}}, latest: latestRevision}
		RegisterWithCLI(mux, db, identity, fake, t.TempDir())
	}
	registerRoutes()
	check := func(method, path string, who inventoryTestAccount, csrf bool, data string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(data))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		for _, cookie := range who.cookies {
			r.AddCookie(cookie)
		}
		if csrf {
			r.Header.Set("X-CSRF-Token", who.csrf)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d (%s)", method, path, w.Code, want, w.Body)
		}
		return w
	}
	signUp := func(name string) inventoryTestAccount {
		t.Helper()
		w := check(http.MethodPost, "/api/v1/auth/register", inventoryTestAccount{}, false, `{"username":"`+name+`","email":"`+name+`@fixture.test","password":"long-fixture-password"}`, 201)
		out := decode[struct{ User struct{ ID string } }](t, w)
		who := inventoryTestAccount{id: out.User.ID, cookies: w.Result().Cookies()}
		for _, cookie := range who.cookies {
			if cookie.Name == "sourcelab_csrf" {
				who.csrf = cookie.Value
			}
		}
		if !isUUID(who.id) || who.csrf == "" {
			t.Fatal("missing actual account or CSRF token")
		}
		return who
	}
	admin, owner := signUp("inventory-admin"), signUp("inventory-owner")
	execSQL := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	org, project, team := uuid.NewString(), uuid.NewString(), uuid.NewString()
	execSQL("INSERT INTO organisations (id,slug,name,created_at) VALUES (?,?,?,?)", org, "tools", "Tools", nowTimestamp())
	execSQL("INSERT INTO projects (id,organisation_id,slug,name,created_at) VALUES (?,?,?,?,?)", project, org, "engine", "Engine", nowTimestamp())
	execSQL("INSERT INTO memberships (id,organisation_id,user_id,role,created_at) VALUES (?,?,?,?,?)", uuid.NewString(), org, owner.id, "owner", nowTimestamp())
	execSQL("INSERT INTO organisation_teams (id,organisation_id,name_key,name,revision) VALUES (?,?,?,?,?)", team, org, "art", "Art", uuid.NewString())
	makeRepo := func(slug, visibility, status string) string {
		t.Helper()
		id := uuid.NewString()
		execSQL("INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,description,visibility,provisioning_state,lore_remote_name,created_at) VALUES (?,?,?,?,?,'secret description',?,?,?,?)", id, project, uuid.NewString(), owner.id, slug, visibility, status, "secret-remote/"+id, nowTimestamp())
		return id
	}
	private := makeRepo("private_engine", "private", "active")
	makeRepo("private-other", "private", "active")
	makeRepo("unavailable-engine", "public", "failed")
	for i := 0; i < repositoryInventoryPageSize; i++ {
		makeRepo("public-"+uuid.NewString(), "public", "active")
	}
	execSQL("INSERT INTO organisation_team_repositories (team_id,repository_id,generation) VALUES (?,?,0)", team, private)
	const list = "/api/v1/admin/repositories"
	path := list + "/" + private + "/archived"
	check(http.MethodGet, list, inventoryTestAccount{}, false, "", 401)
	check(http.MethodGet, list, owner, false, "", 403)
	check(http.MethodPut, path, owner, true, `{"archived":true}`, 403)
	check(http.MethodPut, path, admin, false, `{"archived":true}`, 403)
	check(http.MethodPut, path, admin, true, `{}`, 400)
	check(http.MethodGet, list+"?after=invalid!", admin, false, "", 400)

	filtered := check(http.MethodGet, list+"?visibility=private&q=PRIVATE_", admin, false, "", 200)
	if want := filtered.Header().Get("Cache-Control"); want != "private, no-store" {
		t.Fatal(want)
	}
	for _, forbidden := range []string{"secret description", "secret-remote", "storage_id", "settings", "lore_remote", "owner_id", "@fixture.test"} {
		if strings.Contains(filtered.Body.String(), forbidden) {
			t.Fatal("sensitive field escaped inventory", forbidden)
		}
	}
	found := decode[inventoryPage](t, filtered)
	if len(found.Items) != 1 || found.Items[0].ID != private || found.Items[0].Project != "Engine" {
		t.Fatalf("literal search or private/admin scope incorrect: %+v", found)
	}
	first := decode[inventoryPage](t, check(http.MethodGet, list, admin, false, "", 200))
	if len(first.Items) != repositoryInventoryPageSize || first.Next == nil {
		t.Fatalf("first page: %+v", first)
	}
	next := decode[inventoryPage](t, check(http.MethodGet, list+"?after="+url.QueryEscape(*first.Next), admin, false, "", 200))
	if len(next.Items) != 3 || next.Next != nil {
		t.Fatalf("second page: %+v", next)
	}
	for _, one := range first.Items {
		for _, other := range next.Items {
			if one.ID == other.ID {
				t.Fatal("previous result repeated")
			}
		}
	}

	assertNoContentACL := func() {
		t.Helper()
		for _, route := range []string{"/api/v1/repos/" + private, "/api/v1/repos/by-path/inventory-owner/private_engine", "/api/v1/repos/" + private + "/tree", "/api/v1/repos/" + private + "/raw?path=README.md", "/api/v1/repos/" + private + "/readme"} {
			check(http.MethodGet, route, admin, false, "", 404)
		}
	}
	assertNoContentACL()
	execSQL("CREATE TRIGGER veto_repo_inventory BEFORE INSERT ON repository_audit_events BEGIN SELECT RAISE(ABORT, 'veto audit'); END")
	check(http.MethodPut, path, admin, true, `{"archived":true}`, 500)
	var archived bool
	var grants int
	if err := db.QueryRow("SELECT archived FROM repositories WHERE id=?", private).Scan(&archived); err != nil || archived {
		t.Fatalf("failed audit did not roll back archive: %v %v", archived, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM organisation_team_repositories WHERE repository_id=?", private).Scan(&grants); err != nil || grants != 1 {
		t.Fatalf("failed audit did not roll back team grants: %v %v", grants, err)
	}
	execSQL("DROP TRIGGER veto_repo_inventory")
	check(http.MethodPut, path, admin, true, `{"archived":true}`, 204)
	check(http.MethodPut, path, admin, true, `{"archived":true}`, 204)
	if state := decode[inventoryPage](t, check(http.MethodGet, list+"?state=archived", admin, false, "", 200)); len(state.Items) != 1 || state.Items[0].ID != private {
		t.Fatalf("archived filter: %+v", state)
	}
	check(http.MethodPut, path, admin, true, `{"archived":false}`, 204)
	assertNoContentACL()
	var audits int
	if err := db.QueryRow("SELECT count(*) FROM repository_audit_events WHERE repository_id=? AND actor_id=? AND action IN ('archive','unarchive')", private, admin.id).Scan(&audits); err != nil || audits != 2 {
		t.Fatalf("expected two audit events, got %v (%v)", audits, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM organisation_team_repositories WHERE repository_id=?", private).Scan(&grants); err != nil || grants != 0 {
		t.Fatalf("grant incorrectly restored: %v %v", grants, err)
	}
	if root, script := os.Getenv("SOURCELAB_TEST_ADMIN_REPO_WEB"), os.Getenv("SOURCELAB_TEST_ADMIN_REPO_BROWSER"); root != "" && script != "" {
		mux.Handle("GET /_app/", http.FileServer(http.Dir(root)))
		mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]any{"name": "SourceLab"}) })
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, filepath.Join(root, "index.html")) })
		cmd := exec.CommandContext(t.Context(), "node", script, srv.URL, private)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	execSQL("UPDATE users SET is_admin=FALSE WHERE id=?", admin.id)
	check(http.MethodGet, list, admin, false, "", 403)
	check(http.MethodPut, path, admin, true, `{"archived":true}`, 403)
}
