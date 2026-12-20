package repoapi

import (
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/google/uuid"
)

func TestSerialApprovalEvidenceRetainsExactHistoricalScope(t *testing.T) {
	f := newCISharedAdminFixture(t)
	const now = int64(100)
	for _, tc := range []struct {
		name  string
		shift map[string]any
		valid bool
	}{
		{name: "identical pin", valid: true},
		{name: "revision changed", shift: map[string]any{"revision": strings.Repeat("e", 64)}},
		{name: "actor removed", shift: map[string]any{"actor_id": ""}},
		{name: "repository changed", shift: map[string]any{"repository_id": f.siblingID}},
		{name: "cancelled", shift: map[string]any{"state": "cancelled", "finished": now}},
		{name: "lease advanced", shift: map[string]any{"state": "running", "lease_until": now + 1, "attempts": 1}},
		{name: "classified already", shift: map[string]any{"serial_approval_policy": ciSerialApprovalPolicy}},
		{name: "not a serial row", shift: map[string]any{"dag_role": "root"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := cijob.PoolRun{ID: uuid.NewString(), RepositoryID: f.repoID, NativeID: f.nativeID,
				Branch: f.nativeID, Revision: strings.Repeat("b", 64), ActorID: f.seed.OwnerID, State: "queued"}
			db := f.orm.WithContext(t.Context())
			if err := db.Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			if len(tc.shift) != 0 {
				if err := db.Model(&cijob.PoolRun{}).Where("id=?", row.ID).Updates(tc.shift).Error; err != nil {
					t.Fatal(err)
				}
			}
			changed, err := saveCISerialApprovalEvidence(db, row, now, ciSerialApprovalPolicy)
			if err != nil || changed != tc.valid {
				t.Fatalf("saved %v, want %v; error: %v", changed, tc.valid, err)
			}
		})
	}
}

func TestSerialApprovalHoldDoesNotMislabelActiveOrCompletedRuns(t *testing.T) {
	for _, tc := range []struct {
		name   string
		row    cijob.PoolRun
		reason string
	}{
		{"unknown actor", cijob.PoolRun{State: "queued"}, "missing_queue_actor"},
		{"waiting for evidence", cijob.PoolRun{State: "queued", ActorID: "owner"}, "verification_pending"},
		{"cache revision", cijob.PoolRun{State: "queued", SerialApprovalPolicy: ciSerialCacheBlocked}, "cache_required"},
		{"v1 evidence waits for recheck", cijob.PoolRun{State: "queued", ActorID: "owner", SerialApprovalPolicy: ciSerialApprovalOnlyPolicy}, "verification_pending"},
		{"active v1 lease", cijob.PoolRun{State: "running", ActorID: "owner", SerialApprovalPolicy: ciSerialApprovalOnlyPolicy, LeaseUntil: 11}, ""},
		{"gated revision", cijob.PoolRun{State: "queued", SerialApprovalPolicy: ciSerialApprovalBlocked}, "approval_required"},
		{"verified revision", cijob.PoolRun{State: "queued", SerialApprovalPolicy: ciSerialApprovalPolicy}, ""},
		{"named pipeline", cijob.PoolRun{State: "queued", DAGRole: ciDAGRoot}, ""},
		{"still active", cijob.PoolRun{State: "running", LeaseUntil: 11}, ""},
		{"expired lease", cijob.PoolRun{State: "running", LeaseUntil: 10}, "missing_queue_actor"},
		{"completed", cijob.PoolRun{State: "success", Finished: 8}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := serialApprovalHold(tc.row, 10); got != tc.reason {
				t.Fatalf("hold %q, want %q", got, tc.reason)
			}
		})
	}
}

func TestSerialApprovalHoldsAppearInPipelineHistory(t *testing.T) {
	f := newCISharedAdminFixture(t)
	f.s.registerCIPool(f.mux)
	now := time.Now().Unix()
	history := "/api/v1/repos/" + f.repoID + "/ci-pipeline-history"
	expected := map[string]string{}
	for _, sample := range []struct {
		actor    string
		decision int
		lease    int64
		want     string
	}{
		{f.seed.OwnerID, ciSerialApprovalPolicy, 0, ""},
		{f.seed.OwnerID, 0, 0, "verification_pending"},
		{"", 0, 0, "missing_queue_actor"},
		{f.seed.OwnerID, ciSerialApprovalBlocked, 0, "approval_required"},
		{f.seed.OwnerID, ciSerialCacheBlocked, 0, "cache_required"},
		{"", 0, now + 60, ""},
	} {
		state := "queued"
		if sample.lease != 0 {
			state = "running"
		}
		task := cijob.PoolRun{ID: uuid.NewString(), RepositoryID: f.repoID, ActorID: sample.actor, NativeID: f.nativeID,
			Branch: f.nativeID, Revision: strings.Repeat("e", 64), State: state, Created: now, LeaseUntil: sample.lease, SerialApprovalPolicy: sample.decision}
		if err := f.orm.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
		expected[task.ID] = sample.want
	}
	data := f.request(t, "GET", history, f.seed.OwnerID, nil, 200)
	var page ciPoolHistoryPage
	if err := json.Unmarshal([]byte(data), &page); err != nil || len(page.Items) != len(expected) {
		t.Fatalf("could not read projected holds: %s %v", data, err)
	}
	for _, run := range page.Items {
		if reason, ok := expected[run.ID]; !ok || run.AdmissionHold != reason {
			t.Fatalf("run %v reported wrong hold, want %q", run, reason)
		}
	}
	if strings.Contains(data, f.seed.OwnerID) || strings.Contains(data, "lease_until") {
		t.Fatal("history leaked internal eligibility evidence")
	}
}

func TestApprovalAwarePipelineIsInspectableAndCancellableButNotClaimableByOldRunners(t *testing.T) {
	f := newCISharedAdminFixture(t)
	s := f.s
	s.registerCIPool(f.mux)
	now := time.Now().Unix()
	graph, err := cijob.NewDAGRun(uuid.NewString(), f.repoID, f.nativeID, f.nativeID, strings.Repeat("b", 64), strings.Repeat("c", 64),
		[]cijob.DAGJobSpec{{Name: "deploy", RequiresApproval: true}})
	if err != nil {
		t.Fatal(err)
	}
	parent := cijob.PoolRun{ID: graph.ID, RepositoryID: f.repoID, NativeID: f.nativeID, ActorID: f.seed.OwnerID,
		Branch: f.nativeID, Revision: graph.Revision, State: "queued", Created: now, Executor: "docker", DAGRole: ciDAGApprovalRoot}
	for _, row := range []any{&graph, &parent} {
		if err := f.orm.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	worker := cijob.SharedPoolRunner{ID: uuid.NewString(), Scope: ciSharedRepository, ScopeID: f.repoID, NativeID: f.nativeID,
		ActorID: f.seed.OwnerID, Executor: "docker", OS: "linux", Arch: "amd64", RunUntagged: true, ExpiresAt: now + 60}
	var old cijob.PoolRun
	if err := f.orm.Transaction(func(tx *gorm.DB) error {
		var err error
		old, err = s.claimCIPoolDAG(t.Context(), tx, worker, now, 0, "")
		return err
	}); err != nil || old.ID != "" {
		t.Fatalf("legacy worker admitted an approval-aware root: %+v (%v)", old, err)
	}
	url := "/api/v1/repos/" + f.repoID + "/ci-pipelines/" + parent.ID
	if view := f.request(t, "GET", url+"/jobs", f.seed.OwnerID, nil, 200); !strings.Contains(view, `"state":"awaiting_approval"`) {
		t.Fatalf("approval-aware root was not viewable: %s", view)
	}
	if view := f.request(t, "POST", url+"/cancel", f.seed.OwnerID, nil, 200); !strings.Contains(view, `"parallel":true`) {
		t.Fatalf("cancel lost parallel status: %s", view)
	}
	if view := f.request(t, "GET", url+"/jobs", f.seed.OwnerID, nil, 200); !strings.Contains(view, `"state":"cancelled"`) {
		t.Fatalf("approval-aware jobs not cancelled: %s", view)
	}
}
