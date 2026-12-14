package repoapi

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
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

func TestMergeChecklistPrioritizesFailedRequiredChecks(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	head := strings.Repeat("b", 64)
	prior := strings.Repeat("a", 64)
	pull := seedChecklistPull(t, db, seed.OwnerID, repo, prior, head, strings.Repeat("c", 32), strings.Repeat("d", 32))
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())
	settings := "/api/v1/repos/" + repo + "/pull-settings"
	if rec := request(t, mux, http.MethodPatch, settings, seed.OwnerID, map[string]any{
		"required_check_contexts": []string{"ci/a-compile", "ci/b-lint", "ci/z-test"},
	}); rec.Code != http.StatusOK {
		t.Fatalf("configure required checks: %d %s", rec.Code, rec.Body)
	}
	report := func(revision, name, state string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO revision_status_reports
			(repository_id,revision,status_context,state,description,target_url,credential_id,updated_at)
			VALUES (?,?,?,?,'','',?,1)
			ON CONFLICT (repository_id,revision,status_context) DO UPDATE SET state=excluded.state`,
			repo, revision, name, state, uuid.NewString()); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(status, detail string) {
		t.Helper()
		path := "/api/v1/repos/" + repo + "/pulls/" + pull + "/merge"
		rec := readChecklist(t, mux, seed.OwnerID, path, http.StatusOK)
		got := checklistStatus(t, rec, map[string]string{"required_revision_checks": status})
		for _, check := range got.Checks {
			if check.Key == "required_revision_checks" && check.Detail != detail {
				t.Fatalf("required checks detail = %q, want %q", check.Detail, detail)
			}
		}
	}

	report(head, "ci/b-lint", "success")
	report(prior, "ci/z-test", "failure")
	expect(checkPending, "1 of 3 required external checks passed. ci/a-compile: not reported.")
	report(head, "ci/z-test", "failure")
	expect(checkFailed, "1 of 3 required external checks passed. ci/z-test: failed.")
	report(head, "ci/a-compile", "running")
	report(head, "ci/z-test", "cancelled")
	expect(checkFailed, "1 of 3 required external checks passed. ci/z-test: cancelled.")
	report(head, "ci/z-test", "success")
	expect(checkPending, "2 of 3 required external checks passed. ci/a-compile: running.")
	report(head, "ci/a-compile", "success")
	expect(checkPassed, "All 3 required external checks passed for the pinned source revision.")
}
