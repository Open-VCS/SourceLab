package repoapi

import (
	"net/http"
	"reflect"
	"testing"
)

func TestRequiredRevisionChecksSettingsPermissionValidationAndAtomicity(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	other, _ := insertActiveRepository(t, db, seed, "public")
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())
	path := "/api/v1/repos/" + repo + "/pull-settings"
	req := func(method, id string, body any, code int) *pullSettings {
		t.Helper()
		r := request(t, mux, method, path, id, body)
		if r.Code != code {
			t.Fatalf("%s %d != %d: %s", method, r.Code, code, r.Body)
		}
		if code != 200 {
			return nil
		}
		got := decode[pullSettings](t, r)
		return &got
	}
	req(http.MethodPatch, "", map[string]any{"required_check_contexts": []string{"ci/private"}}, 401)
	req(http.MethodGet, seed.OutsiderID, nil, 403)
	if got := req(http.MethodGet, seed.OwnerID, nil, 200); len(got.RequiredCheckContexts) != 0 || got.RequiredCheckContexts == nil {
		t.Fatalf("expected explicit empty default, got %v", got.RequiredCheckContexts)
	}
	req(http.MethodPatch, seed.OwnerID, map[string]any{"required_check_contexts": []string{"ci/test", "ci/build"}}, 200)
	for _, item := range [][]string{{"ci/build", "ci/build"}, {"CI/build"}, {"ci//build"}, {"ci/"}} {
		req(http.MethodPatch, seed.OwnerID, map[string]any{"required_check_contexts": item, "minimum_approvals": 7}, 422)
	}
	if _, err := db.Exec(`CREATE TRIGGER forbid_required_check_insert BEFORE INSERT ON required_revision_checks
	WHEN NEW.status_context = 'ci/broken' BEGIN SELECT RAISE(ABORT, 'injected write failure'); END`); err != nil {
		t.Fatal(err)
	}
	req(http.MethodPatch, seed.OwnerID, map[string]any{"required_check_contexts": []string{"ci/broken"}, "minimum_approvals": 7}, 500)
	mux = newTestMux(t, db, &fakeCLI{}, t.TempDir())
	if got := req(http.MethodGet, seed.OwnerID, nil, 200); !reflect.DeepEqual(got.RequiredCheckContexts, []string{"ci/build", "ci/test"}) || got.MinimumApprovals != 0 {
		t.Fatalf("rollback or restart failed: %+v", got)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM required_revision_checks WHERE repository_id=?", other).Scan(&count); err != nil || count != 0 {
		t.Fatalf("other repository checks: %d, %v", count, err)
	}
	req(http.MethodPatch, seed.OwnerID, map[string]any{"required_check_contexts": []string{}}, 200)
	if got := req(http.MethodGet, seed.OwnerID, nil, 200); len(got.RequiredCheckContexts) != 0 {
		t.Fatalf("clear failed: %v", got.RequiredCheckContexts)
	}
}
