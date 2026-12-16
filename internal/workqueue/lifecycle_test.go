package workqueue_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPullCloseHonorsInstanceAdminWithoutBypassingPrivacyOrArchives(t *testing.T) {
	db, mux := newFixture(t)
	execute(t, db, "UPDATE users SET is_admin=TRUE WHERE id='stranger'")
	repository(t, db, "public", "project", "owner", "public", "active", true, true)
	repository(t, db, "private", "project", "owner", "private", "active", true, true)
	repository(t, db, "archived", "project", "owner", "public", "active", true, true)
	execute(t, db, "UPDATE repositories SET archived=TRUE WHERE id='archived'")
	pull(t, db, "public-pr", "public", "open", "viewer")
	pull(t, db, "private-pr", "private", "open", "viewer")
	pull(t, db, "archived-pr", "archived", "open", "viewer")
	change := func(actor, id, next string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/user/work/pulls/"+id+"/state", strings.NewReader(`{"state":"`+next+`"}`))
		req.Header.Set("X-Test-User", actor)
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	for _, item := range []struct {
		name, actor, id, target string
		status                  int
	}{
		{"instance admin closes a visible pull", "stranger", "public-pr", "closed", http.StatusNoContent},
		{"instance role does not extend reopen", "stranger", "public-pr", "open", http.StatusForbidden},
		{"private pull remains concealed", "stranger", "private-pr", "closed", http.StatusNotFound},
		{"archive policy blocks closing", "owner", "archived-pr", "closed", http.StatusConflict},
	} {
		t.Run(item.name, func(t *testing.T) {
			got := change(item.actor, item.id, item.target)
			if got.Code != item.status {
				t.Fatalf("got %d want %d: %s", got.Code, item.status, got.Body)
			}
		})
	}
}

func TestDeletePullRespectsRolesAndRetainsHistory(t *testing.T) {
	db, mux := newFixture(t)
	execute(t, db, "UPDATE users SET is_admin=TRUE WHERE id='stranger'")
	execute(t, db, "INSERT INTO projects (id, team_id, slug, name, created_at) VALUES ('team-project', 'team', 'team', 'Team', ?)", createdAt)
	execute(t, db, "INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES ('team-owner', 'team', 'viewer', 'owner', ?)", createdAt)
	repository(t, db, "repo", "project", "owner", "public", "active", true, true)
	repository(t, db, "team-repo", "team-project", "owner", "private", "active", true, true)
	repository(t, db, "private", "project", "owner", "private", "active", true, true)
	repository(t, db, "archived", "project", "owner", "public", "active", true, true)
	repository(t, db, "disabled", "project", "owner", "public", "active", true, false)
	execute(t, db, "UPDATE repositories SET archived=TRUE WHERE id='archived'")
	execute(t, db, "INSERT INTO users (id, username, email, created_at) VALUES ('author', 'author', 'author@example.test', ?), ('writer', 'writer', 'writer@example.test', ?)", createdAt, createdAt)
	execute(t, db, `INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES ('author-access', 'repo', 'author', 'read', ?), ('writer-access', 'repo', 'writer', 'write', ?)`, createdAt, createdAt)
	for _, tc := range []struct {
		name, actor, repo, state, author string
		status                           int
	}{
		{"instance-admin", "stranger", "repo", "open", "owner", http.StatusNoContent},
		{"team-owner", "viewer", "team-repo", "closed", "owner", http.StatusNoContent},
		{"repository-owner", "owner", "repo", "merged", "author", http.StatusNoContent},
		{"author", "author", "repo", "open", "author", http.StatusNoContent},
		{"writer", "writer", "repo", "open", "owner", http.StatusForbidden},
		{"revoked-author", "viewer", "repo", "open", "viewer", http.StatusForbidden},
		{"private", "stranger", "private", "open", "owner", http.StatusNotFound},
		{"anonymous", "", "repo", "open", "owner", http.StatusUnauthorized},
		{"archived", "owner", "archived", "open", "owner", http.StatusConflict},
		{"pulls-disabled", "owner", "disabled", "closed", "owner", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "pull-" + tc.name
			pull(t, db, id, tc.repo, tc.state, tc.author)
			if tc.state == "merged" {
				execute(t, db, "UPDATE pull_requests SET merged_revision=?, merged_at=?, merged_by=? WHERE id=?", strings.Repeat("a", 64), updatedAt, "owner", id)
			}
			path := "pulls/" + id
			if tc.status == http.StatusNoContent {
				var detail struct {
					CanDelete bool `json:"can_delete"`
				}
				res := request(mux, tc.actor, path)
				if err := json.Unmarshal(res.Body.Bytes(), &detail); err != nil || res.Code != http.StatusOK || !detail.CanDelete {
					t.Fatalf("delete affordance: %d %s (%v)", res.Code, res.Body, err)
				}
				execute(t, db, `INSERT INTO pull_request_discussion (id, pull_request_id, author_id, body, kind, verdict, occurred_at)
					VALUES (?, ?, ?, 'retained comment', 'comment', 'comment', ?)`, id+"-comment", id, tc.author, createdAt)
			}
			res := requestMethod(mux, tc.actor, http.MethodDelete, path)
			if res.Code != tc.status {
				t.Fatalf("delete: %d want %d: %s", res.Code, tc.status, res.Body)
			}
			if tc.status != http.StatusNoContent {
				return
			}
			for _, path := range []string{path, path + "/discussion", path + "/comparison-versions"} {
				if res := request(mux, tc.actor, path); res.Code != http.StatusNotFound {
					t.Fatalf("deleted pull %q remained public: %d %s", path, res.Code, res.Body)
				}
			}
			if res := requestMethod(mux, tc.actor, http.MethodDelete, path); res.Code != http.StatusNotFound {
				t.Fatalf("repeat DELETE: %d %s", res.Code, res.Body)
			}
			var state, previous, actor, revision, mergedBy string
			if err := db.QueryRowContext(t.Context(), `SELECT state, deleted_from_state, deleted_by, COALESCE(merged_revision,''), COALESCE(merged_by,'')
				FROM pull_requests WHERE id=? AND deleted_at IS NOT NULL`, id).Scan(&state, &previous, &actor, &revision, &mergedBy); err != nil {
				t.Fatal(err)
			}
			if state != "deleted" || previous != tc.state || actor != tc.actor || (tc.state == "merged" && (revision != strings.Repeat("a", 64) || mergedBy != "owner")) {
				t.Fatalf("lost pull history: got %q, originally %q, deleted by %q, merged as %q by %q", state, previous, actor, revision, mergedBy)
			}
			var retained, audited int
			if err := db.QueryRowContext(t.Context(), `SELECT
				(SELECT COUNT(*) FROM pull_request_discussion WHERE pull_request_id=?),
				(SELECT COUNT(*) FROM repository_audit_events WHERE action='delete_pull_request' AND repository_id=? AND actor_id=?)`,
				id, tc.repo, tc.actor).Scan(&retained, &audited); err != nil || retained != 1 || audited != 1 {
				t.Fatalf("retained discussions=%d audit events=%d (error=%v)", retained, audited, err)
			}
		})
	}
	items := listResult(t, request(mux, "owner", "items?filter=all_pulls"))
	if items.Counts["all_pulls"] != 5 || len(items.Items) != 5 {
		t.Fatalf("unexpected list/counts after tombstoning: %+v", items)
	}
}

func TestDeletePullRequiresSettledMergeAndNoMirrorDependence(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "public", "active", true, true)
	for _, blocked := range []string{"queued", "preparing", "publishing", "indeterminate", "waiting_checks", "candidate", "mirror"} {
		t.Run(blocked, func(t *testing.T) {
			pull(t, db, blocked, "repo", "open", "owner")
			reason := "merge"
			switch blocked {
			case "candidate":
				execute(t, db, "UPDATE pull_requests SET merge_revision=? WHERE id=?", strings.Repeat("b", 64), blocked)
			case "mirror":
				reason = "mirror synchronization"
				execute(t, db, "INSERT INTO mirror_resolution_reviews (pull_id, peer_revision) VALUES (?, 'test-pin')", blocked)
			default:
				execute(t, db, `INSERT INTO web_merge_jobs (pull_id, id, repository_id, native_id, actor_id, source_id, target_id, head, base, state, next_at, lease, revision, reason, requested_at)
					VALUES (?, ?, 'repo', 'native', 'owner', 'source', 'target', 'head', 'base', ?, 0, '', '', '', 0)`, blocked, blocked, blocked)
			}
			path := "pulls/" + blocked
			detail := request(mux, "owner", path)
			if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), `"can_delete":false`) || !strings.Contains(detail.Body.String(), reason) {
				t.Fatalf("missing blocked-state affordance: %d %s", detail.Code, detail.Body)
			}
			res := requestMethod(mux, "owner", http.MethodDelete, path)
			if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), reason) {
				t.Fatalf("deletion of referenced pull: %d %s", res.Code, res.Body)
			}
		})
	}
	execute(t, db, "UPDATE web_merge_jobs SET state='canceled' WHERE pull_id='queued'")
	if res := requestMethod(mux, "owner", http.MethodDelete, "pulls/queued"); res.Code != http.StatusNoContent {
		t.Fatalf("settled job blocked deletion: %d %s", res.Code, res.Body)
	}
	var queueHistory string
	if err := db.QueryRowContext(t.Context(), "SELECT state FROM web_merge_jobs WHERE pull_id='queued'").Scan(&queueHistory); err != nil || queueHistory != "canceled" {
		t.Fatalf("lost canceled job history: %q %v", queueHistory, err)
	}
}

func TestDeletePullRollsBackWithoutAudit(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "public", "active", true, true)
	pull(t, db, "pull", "repo", "open", "owner")
	execute(t, db, `CREATE TRIGGER reject_delete_audit BEFORE INSERT ON repository_audit_events
		BEGIN SELECT RAISE(ABORT, 'cannot save audit'); END`)
	res := requestMethod(mux, "owner", http.MethodDelete, "pulls/pull")
	if res.Code != http.StatusInternalServerError {
		t.Fatalf("audit failure: %d %s", res.Code, res.Body)
	}
	if res := request(mux, "owner", "pulls/pull"); res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"state":"open"`) {
		t.Fatalf("deletion survived rollback: %d %s", res.Code, res.Body)
	}
}

func TestDeletePullRetainsUnconfirmedSuggestion(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "public", "active", true, true)
	pull(t, db, "pull", "repo", "open", "owner")
	execute(t, db, `INSERT INTO pull_review_threads (id, pull_id, author_id, body, base, head, file_path, side, start_line, end_line, occurred_at)
		VALUES ('thread', 'pull', 'owner', '', 'base', 'head', 'Renderer.cpp', 'head', 1, 1, ?)`, createdAt)
	execute(t, db, `INSERT INTO pull_review_suggestions (thread_id, replacement, original_sha, prepared_revision, applied_revision)
		VALUES ('thread', 'replacement text', 'original', 'prepared', '')`)
	path := "pulls/pull"
	denied := requestMethod(mux, "owner", http.MethodDelete, path)
	if denied.Code != http.StatusConflict || !strings.Contains(denied.Body.String(), "unconfirmed native update") {
		t.Fatalf("prepared suggestion did not prevent deletion: %d %s", denied.Code, denied.Body)
	}
	var before, prepared string
	var events int
	if err := db.QueryRowContext(t.Context(), `SELECT
		(SELECT state FROM pull_requests WHERE id='pull'),
		(SELECT prepared_revision FROM pull_review_suggestions WHERE thread_id='thread'),
		(SELECT COUNT(*) FROM repository_audit_events)`).Scan(&before, &prepared, &events); err != nil ||
		before != "open" || prepared != "prepared" || events != 0 {
		t.Fatalf("denial changed data: state=%q receipt=%q events=%d; error=%v", before, prepared, events, err)
	}
	execute(t, db, "UPDATE pull_review_suggestions SET applied_revision=prepared_revision WHERE thread_id='thread'")
	if got := requestMethod(mux, "owner", http.MethodDelete, path); got.Code != http.StatusNoContent {
		t.Fatalf("confirmed suggestion still blocked deletion: %d %s", got.Code, got.Body)
	}
	var applied string
	if err := db.QueryRowContext(t.Context(), "SELECT applied_revision FROM pull_review_suggestions WHERE thread_id='thread'").Scan(&applied); err != nil || applied != "prepared" {
		t.Fatalf("deleting rewrote suggestion history: %q %v", applied, err)
	}
}
