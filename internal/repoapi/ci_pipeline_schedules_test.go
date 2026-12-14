package repoapi

import (
	"testing"

	"github.com/Open-VCS/SourceLab/internal/cijob"
)

func TestPipelineScheduleNeedsRepositoryAdministration(t *testing.T) {
	f := newCISharedAdminFixture(t)
	f.s.registerCIPipelineSchedule(f.mux)
	path := "/api/v1/repos/" + f.repoID + "/ci-pipeline-schedule"
	input := map[string]any{"branch_id": f.nativeID, "interval_minutes": 30}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		f.request(t, method, path, "", input, 401)
		f.request(t, method, path, f.seed.OutsiderID, input, 403)
	}
	if raw := f.request(t, "GET", path, f.seed.OwnerID, nil, 200); raw != "null\n" {
		t.Fatalf("unexpected default schedule response: %q", raw)
	}
	f.request(t, "PUT", path, f.seed.OwnerID, map[string]any{"branch_id": f.nativeID, "interval_minutes": 1}, 422)
	f.request(t, "DELETE", path, f.seed.OwnerID, nil, 204)
	var rows int64
	if err := f.orm.Model(&cijob.PipelineSchedule{}).Count(&rows).Error; err != nil || rows != 0 {
		t.Fatalf("invalid calls changed the scheduler: %d, %v", rows, err)
	}
}
