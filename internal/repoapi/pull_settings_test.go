package repoapi

import (
	"database/sql"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func newPullSettingsDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "pull-settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func samePullSettings(got, want pullSettings) bool {
	got.ApprovalPolicy = nil
	if got.RefreshedSourceApprovalPolicy == nil || *got.RefreshedSourceApprovalPolicy != (mergeRequirementPolicy{Effective: want.InvalidateApprovalsOnSourceRefresh}) {
		return false
	}
	got.RefreshedSourceApprovalPolicy = nil
	if got.PullCommitPolicy == nil || *got.PullCommitPolicy != (pullCommitLimits{Repository: want.PullMaxCommits, Effective: want.PullMaxCommits}) {
		return false
	}
	got.PullCommitPolicy = nil
	if got.MergeHeadRevisionPolicy == nil || got.MergeHeadRevisionPolicy.Effective != want.RequireMergeHeadRevision {
		return false
	}
	got.MergeHeadRevisionPolicy = nil
	if got.MergeDiscussionPolicy == nil || got.MergeDiscussionPolicy.Effective != want.RequireResolvedMergeThreads {
		return false
	}
	got.MergeDiscussionPolicy = nil
	if got.MergeSourceBranchPolicy == nil || *got.MergeSourceBranchPolicy != (mergeRequirementPolicy{Effective: want.RetainMergeSourceBranch}) {
		return false
	}
	got.MergeSourceBranchPolicy = nil
	codeOwnerPolicy := mergeRequirementPolicy{Effective: want.RequireCodeOwnerApproval}
	if got.CodeOwnerApprovalPolicy == nil || *got.CodeOwnerApprovalPolicy != codeOwnerPolicy {
		return false
	}
	got.CodeOwnerApprovalPolicy = nil
	if got.RequiredCheckPolicy == nil || !slices.Equal(got.RequiredCheckPolicy.Effective, want.RequiredCheckContexts) {
		return false
	}
	got.RequiredCheckPolicy = nil
	if len(got.RequiredCheckContexts) == 0 {
		got.RequiredCheckContexts = nil
	}
	return reflect.DeepEqual(got, want)
}

func TestPullSettingsPersistenceAndPermissions(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "public")
	otherID, _ := insertActiveRepository(t, db, seed, "private")
	for _, column := range []string{"pull_max_commits", "minimum_pull_approvals", "merge_message_template", "invalidate_approvals_on_source_refresh", "require_merge_head_revision", "require_resolved_merge_threads", "retain_merge_source_branch"} {
		if _, err := db.Exec("ALTER TABLE repositories DROP COLUMN " + column); err != nil {
			t.Fatal(err)
		}
	}
	for _, column := range []string{"require_code_owner_approval", "retain_merge_source_branch"} {
		if _, err := db.Exec("ALTER TABLE teams DROP COLUMN " + column); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatalf("upgrade legacy repository schema: %v", err)
	}

	path := "/api/v1/repos/" + repoID + "/pull-settings"
	root := t.TempDir()
	mux := newTestMux(t, db, &fakeCLI{}, root)
	get := func(id string) pullSettings {
		t.Helper()
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+id+"/pull-settings", seed.OwnerID, nil)
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("get settings: %d %s", rec.Code, rec.Body)
		}
		return decode[pullSettings](t, rec)
	}
	if got := get(repoID); !samePullSettings(got, pullSettings{PullsEnabled: true, InvalidateApprovalsOnSourceRefresh: true}) {
		t.Fatalf("wrong defaults: %+v", got)
	}
	valid := pullSettings{PullsEnabled: true, RetainMergeSourceBranch: true, RequireMergeHeadRevision: true, RequireCodeOwnerApproval: true, MinimumApprovals: 2, MergeMessageTemplate: "%{title}\nMerge %{source_branch} into %{target_branch}"}
	for _, method := range []string{http.MethodGet, http.MethodPatch} {
		for _, visitor := range []struct {
			user string
			want int
		}{
			{"", http.StatusUnauthorized}, {seed.OutsiderID, http.StatusForbidden},
		} {
			rec := request(t, mux, method, path, visitor.user, valid)
			if rec.Code != visitor.want {
				t.Fatalf("%s user %q got %d want %d", method, visitor.user, rec.Code, visitor.want)
			}
		}
	}
	if rec := request(t, mux, http.MethodPatch, path, seed.OwnerID, valid); rec.Code != http.StatusOK || !samePullSettings(decode[pullSettings](t, rec), valid) {
		t.Fatalf("save settings: %d %s", rec.Code, rec.Body)
	}
	for _, invalid := range []struct {
		body any
		want int
	}{
		{pullSettings{PullsEnabled: true, MinimumApprovals: -1, MergeMessageTemplate: ""}, 422}, {pullSettings{PullsEnabled: true, MinimumApprovals: 21, MergeMessageTemplate: ""}, 422}, {pullSettings{PullsEnabled: true, MinimumApprovals: 2, MergeMessageTemplate: "%{bogus}"}, 422},
		{pullSettings{PullsEnabled: true, MinimumApprovals: 2, MergeMessageTemplate: "a\x00b"}, 422}, {pullSettings{PullsEnabled: true, MinimumApprovals: 2, MergeMessageTemplate: "%{title"}, 422}, {pullSettings{PullsEnabled: true, MinimumApprovals: 2, MergeMessageTemplate: strings.Repeat("x", 1001)}, 422},
		{map[string]any{}, 422},
		{map[string]any{"minimum_approvals": 2.5, "merge_message_template": ""}, 400},
		{map[string]any{"minimum_approvals": 0, "merge_message_template": "", "unguarded": true}, 400},
	} {
		rec := request(t, mux, http.MethodPatch, path, seed.OwnerID, invalid.body)
		if rec.Code != invalid.want {
			t.Fatalf("validation %v: got %d want %d, %s", invalid.body, rec.Code, invalid.want, rec.Body)
		}
	}
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	mux = newTestMux(t, db, &fakeCLI{}, root)
	if got := get(repoID); !samePullSettings(got, valid) {
		t.Fatalf("saved settings lost after validation/migration/restart: %+v", got)
	}
	if got := get(otherID); !samePullSettings(got, pullSettings{PullsEnabled: true, InvalidateApprovalsOnSourceRefresh: true}) {
		t.Fatalf("policy affected other repository: %+v", got)
	}
	if rec := request(t, mux, http.MethodPatch, path, seed.OwnerID, map[string]bool{"pulls_enabled": false}); rec.Code != http.StatusOK {
		t.Fatalf("toggle failed: %d %s", rec.Code, rec.Body)
	}
	disabled := valid
	disabled.PullsEnabled = false
	if got := get(repoID); !samePullSettings(got, disabled) {
		t.Fatalf("feature toggle overwrote unrelated policy: %+v", got)
	}
	perms := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/permissions", seed.OwnerID, nil)
	if perms.Code != http.StatusOK || decode[repositoryPermissionsResponse](t, perms).PullsEnabled {
		t.Fatalf("feature toggle did not affect repository permissions: %d %s", perms.Code, perms.Body)
	}
	if rec := request(t, mux, http.MethodPatch, path, seed.OwnerID, pullSettings{PullsEnabled: true, InvalidateApprovalsOnSourceRefresh: true}); rec.Code != http.StatusOK || !samePullSettings(get(repoID), pullSettings{PullsEnabled: true, InvalidateApprovalsOnSourceRefresh: true}) {
		t.Fatalf("reset failed: %d %s", rec.Code, rec.Body)
	}
}

func TestRenderMergeMessageDoesNotReinterpretVariables(t *testing.T) {
	pull := mergePullRecord{ID: "123", Title: "-flag ${foo} %{id}\ntwo", SourceBranch: "feature", TargetBranch: "main"}
	want := "-flag ${foo} %{id} two\n123 feature main"
	got, err := renderMergeMessage("%{title}\n%{id} %{source_branch} %{target_branch}", pull)
	if err != nil || got != want {
		t.Fatalf("render got %q want %q (%v)", got, want, err)
	}
	if got, err := renderMergeMessage("", pull); err != nil || got != "Merge SourceLab pull request 123" {
		t.Fatalf("default rendered %q (%v)", got, err)
	}
	pull.Title = strings.Repeat("a", 1000)
	if _, err := renderMergeMessage(strings.Repeat("%{title}", 30), pull); err == nil {
		t.Fatal("expanded message exceeded size limit")
	}
}

func TestReviewPolicyUsesOnlyLatestReviewFromUniqueEligibleParticipants(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "public")
	id := uuid.NewString()
	exec := func(query string, args ...any) sql.Result {
		t.Helper()
		r, err := db.Exec(query, args...)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	exec(`INSERT INTO pull_requests (id, repository_id, author_id, title, description, state, source_branch, target_branch, created_at, updated_at)
		VALUES (?, ?, ?, 'Test', '', 'open', 'feature', 'main', ?, ?)`, id, repoID, seed.OwnerID, nowTimestamp(), nowTimestamp())
	checkWithInstance := func(required bool, want int64) {
		t.Helper()
		res := exec("UPDATE pull_requests SET updated_at = ? WHERE id = ? AND "+mergeReviewPolicy, nowTimestamp(), id, required, 0, 0)
		got, err := res.RowsAffected()
		if err != nil || got != want {
			t.Fatalf("atomic authorization = %d want %d (%v)", got, want, err)
		}
	}
	check := func(want int64) { t.Helper(); checkWithInstance(false, want) }
	writeReview := func(user, verdict, at string) {
		t.Helper()
		exec(`INSERT INTO pull_request_discussion (id, pull_request_id, author_id, body, kind, verdict, occurred_at)
			VALUES (?, ?, ?, '', 'review', ?, ?)`, uuid.NewString(), id, user, verdict, at)
	}
	check(1)
	exec("UPDATE repositories SET minimum_pull_approvals = 1 WHERE id = ?", repoID)
	check(0)
	writeReview(seed.OwnerID, "approve", "2026-12-07T18:01:00Z")
	writeReview(seed.OutsiderID, "approve", "2026-12-07T18:02:00Z")
	check(0) // Author and unaffiliated public user don't count.
	exec(`INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at) VALUES (?, ?, ?, 'read', ?)`,
		uuid.NewString(), repoID, seed.OutsiderID, nowTimestamp())
	check(1)
	exec("UPDATE repositories SET minimum_pull_approvals = 2 WHERE id = ?", repoID)
	writeReview(seed.OutsiderID, "approve", "2026-12-07T18:03:00Z")
	check(0) // Repeat reviews don't satisfy a two-approval rule.
	exec("UPDATE repositories SET minimum_pull_approvals = 0 WHERE id = ?", repoID)
	writeReview(seed.OutsiderID, "request_changes", "2026-12-07T18:04:00Z")
	check(0) // Changing the minimum doesn't bypass change requests.
	writeReview(seed.OutsiderID, "comment", "2026-12-07T18:05:00Z")
	check(0) // A comment doesn't supersede a decisive verdict.
	writeReview(seed.OutsiderID, "approve", "2026-12-07T18:06:00Z")
	check(1)
	exec("UPDATE repositories SET minimum_pull_approvals = 1 WHERE id = ?", repoID)
	exec("UPDATE users SET suspended = TRUE WHERE id = ?", seed.OutsiderID)
	check(0)
	exec("UPDATE users SET suspended = FALSE WHERE id = ?", seed.OutsiderID)
	exec("DELETE FROM repository_collaborators WHERE repository_id = ? AND user_id = ?", repoID, seed.OutsiderID)
	check(0)
	exec(`INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES (?, ?, ?, 'guest', ?)`,
		uuid.NewString(), seed.TeamNamespaceID, seed.OutsiderID, nowTimestamp())
	check(1)

	newHead := strings.Repeat("a", 64)
	exec("UPDATE pull_requests SET head_revision = ?, source_refreshed = TRUE WHERE id = ?", newHead, id)
	exec("UPDATE repositories SET invalidate_approvals_on_source_refresh = FALSE WHERE id = ?", repoID)
	check(1) // Existing repository opt-out is preserved when neither parent requires a fresh approval.
	checkWithInstance(true, 0)
	exec("UPDATE teams SET require_refreshed_source_approval = TRUE WHERE id = ?", seed.TeamNamespaceID)
	check(0)
	exec("UPDATE teams SET require_refreshed_source_approval = FALSE WHERE id = ?", seed.TeamNamespaceID)
	check(1)
	exec("UPDATE teams SET require_refreshed_source_approval = TRUE WHERE id = ?", seed.TeamNamespaceID)
	exec("UPDATE pull_request_discussion SET head_revision = ? WHERE pull_request_id = ? AND author_id = ?", newHead, id, seed.OutsiderID)
	checkWithInstance(true, 1)
}
