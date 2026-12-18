package workqueue_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/workqueue"
)

func TestPreparedOwnerDiscussionOfferNeedsLiveScopedEvidence(t *testing.T) {
	db, _ := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "owner")
	execute(t, db, "INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES ('collab','repo','viewer','write',?)", createdAt)
	base, head, candidate := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	source, target := strings.Repeat("d", 32), strings.Repeat("e", 32)
	execute(t, db, "UPDATE pull_requests SET base_revision=?,head_revision=?,source_branch_id=?,target_branch_id=? WHERE id='pr'", base, head, source, target)
	required := true
	actor := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil }
	register := func(match workqueue.PreparedCodeOwnerMatcher) *http.ServeMux {
		mux := http.NewServeMux()
		workqueue.RegisterManagedWithMergeActions(mux, db, actor, true, func() bool { return required }, nil, match)
		return mux
	}
	calls := 0
	var after func()
	var lookupErr error
	match := func(ctx context.Context, id, repo, b, h, s, d string) ([]string, bool, error) {
		calls++
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 5*time.Second {
			t.Fatal("eligibility read does not have the five-second deadline")
		}
		if id != "viewer" || repo != "repo" || b != base || h != head || s != source || d != target {
			t.Fatal("lookup used other actor or pins")
		}
		if after != nil {
			after()
		}
		return []string{"viewer"}, true, lookupErr
	}
	mux := register(match)
	assertView := func(label string, m *http.ServeMux, user string, wantCalls int, wantReview, wantOffer, wantUnavailable bool) {
		t.Helper()
		before := calls
		r := request(m, user, "pulls/pr/discussion")
		var v struct {
			CanReview   bool             `json:"can_review"`
			Offer       *json.RawMessage `json:"prepared_owner_approval"`
			Unavailable bool             `json:"prepared_owner_unavailable"`
		}
		if r.Code != http.StatusOK || json.Unmarshal(r.Body.Bytes(), &v) != nil || v.CanReview != wantReview || (v.Offer != nil) != wantOffer || v.Unavailable != wantUnavailable || calls-before != wantCalls {
			t.Fatalf("%s: status=%d calls=%d body=%s", label, r.Code, calls-before, r.Body)
		}
	}
	assertView("ordinary unprepared", mux, "viewer", 0, true, false, false)
	execute(t, db, "UPDATE pull_requests SET merge_revision=? WHERE id='pr'", candidate)
	assertView("author", mux, "owner", 0, false, false, false)
	assertView("read-only registration", register(nil), "viewer", 0, false, false, false)
	required = false
	assertView("no effective rule", mux, "viewer", 0, false, false, false)
	required = true
	execute(t, db, "UPDATE repositories SET archived=TRUE WHERE id='repo'")
	assertView("archived repository", mux, "viewer", 0, false, false, false)
	execute(t, db, "UPDATE repositories SET archived=FALSE WHERE id='repo'")
	execute(t, db, "UPDATE pull_requests SET state='closed' WHERE id='pr'")
	assertView("closed", mux, "viewer", 0, false, false, false)
	execute(t, db, "UPDATE pull_requests SET state='open' WHERE id='pr'")
	assertView("verified", mux, "viewer", 1, false, true, false)
	lookupErr = errors.New("fixture unavailable")
	assertView("native error leaves discussion readable", mux, "viewer", 1, false, false, true)
	lookupErr = nil
	after = func() {
		execute(t, db, "UPDATE pull_requests SET merge_revision=? WHERE id='pr'", strings.Repeat("f", 64))
	}
	assertView("candidate changed during lookup", mux, "viewer", 1, false, false, false)
	after = func() { required = false }
	assertView("policy removed during lookup", mux, "viewer", 1, false, false, false)
}
