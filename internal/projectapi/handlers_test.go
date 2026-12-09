package projectapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	userA = "11111111-1111-4111-8111-111111111111"
	userB = "22222222-2222-4222-8222-222222222222"
	userC = "33333333-3333-4333-8333-333333333333"
)

func newTestMux(store *fakeStore) *http.ServeMux {
	mux := http.NewServeMux()
	newServer(store, func(r *http.Request) (string, error) {
		user := r.Header.Get("X-Test-User")
		if user == "" {
			return "", errors.New("no session")
		}
		return user, nil
	}).register(mux)
	return mux
}

func do(t *testing.T, mux *http.ServeMux, method, path, user, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decodeObject(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode object: %v (%s)", err, rec.Body.String())
	}
	return body
}

func decodeArray(t *testing.T, rec *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	var body []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode array: %v (%s)", err, rec.Body.String())
	}
	return body
}

func createOrg(t *testing.T, mux *http.ServeMux, user, slug string) map[string]any {
	t.Helper()
	rec := do(t, mux, http.MethodPost, "/api/v1/organisations", user,
		`{"slug":"`+slug+`","name":"`+slug+` name"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create org status = %d body=%s", rec.Code, rec.Body.String())
	}
	return decodeObject(t, rec)
}

func TestUnauthenticatedRoutes(t *testing.T) {
	mux := newTestMux(newFakeStore())
	cases := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/organisations"},
		{http.MethodPost, "/api/v1/organisations"},
		{http.MethodGet, "/api/v1/organisations/00000000-0000-4000-8000-000000000000"},
		{http.MethodGet, "/api/v1/organisations/00000000-0000-4000-8000-000000000000/members"},
		{http.MethodGet, "/api/v1/organisations/00000000-0000-4000-8000-000000000000/projects"},
		{http.MethodGet, "/api/v1/user/projects"},
		{http.MethodGet, "/api/v1/user/repository-destinations"},
		{http.MethodGet, "/api/v1/user/default-project"},
	}
	for _, tc := range cases {
		rec := do(t, mux, tc.method, tc.path, "", `{}`)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s status = %d, want 401", tc.method, tc.path, rec.Code)
			continue
		}
		if got := decodeObject(t, rec)["error"]; got != "authentication required" {
			t.Errorf("%s %s error = %v", tc.method, tc.path, got)
		}
	}
}

func TestOrganisationLifecycle(t *testing.T) {
	mux := newTestMux(newFakeStore())

	rec := do(t, mux, http.MethodPost, "/api/v1/organisations", userA, `{"slug":"acme","name":"Acme"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	org := decodeObject(t, rec)
	id, ok := org["id"].(string)
	if !ok || !validUUID(id) {
		t.Fatalf("id = %v, want uuid", org["id"])
	}
	if org["slug"] != "acme" || org["name"] != "Acme" {
		t.Fatalf("unexpected org %#v", org)
	}
	if parseTimeString(org["created_at"].(string)).IsZero() {
		t.Fatalf("created_at not parseable: %v", org["created_at"])
	}

	rec = do(t, mux, http.MethodGet, "/api/v1/organisations", userA, "")
	list := decodeArray(t, rec)
	if rec.Code != http.StatusOK || len(list) != 1 || list[0]["id"] != id {
		t.Fatalf("list = %d %#v", rec.Code, list)
	}

	rec = do(t, mux, http.MethodGet, "/api/v1/organisations", userB, "")
	if rec.Code != http.StatusOK || len(decodeArray(t, rec)) != 0 || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("non-member list body = %q", rec.Body.String())
	}

	rec = do(t, mux, http.MethodGet, "/api/v1/organisations/"+id, userA, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get as member = %d", rec.Code)
	}
	rec = do(t, mux, http.MethodGet, "/api/v1/organisations/"+id, userB, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("get as outsider = %d", rec.Code)
	}

	rec = do(t, mux, http.MethodPut, "/api/v1/organisations/"+id, userA, `{"slug":"acme2","name":"Acme 2"}`)
	if rec.Code != http.StatusOK || decodeObject(t, rec)["slug"] != "acme2" {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}

	rec = do(t, mux, http.MethodDelete, "/api/v1/organisations/"+id, userA, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", rec.Code)
	}
	rec = do(t, mux, http.MethodGet, "/api/v1/organisations/"+id, userA, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get after delete = %d", rec.Code)
	}
}

func TestOrganisationValidation(t *testing.T) {
	mux := newTestMux(newFakeStore())
	cases := []struct {
		name string
		body string
		want int
	}{
		{"empty slug", `{"slug":"","name":"Name"}`, http.StatusUnprocessableEntity},
		{"long name", `{"slug":"x","name":"` + strings.Repeat("a", 256) + `"}`, http.StatusUnprocessableEntity},
		{"malformed", `{"slug":`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, mux, http.MethodPost, "/api/v1/organisations", userA, tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d body=%s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}

	rec := do(t, mux, http.MethodGet, "/api/v1/organisations/not-a-uuid", userA, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid org id = %d", rec.Code)
	}
}

func TestMembershipAuthorizationAndLastOwner(t *testing.T) {
	mux := newTestMux(newFakeStore())
	org := createOrg(t, mux, userA, "team")
	orgID := org["id"].(string)
	membersPath := "/api/v1/organisations/" + orgID + "/members"

	rec := do(t, mux, http.MethodPost, membersPath, userB, `{"user_id":"`+userC+`","role":"developer"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-member add = %d", rec.Code)
	}

	rec = do(t, mux, http.MethodPost, membersPath, userA, `{"user_id":"`+userC+`","role":"owner"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("add owner = %d %s", rec.Code, rec.Body.String())
	}

	rec = do(t, mux, http.MethodPost, membersPath, userA, `{"user_id":"`+userB+`","role":"developer"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add developer = %d %s", rec.Code, rec.Body.String())
	}
	developer := decodeObject(t, rec)
	if developer["role"] != "developer" || developer["organisation_id"] != orgID {
		t.Fatalf("unexpected membership %#v", developer)
	}

	rec = do(t, mux, http.MethodPost, membersPath, userA, `{"user_id":"`+userB+`","role":"reporter"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate add = %d", rec.Code)
	}

	rec = do(t, mux, http.MethodGet, membersPath, userB, "")
	if rec.Code != http.StatusOK || len(decodeArray(t, rec)) != 2 {
		t.Fatalf("developer list = %d %s", rec.Code, rec.Body.String())
	}

	membershipID := developer["id"].(string)
	rec = do(t, mux, http.MethodPut, membersPath+"/"+membershipID, userA, `{"role":"maintainer"}`)
	if rec.Code != http.StatusOK || decodeObject(t, rec)["role"] != "maintainer" {
		t.Fatalf("update role = %d %s", rec.Code, rec.Body.String())
	}

	// The last owner cannot be demoted or removed.
	members := decodeArray(t, do(t, mux, http.MethodGet, membersPath, userA, ""))
	var ownerID string
	for _, m := range members {
		if m["role"] == "owner" {
			ownerID = m["id"].(string)
		}
	}
	if ownerID == "" {
		t.Fatal("owner membership not found")
	}
	rec = do(t, mux, http.MethodPut, membersPath+"/"+ownerID, userA, `{"role":"developer"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("demote last owner = %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, mux, http.MethodDelete, membersPath+"/"+ownerID, userA, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("remove last owner = %d %s", rec.Code, rec.Body.String())
	}

	// Unknown roles are rejected by the JSON boundary.
	rec = do(t, mux, http.MethodPut, membersPath+"/"+membershipID, userA, `{"role":"wizard"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown role = %d", rec.Code)
	}
	rec = do(t, mux, http.MethodPost, membersPath, userA, `{"user_id":"bad","role":"developer"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid user id = %d", rec.Code)
	}

	rec = do(t, mux, http.MethodDelete, membersPath+"/"+membershipID, userA, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("remove member = %d %s", rec.Code, rec.Body.String())
	}
}

func TestProjectAuthorizationAndIDOR(t *testing.T) {
	mux := newTestMux(newFakeStore())
	org := createOrg(t, mux, userA, "proj-org")
	orgID := org["id"].(string)
	projectsPath := "/api/v1/organisations/" + orgID + "/projects"

	rec := do(t, mux, http.MethodPost, projectsPath, userA, `{"slug":"my-project","name":"My Project"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create project = %d %s", rec.Code, rec.Body.String())
	}
	proj := decodeObject(t, rec)
	if proj["slug"] != "my-project" || proj["organisation_id"] != orgID {
		t.Fatalf("unexpected project %#v", proj)
	}
	projectID := proj["id"].(string)

	rec = do(t, mux, http.MethodPost, projectsPath, userB, `{"slug":"denied","name":"Denied"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("outsider create = %d", rec.Code)
	}

	// Developer can view but not manage projects.
	do(t, mux, http.MethodPost, "/api/v1/organisations/"+orgID+"/members", userA,
		`{"user_id":"`+userB+`","role":"developer"}`)
	rec = do(t, mux, http.MethodGet, projectsPath, userB, "")
	if rec.Code != http.StatusOK || len(decodeArray(t, rec)) != 1 {
		t.Fatalf("developer list = %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, mux, http.MethodPost, projectsPath, userB, `{"slug":"denied","name":"Denied"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("developer create = %d", rec.Code)
	}

	// A second org owned by the same caller enables the cross-org IDOR check.
	otherOrg := createOrg(t, mux, userA, "other-org")
	otherID := otherOrg["id"].(string)
	rec = do(t, mux, http.MethodGet, "/api/v1/organisations/"+otherID+"/projects/"+projectID, userA, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross-org project = %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, mux, http.MethodGet, "/api/v1/organisations/"+orgID+"/projects/"+projectID, userA, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("own project = %d", rec.Code)
	}

	rec = do(t, mux, http.MethodGet, projectsPath+"/bad", userA, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid project id = %d", rec.Code)
	}
	rec = do(t, mux, http.MethodGet, projectsPath+"/"+"00000000-0000-4000-8000-000000009999", userA, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing project = %d", rec.Code)
	}
	rec = do(t, mux, http.MethodGet, "/api/v1/organisations/nope/projects", userA, "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid org = %d", rec.Code)
	}
	rec = do(t, mux, http.MethodPost, projectsPath, userA, `{"slug":"","name":"X"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty slug = %d", rec.Code)
	}
}

func TestUserProjectsAndDefaultProject(t *testing.T) {
	store := newFakeStore()
	mux := newTestMux(store)

	rec := do(t, mux, http.MethodGet, "/api/v1/user/projects", userA, "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("empty user projects = %d %q", rec.Code, rec.Body.String())
	}

	rec = do(t, mux, http.MethodGet, "/api/v1/user/default-project", userA, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("default project = %d %s", rec.Code, rec.Body.String())
	}
	first := decodeObject(t, rec)
	if first["slug"] != "default" || first["name"] != "Default Project" {
		t.Fatalf("unexpected default project %#v", first)
	}

	rec = do(t, mux, http.MethodGet, "/api/v1/user/default-project", userA, "")
	second := decodeObject(t, rec)
	if second["id"] != first["id"] {
		t.Fatalf("default project not stable: %v vs %v", second["id"], first["id"])
	}

	rec = do(t, mux, http.MethodGet, "/api/v1/user/projects", userA, "")
	projects := decodeArray(t, rec)
	if len(projects) != 1 || projects[0]["id"] != first["id"] {
		t.Fatalf("user projects = %#v", projects)
	}

	orgs := decodeArray(t, do(t, mux, http.MethodGet, "/api/v1/organisations", userA, ""))
	desiredSlug := "default-" + simpleUUID(userA)
	if len(orgs) != 1 || orgs[0]["slug"] != desiredSlug {
		t.Fatalf("default orgs = %#v, want slug %s", orgs, desiredSlug)
	}
}

func TestRepositoryDestinationsMatchCreationPermissions(t *testing.T) {
	st := newFakeStore()
	mux := newTestMux(st)
	ctx := context.Background()
	const path = "/api/v1/user/repository-destinations"
	first := decodeArray(t, do(t, mux, http.MethodGet, path, userA, ""))
	if len(first) != 1 || first[0]["personal_default"] != true || first[0]["name"] != "Default Project" {
		t.Fatalf("default destination = %#v", first)
	}
	for _, permission := range []role{roleGuest, roleReporter, roleDeveloper, roleMaintainer} {
		slug := string(permission)
		orgID := createOrg(t, mux, userB, slug)["id"].(string)
		if err := st.CreateMembership(ctx, membership{ID: newUUID(), OrganisationID: orgID, UserID: userA, Role: permission, CreatedAt: nowUTC()}); err != nil {
			t.Fatal(err)
		}
		if err := st.CreateProject(ctx, project{ID: newUUID(), OrganisationID: orgID, Slug: "game", Name: "Game", CreatedAt: nowUTC()}); err != nil {
			t.Fatal(err)
		}
	}
	out := decodeArray(t, do(t, mux, http.MethodGet, path, userA, ""))
	if len(out) != 2 {
		t.Fatalf("destinations = %#v; want personal default and maintainer project", out)
	}
	byOrg := map[any]map[string]any{out[0]["organisation_slug"]: out[0], out[1]["organisation_slug"]: out[1]}
	if byOrg["maintainer"]["name"] != "Game" || byOrg["maintainer"]["organisation_name"] != "maintainer name" || byOrg["default-"+simpleUUID(userA)]["id"] != first[0]["id"] {
		t.Fatalf("destinations = %#v", out)
	}
}

func TestRepositoryDestinationsWithoutCreatePermission(t *testing.T) {
	st := newFakeStore()
	mux := newTestMux(st)
	ctx := context.Background()
	orgID := createOrg(t, mux, userA, "studio")["id"].(string)
	if err := st.CreateMembership(ctx, membership{ID: newUUID(), OrganisationID: orgID, UserID: userB, Role: roleGuest, CreatedAt: nowUTC()}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateProject(ctx, project{ID: newUUID(), OrganisationID: orgID, Slug: "game", Name: "Game", CreatedAt: nowUTC()}); err != nil {
		t.Fatal(err)
	}
	out := decodeArray(t, do(t, mux, http.MethodGet, "/api/v1/user/repository-destinations", userB, ""))
	if len(out) != 0 {
		t.Fatalf("guest destinations = %#v, want empty", out)
	}
}
