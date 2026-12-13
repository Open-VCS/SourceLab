package repoapi

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
)

func TestManualPipelineHistoryPaging(t *testing.T) {
	f := newCISharedAdminFixture(t)
	f.s.registerCIPool(f.mux)
	path := "/api/v1/repos/" + f.repoID + "/ci-pipelines"
	now := time.Now().Unix()
	add := func(i int, repo string) {
		t.Helper()
		row := cijob.PoolRun{
			ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", i), RepositoryID: repo, ActorID: f.seed.OwnerID,
			NativeID: f.nativeID, Branch: f.nativeID, Revision: f.nativeID + f.nativeID,
			State: "running", Created: now, LeaseUntil: now - 1,
		}
		if err := f.orm.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 65; i++ {
		add(i, f.repoID)
	}
	add(100, f.siblingID)
	admin := f.seed.OwnerID
	f.request(t, "GET", path+"/history", "", nil, 401)
	f.request(t, "GET", path+"/history", f.seed.OutsiderID, nil, 403)
	f.request(t, "GET", path+"/history?before=bad", admin, nil, 400)
	var legacy []ciPoolRunView
	if err := json.Unmarshal([]byte(f.request(t, "GET", path, admin, nil, 200)), &legacy); err != nil || len(legacy) != 30 {
		t.Fatalf("legacy history is not a bounded array: %d, %v", len(legacy), err)
	}
	var cursor string
	next := 65
	for _, want := range []int{30, 30, 5} {
		var page ciPoolHistoryPage
		raw := f.request(t, "GET", path+"/history?before="+cursor, admin, nil, 200)
		if err := json.Unmarshal([]byte(raw), &page); err != nil || len(page.Items) != want || (page.Before != "") != (want == 30) {
			t.Fatalf("invalid history page (%v): %s", err, raw)
		}
		for _, row := range page.Items {
			if row.RepositoryID != f.repoID || row.ID != fmt.Sprintf("00000000-0000-4000-8000-%012d", next) || row.State != "queued" {
				t.Fatalf("inconsistent history page at %d: %+v", next, row)
			}
			next--
		}
		if next == 35 {
			add(70, f.repoID) // New work after page one must not shift the older boundary.
		}
		cursor = page.Before
	}
}
