package repoapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
)

func TestPipelineScheduleNeedsRepositoryAdministration(t *testing.T) {
	f := newCISharedAdminFixture(t)
	f.s.registerCIPipelineSchedule(f.mux)
	path := "/api/v1/repos/" + f.repoID + "/ci-pipeline-schedule"
	input := map[string]any{"branch_id": f.nativeID, "interval_minutes": 30}
	for _, method := range []string{"GET", "PUT", "PATCH", "DELETE"} {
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

func TestPipelineSchedulePausePreservesRunsAndFencesAnOccurrence(t *testing.T) {
	f := newCISharedAdminFixture(t)
	f.s.registerCIPipelineSchedule(f.mux)
	path := "/api/v1/repos/" + f.repoID + "/ci-pipeline-schedule"
	toggle := func(actor string, paused bool, status int) string {
		t.Helper()
		return f.request(t, http.MethodPatch, path, actor, map[string]bool{"paused": paused}, status)
	}
	f.request(t, http.MethodPatch, path, f.seed.OwnerID, map[string]any{}, 422)
	f.request(t, http.MethodPatch, path, f.seed.OwnerID, map[string]any{"paused": nil}, 422)
	f.request(t, http.MethodPatch, path, f.seed.OwnerID, map[string]any{"paused": true, "cache": false}, 400)
	toggle(f.seed.OwnerID, true, 404)
	now := time.Now().Unix()
	pin := strings.Repeat("d", 64)
	original := cijob.PipelineSchedule{
		RepositoryID: f.repoID, NativeID: f.nativeID, ActorID: f.seed.OwnerID, Branch: strings.Repeat("c", 32),
		IntervalMinutes: 30, Parallel: true, Cache: true, NextAt: now - 30,
		Lease: "in-flight", LeaseUntil: now + 45, LastAt: now - 3600, LastRun: "queued", LastResult: "queued",
	}
	if err := f.orm.Create(&original).Error; err != nil {
		t.Fatal(err)
	}
	runs := []cijob.PoolRun{
		{ID: "queued", RepositoryID: f.repoID, NativeID: f.nativeID, Branch: original.Branch, Revision: pin, ActorID: original.ActorID, State: "queued", Created: now - 3600, ProtectedVariablePin: true},
		{ID: "active", RepositoryID: f.repoID, NativeID: f.nativeID, Branch: original.Branch, Revision: pin, ActorID: original.ActorID, State: "running", RunnerID: "worker", Lease: "work-in-progress", LeaseUntil: now + 120, Attempts: 1, Created: now - 7200, ProtectedVariablePin: true},
	}
	if err := f.orm.Create(&runs).Error; err != nil {
		t.Fatal(err)
	}
	load := func() cijob.PipelineSchedule {
		t.Helper()
		var row cijob.PipelineSchedule
		if err := f.orm.Where("repository_id=?", f.repoID).Take(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	checkPaused := func(body string, want bool) {
		t.Helper()
		var wire struct{ Paused *bool }
		if err := json.Unmarshal([]byte(body), &wire); err != nil || wire.Paused == nil || *wire.Paused != want {
			t.Fatalf("pause state was not delivered: %s (%v)", body, err)
		}
	}
	rejectStaleOccurrence := func() {
		t.Helper()
		advance := scheduleAdvance(f.orm, original, original.Lease, now, "discarded-occurrence", "queued")
		if advance.Error != nil || advance.RowsAffected != 0 {
			t.Fatalf("stale occurrence fence: affected=%d err=%v", advance.RowsAffected, advance.Error)
		}
	}
	toggle(f.seed.OutsiderID, true, 403)
	f.exec(t, "UPDATE repositories SET archived=TRUE WHERE id=?", f.repoID)
	toggle(f.seed.OwnerID, true, 409)
	if got := load(); got != original {
		t.Fatalf("an archived repository's schedule changed: %+v", got)
	}
	f.exec(t, "UPDATE repositories SET archived=FALSE WHERE id=?", f.repoID)
	checkPaused(toggle(f.seed.OwnerID, true, 200), true)
	checkPaused(f.request(t, http.MethodGet, path, f.seed.OwnerID, nil, 200), true)
	paused := original
	paused.Paused, paused.Lease, paused.LeaseUntil = true, "", 0
	if got := load(); got != paused {
		t.Fatalf("pause changed saved settings, occurrence record, or lease unexpectedly: %+v", got)
	}
	checkPaused(toggle(f.seed.OwnerID, true, 200), true)
	rejectStaleOccurrence()
	started := time.Now().Unix()
	checkPaused(toggle(f.seed.OwnerID, false, 200), false)
	resumed := load()
	seconds := int64(original.IntervalMinutes * 60)
	if resumed.NextAt < started+seconds || resumed.NextAt > time.Now().Unix()+seconds {
		t.Fatalf("resumed occurrence is not one interval in the future: %+v", resumed)
	}
	expected := paused
	expected.Paused, expected.NextAt = false, resumed.NextAt
	if resumed != expected {
		t.Fatalf("resume rewrote retained configuration or the last result: %+v", resumed)
	}
	rejectStaleOccurrence()

	// An already-resumed request is idempotent, not a new cadence.
	expected.NextAt += 17
	f.exec(t, "UPDATE ci_pipeline_schedules SET next_at=? WHERE repository_id=?", expected.NextAt, f.repoID)
	checkPaused(toggle(f.seed.OwnerID, false, 200), false)
	if got := load(); got != expected {
		t.Fatalf("idempotent resume changed the next occurrence: %+v", got)
	}
	var audit int64
	if err := f.orm.Table("repository_audit_events").Where("repository_id=? AND action IN ?", f.repoID,
		[]string{"pause_ci_pipeline_schedule", "resume_ci_pipeline_schedule"}).Count(&audit).Error; err != nil || audit != 2 {
		t.Fatalf("expected one audit event per actual pause and resume: count=%d err=%v", audit, err)
	}
	for _, want := range runs {
		var got cijob.PoolRun
		if err := f.orm.Take(&got, "id=?", want.ID).Error; err != nil || got != want {
			t.Fatalf("pause or resume touched existing %s work: %+v (%v)", want.State, got, err)
		}
	}

	// Pausing remains possible even if the saved scheduling administrator
	// no longer has access; resuming must never silently transfer authority.
	f.exec(t, "UPDATE ci_pipeline_schedules SET actor_id=? WHERE repository_id=?", f.seed.OutsiderID, f.repoID)
	checkPaused(toggle(f.seed.OwnerID, true, 200), true)
	if body := toggle(f.seed.OwnerID, false, 409); !strings.Contains(body, "save the schedule under an active administrator") {
		t.Fatalf("resume did not explain the stale owner: %s", body)
	}
	if got := load(); !got.Paused || got.ActorID != f.seed.OutsiderID {
		t.Fatalf("failed resume rewrote scheduling authority: %+v", got)
	}
}
