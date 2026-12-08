package workfeed

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNativeObservationBaselinesThenProjectsVerifiedHeads(t *testing.T) {
	db := database(t)
	ctx := context.Background()
	addRepo(t, db, "mine", "alice", "project-org-other", "private", "active")
	addRepo(t, db, "unlinked", "bob", "project-org-other", "public", "active")
	addRepo(t, db, "foreign", "carol", "project-org-other", "private", "active")
	addRepo(t, db, "failed", "alice", "project-org-other", "public", "failed")
	base := strings.Repeat("a", 64)
	pushed := strings.Repeat("b", 64)
	revisions := []RemoteHead{{BranchLabel: "main", Revision: base}}
	var calls int
	fail := false
	o := nativeObserver{active: make(chan struct{}, 1), reader: func(_ context.Context, caller, repo string) ([]RemoteHead, error) {
		if caller != "alice" || repo != "mine" {
			t.Errorf("reader received inaccessible candidate: %s %s", caller, repo)
		}
		calls++
		if fail {
			return nil, errors.New("remote denied")
		}
		return revisions, nil
	}}
	observed := func(caller, scope string) []item {
		t.Helper()
		return readPage(t, registered(db), caller, "?kind=revisions&scope="+scope).Items
	}
	now := time.Date(2026, 12, 7, 16, 0, 0, 0, time.UTC)
	o.refresh(ctx, db, "alice", now)
	if calls != 1 || len(observed("alice", "all")) != 0 {
		t.Fatal("baseline was incorrectly emitted")
	}
	revisions = []RemoteHead{{BranchLabel: "main", Revision: pushed}, {BranchLabel: "same-revision", Revision: pushed}, {BranchLabel: "old-branch", Revision: base}}
	o.refresh(ctx, db, "alice", now.Add(time.Second))
	if calls != 1 {
		t.Fatal("repository was polled inside its TTL")
	}
	fail = true
	o.refresh(ctx, db, "alice", now.Add(nativeRefresh))
	if calls != 2 || len(observed("alice", "all")) != 0 {
		t.Fatal("failed native observation produced activity")
	}
	fail = false
	now = now.Add(2 * nativeRefresh)
	o.refresh(ctx, db, "alice", now)
	if calls != 3 {
		t.Fatalf("expected retries, got %d calls", calls)
	}
	got := observed("alice", "all")
	if len(got) != 1 || got[0].Kind != "lore_revision_observed" || got[0].Actor != "" ||
		got[0].OccurredAt != now.Format(time.RFC3339Nano) || got[0].Href != "/alice/mine/commits?revision="+pushed {
		t.Fatalf("incorrect observed revision: %+v", got)
	}
	if len(observed("alice", "mine")) != 0 || len(observed("carol", "all")) != 0 {
		t.Fatal("anonymous native event attributed or leaked")
	}
	o.refresh(ctx, db, "alice", now.Add(nativeRefresh))
	if len(observed("alice", "all")) != 1 {
		t.Fatal("duplicate observation")
	}
	if err := RecordRevision(ctx, db, "mine", "alice", pushed, "Verified web operation"); err != nil {
		t.Fatal(err)
	}
	got = observed("alice", "mine")
	if len(got) != 1 || got[0].Kind != "lore_revision" || got[0].Actor != "alice" || len(observed("alice", "all")) != 1 {
		t.Fatalf("authoritative web completion did not replace observation: %+v", got)
	}
}

func TestNativeObserverBoundsAndRotatesCandidates(t *testing.T) {
	db := database(t)
	ctx := context.Background()
	ids := []string{"a", "b", "c", "d", "e", "f", "g"}
	for _, id := range ids {
		addRepo(t, db, id, "alice", "project-org-other", "private", "active")
	}
	// Public read alone, an unrecognized direct role and a non-active
	// owned repository are not eligible to consume any polling slots.
	addRepo(t, db, "0-public-only", "bob", "project-org-other", "public", "active")
	addRepo(t, db, "1-unknown-role", "bob", "project-org-other", "private", "active")
	addRepo(t, db, "2-not-active", "alice", "project-org-other", "private", "deleting")
	exec(t, db, "INSERT INTO repository_collaborators (id,repository_id,user_id,role) VALUES ('unknown-native','1-unknown-role','alice','viewer')")
	calls := make(chan string, len(ids)+3)
	o := nativeObserver{active: make(chan struct{}, 1), reader: func(_ context.Context, caller, repo string) ([]RemoteHead, error) {
		calls <- repo
		return nil, nil
	}}
	now := time.Now()
	o.refresh(ctx, db, "alice", now)
	if len(calls) != nativeBatch {
		t.Fatalf("batch cap not applied: %d", len(calls))
	}
	o.refresh(ctx, db, "alice", now.Add(time.Second))
	close(calls)
	seen := []string{}
	for id := range calls {
		seen = append(seen, id)
	}
	slices.Sort(seen)
	if !slices.Equal(seen, ids) {
		t.Fatalf("candidate order starved a repository: %v", seen)
	}
}

func TestRecordedPullMergeActivityUsesCompletionAndActor(t *testing.T) {
	db := database(t)
	addRepo(t, db, "pull-repo", "alice", "project-org-other", "private", "active")
	exec(t, db, `INSERT INTO pull_requests (id,repository_id,author_id,title,state,created_at,merged_at,merged_by) VALUES
		('merged','pull-repo','alice','A recorded merge','merged',?,'2026-12-07T16:00:00Z','bob'),
		('historical','pull-repo','alice','A historical merge','merged',?,NULL,NULL),
		('inconsistent','pull-repo','alice','An open pull','open',?,'2026-12-07T16:00:00Z','bob')`, clock, clock, clock)
	get := func(caller, scope string) []item {
		return readPage(t, registered(db), caller, "?kind=pulls&scope="+scope).Items
	}
	got := get("alice", "all")
	if len(got) != 4 || got[0].ID != "pull_request_merged:merged" || got[0].Actor != "bob" ||
		got[0].Href != "/dashboard/pulls/merged" || got[0].OccurredAt != "2026-12-07T16:00:00Z" {
		t.Fatalf("incorrect merge activity: %+v", got)
	}
	exec(t, db, "INSERT INTO repository_collaborators (id,repository_id,user_id,role) VALUES ('grant','pull-repo','bob','read')")
	got = get("bob", "mine")
	if len(got) != 1 || got[0].Kind != "pull_request_merged" {
		t.Fatalf("wrong merge attribution: %+v", got)
	}
	if len(get("carol", "all")) != 0 {
		t.Fatal("private merge leaked")
	}
	exec(t, db, "UPDATE repositories SET pulls_enabled=FALSE WHERE id='pull-repo'")
	if len(get("alice", "all")) != 0 {
		t.Fatal("disabled repository PR events surfaced")
	}
}
