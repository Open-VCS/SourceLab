package repoapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/organisationprofile"
	"github.com/Open-VCS/SourceLab/internal/projectapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/workdirectory"
	"github.com/google/uuid"
)

func TestOfficialOrganisationProfileViewsAndReadmes(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "profiles.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	seed := seedBase(t, db)
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	projectapi.Register(mux, db, testUserID)
	workdirectory.Register(mux, orm, testUserID)
	check := func(method, path, user string, body any, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := request(t, mux, method, path, user, body)
		if r.Code != code {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, r.Code, code, r.Body)
		}
		return r
	}
	create := func(project, slug, visibility string) repositoryResponse {
		t.Helper()
		return decode[repositoryResponse](t, check(http.MethodPost, "/api/v1/projects/"+project+"/repos", seed.OwnerID,
			map[string]any{"slug": slug, "visibility": visibility}, 201))
	}
	public := create(seed.ProjectID, organisationprofile.PublicRepository, "public")
	private := create(seed.ProjectID, organisationprofile.PrivateRepository, "private")
	if public.Owner != "test-org" || private.Owner != "test-org" || public.Slug != organisationprofile.PublicRepository || private.Slug != organisationprofile.PrivateRepository {
		t.Fatal("reserved names were not preserved in the organisation namespace")
	}
	create(seed.ProjectID, "visible-app", "public")
	create(seed.ProjectID, "internal-game", "private")
	check(http.MethodGet, "/api/v1/repos/by-path/test-org/.sourcelab", "", nil, 200)
	check(http.MethodGet, "/api/v1/repos/by-path/test-org/.sourcelab-private", "", nil, 404)
	check(http.MethodGet, "/api/v1/repos/by-path/test-org/.sourcelab-private", seed.OwnerID, nil, 200)
	check(http.MethodPatch, "/api/v1/repos/"+private.ID, seed.OwnerID, map[string]string{"visibility": "public"}, 422)
	check(http.MethodPatch, "/api/v1/repos/"+private.ID, seed.OwnerID, map[string]string{"slug": "ordinary-name"}, 422)
	for repo, content := range map[string]string{public.ID: "# Public project showcase\n", private.ID: "# Members-only release notes\n"} {
		var storageID string
		if err := db.QueryRow("SELECT storage_id FROM repositories WHERE id=?", repo).Scan(&storageID); err != nil {
			t.Fatal(err)
		}
		f.commit(filepath.Join(f.root, storageID), "README.md", content)
	}
	check(http.MethodGet, "/api/v1/repos/"+private.ID+"/readme", "", nil, 404)
	check(http.MethodGet, "/api/v1/repos/"+public.ID+"/readme", "", nil, 200)
	profile := "/api/v1/organisation-profiles/test-org"
	publish := "/api/v1/organisations/" + seed.OrgID + "/profile-visibility"
	check(http.MethodGet, profile, "", nil, 404)
	check(http.MethodGet, profile, seed.OutsiderID, nil, 404)
	old := check(http.MethodGet, profile, seed.OwnerID, nil, 200).Body.String()
	preview := check(http.MethodGet, profile+"?view=public", seed.OwnerID, nil, 200).Body.String()
	if !strings.Contains(old, private.ID) || strings.Contains(old, public.ID) ||
		!strings.Contains(preview, public.ID) || strings.Contains(preview, private.ID) || strings.Contains(preview, "internal-game") {
		t.Fatalf("README scopes differ from intended member and public scopes: %s / %s", old, preview)
	}
	check(http.MethodPut, publish, seed.OutsiderID, map[string]bool{"published": true}, 403)
	check(http.MethodPut, publish, seed.OwnerID, map[string]bool{"published": true}, 204)
	published := check(http.MethodGet, profile, "", nil, 200)
	data := published.Body.String()
	if published.Header().Get("Cache-Control") != "private, no-store" || strings.Contains(data, private.ID) ||
		strings.Contains(data, "internal-game") || strings.Contains(data, "member_organisation_id") || !strings.Contains(data, "visible-app") {
		t.Fatalf("unexpected anonymous profile output %s", data)
	}
	otherOrg, otherProject := uuid.NewString(), uuid.NewString()
	for _, row := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO organisations (id,slug,name,created_at) VALUES (?,?,?,?)", []any{otherOrg, "second-org", "Second Org", nowTimestamp()}},
		{"INSERT INTO projects (id,organisation_id,slug,name,created_at) VALUES (?,?,?,?,?)", []any{otherProject, otherOrg, "project", "Project", nowTimestamp()}},
		{"INSERT INTO memberships (id,organisation_id,user_id,role,created_at) VALUES (?,?,?,?,?)", []any{uuid.NewString(), otherOrg, seed.OwnerID, "owner", nowTimestamp()}},
	} {
		if _, err := db.Exec(row.sql, row.args...); err != nil {
			t.Fatal(err)
		}
	}
	other := create(otherProject, organisationprofile.PublicRepository, "public")
	if other.Owner != "second-org" || other.LoreRemoteName == public.LoreRemoteName {
		t.Fatal("profile repository collided across organisations")
	}

	check(http.MethodPost, "/api/v1/organisations", seed.OwnerID, map[string]string{"name": "Empty Org", "slug": "empty-org"}, 201)
	if script, root := os.Getenv("SOURCELAB_TEST_ORG_PROFILE_BROWSER"), os.Getenv("SOURCELAB_TEST_ORG_PROFILE_WEB_ROOT"); script != "" && root != "" {
		mux.Handle("GET /_app/", http.FileServer(http.Dir(root)))
		mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Test-User") == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			writeJSON(w, 200, map[string]any{"user": map[string]string{"id": seed.OwnerID, "username": "owner", "email": "owner@example.com"}})
		})
		mux.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, 200, map[string]any{"name": "SourceLab", "default_repository_visibility": "private"})
		})
		mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, filepath.Join(root, "index.html")) })
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Fixture-Actor") == "owner" {
				r.Header.Set("X-Test-User", seed.OwnerID)
			}
			mux.ServeHTTP(w, r)
		}))
		defer srv.Close()
		cmd := exec.CommandContext(t.Context(), "node", script, srv.URL, private.ID)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	}
	check(http.MethodPut, publish, seed.OwnerID, map[string]bool{"published": false}, 204)
	check(http.MethodGet, profile, "", nil, 404)
}
