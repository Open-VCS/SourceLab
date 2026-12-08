package mirrorpolicy

import "testing"

func TestPlan(t *testing.T) {
	a := Tip{"local-a", "same"}
	b := Tip{"peer-b", "same"}
	l := Tip{"local-l", "local-new"}
	p := Tip{"peer-p", "peer-new"}
	absent := Tip{}
	for _, test := range []struct {
		name      string
		direction Direction
		overwrite bool
		local     Tip
		peer      Tip
		base      string
		review    bool
		action    Action
		expected  string
	}{
		{"same bytes despite distinct revisions", TwoWay, false, a, b, "", false, Unchanged, ""},
		{"new pull mirror", Pull, false, absent, p, "", false, CopyLocal, ""},
		{"new push mirror", Push, false, l, absent, "", false, CopyPeer, ""},
		{"preexisting push destination", Push, false, l, p, "", false, Pause, ""},
		{"overwrite preexisting destination", Push, true, l, p, "", false, CopyPeer, "peer-p"},
		{"clean push", Push, false, l, b, "same", false, CopyPeer, "peer-b"},
		{"clean pull", Pull, false, a, p, "same", false, CopyLocal, "local-a"},
		{"divergent pull", Pull, false, l, p, "same", false, Review, ""},
		{"first pull into different files", Pull, false, l, p, "", false, Review, ""},
		{"pull with overwrite", Pull, true, l, p, "", false, CopyLocal, "local-l"},
		{"destination only edited", Push, false, a, p, "same", false, Pause, ""},
		{"two-way source local", TwoWay, false, l, b, "same", false, CopyPeer, "peer-b"},
		{"two-way source peer", TwoWay, false, a, p, "same", false, CopyLocal, "local-a"},
		{"two-way divergent", TwoWay, false, l, p, "same", false, Review, ""},
		{"two-way no common base", TwoWay, false, l, p, "", false, Review, ""},
		{"wait for human even if contents converge", TwoWay, false, a, b, "same", true, Pause, ""},
		{"do not recreate deleted branch", Push, true, l, absent, "same", false, Pause, ""},
		{"do not erase destination for missing source", Pull, true, a, absent, "", false, Pause, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := Plan(Request{test.direction, test.overwrite, test.local, test.peer, State{CommonSnapshot: test.base, ReviewOpen: test.review}})
			if err != nil || got.Action != test.action || got.ExpectedTargetRevision != test.expected {
				t.Fatalf("plan=%+v error=%v want %s with target %q", got, err, test.action, test.expected)
			}
		})
	}
}

func TestInvalidPlans(t *testing.T) {
	for _, input := range []Request{
		{Direction: "unknown"},
		{Direction: TwoWay, Overwrite: true},
		{Direction: Push, Local: Tip{Revision: "missing snapshot"}},
		{Direction: Pull, Peer: Tip{Snapshot: "missing revision"}},
	} {
		if got, err := Plan(input); err == nil {
			t.Fatalf("accepted invalid plan: %+v", got)
		}
	}
}

func TestAfterReviewRequiresVerifiedMergeAndUnmovedTips(t *testing.T) {
	local := Tip{"merged", "resolved"}
	peer := Tip{"reviewed", "peer-before"}
	review := Resolution{"merged", "reviewed"}
	for _, tc := range []struct {
		review      Resolution
		local, peer Tip
		want        Decision
	}{
		{Resolution{}, local, peer, Decision{Action: Pause, Reason: "awaiting_resolution"}},
		{review, Tip{"new", "different"}, peer, Decision{Action: Pause, Reason: "resolved_branch_moved"}},
		{review, local, Tip{"new", "different"}, Decision{Action: Pause, Reason: "reviewed_peer_moved"}},
		{review, local, peer, Decision{Action: CopyPeer, ExpectedTargetRevision: "reviewed"}},
		{review, local, Tip{"reviewed", "resolved"}, Decision{Action: Unchanged, Reason: "snapshots_match"}},
	} {
		if got := AfterReview(tc.review, tc.local, tc.peer); got != tc.want {
			t.Fatalf("got %+v, want %+v", got, tc.want)
		}
	}
}

func TestAcceptedDivergenceIsNotAnOverwriteBaseline(t *testing.T) {
	req := Request{Direction: Pull, Local: Tip{"L", "local"}, Peer: Tip{"P", "accepted"},
		State: State{CommonSnapshot: "local", AcceptedPullPeerSnapshot: "accepted"}}
	if got, err := Plan(req); err != nil || got.Action != Reviewed {
		t.Fatal(got, err)
	}
	req.Peer = Tip{"P2", "new"}
	if got, err := Plan(req); err != nil || got.Action != Review {
		t.Fatal(got, err)
	}
	req.Overwrite = true
	if got, err := Plan(req); err != nil || got.Action != CopyLocal {
		t.Fatal(got, err)
	}
}
