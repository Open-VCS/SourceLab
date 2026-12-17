package adminapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/mergejob"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestBackgroundJobsReadOnlyRedactedAndAdminOnly(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("administrator", "admin@example.test", "password-long-enough")
	member := e.register("member", "member@example.test", "password-long-enough")
	orm, err := store.OpenGORMFromDB(e.db)
	if err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/admin/background-jobs?queue="
	if got := e.request(http.MethodGet, path+"ci", testClient{}, nil); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", got.Code)
	}
	if got := e.request(http.MethodGet, path+"ci", member, nil); got.Code != http.StatusForbidden {
		t.Fatalf("member: %d", got.Code)
	}
	if got := e.request(http.MethodGet, path+"unknown", admin, nil); got.Code != http.StatusBadRequest {
		t.Fatalf("unknown queue: %d", got.Code)
	}
	if got := e.request(http.MethodPost, path+"ci", admin, nil); got.Code != http.StatusMethodNotAllowed {
		t.Fatalf("mutating request: %d", got.Code)
	}
	const secret = "do-not-expose"
	const repo = "repository-id"
	now := int64(1)
	rows := []struct {
		queue           string
		row             any
		id, state, repo string
	}{
		{"pipeline_schedules", &cijob.PipelineSchedule{RepositoryID: repo, ActorID: secret, NativeID: secret, Branch: secret, Lease: secret, IntervalMinutes: 30, NextAt: now}, repo, "not_run", repo},
		{"ci", &cijob.PoolRun{ID: "pool", RepositoryID: repo, Lease: secret, State: "queued", Created: now}, "pool", "queued", repo},
		{"revision_checks", &cijob.Job{ID: "check", RunnerID: "runner", Lease: secret, State: "queued", Created: now}, "check", "queued", repo},
		{"merges", &mergejob.Job{ID: "merge", PullID: "pull", RepositoryID: repo, Lease: secret, State: "publishing", RequestedAt: now}, "merge", "publishing", repo},
		{"mirrors", &mirrorjob.Job{ID: "mirror", RepositoryID: repo, PeerRef: secret, NextDue: now, Status: "synced"}, "mirror", "disabled", repo},
		{"webhooks", &repositoryhook.Delivery{ID: "delivery", SourceRepositoryID: repo, Payload: secret, State: "failed", CreatedAt: now}, "delivery", "failed", repo},
	}
	if err := orm.Create(&cijob.Runner{ID: "runner", RepositoryID: repo, Digest: secret}).Error; err != nil {
		t.Fatal(err)
	}
	for _, test := range rows {
		if err := orm.Create(test.row).Error; err != nil {
			t.Fatal(err)
		}
		t.Run(test.queue, func(t *testing.T) {
			got := e.request(http.MethodGet, path+test.queue, admin, nil)
			if got.Code != http.StatusOK || got.Header().Get("Cache-Control") != "private, no-store" || strings.Contains(got.Body.String(), secret) {
				t.Fatalf("unsafe queue response: %d %s", got.Code, got.Body)
			}
			runnerID := ""
			if test.queue == "revision_checks" {
				runnerID = "runner"
			}
			var q backgroundQueue
			if err := json.Unmarshal(got.Body.Bytes(), &q); err != nil {
				t.Fatal(err)
			}
			if len(q.Jobs) != 1 || q.HasMore || q.SampledAt.IsZero() {
				t.Fatalf("unexpected snapshot: %+v", q)
			}
			row := q.Jobs[0]
			if test.queue == "pipeline_schedules" {
				if row.SchedulePaused == nil || *row.SchedulePaused {
					t.Fatalf("active schedule must explicitly report false: %s", got.Body)
				}
			} else if row.SchedulePaused != nil || strings.Contains(got.Body.String(), `"schedule_paused"`) {
				t.Fatalf("non-schedule queue gained a schedule-only field: %s", got.Body)
			}
			row.SchedulePaused = nil
			if row != (backgroundJob{ID: test.id, RepositoryID: test.repo, RunnerID: runnerID, State: test.state, ObservedUnix: now}) {
				t.Fatalf("unexpected snapshot: %+v", q)
			}
		})
	}
	filtered := e.request(http.MethodGet, path+"revision_checks&q=runner&state=queued", admin, nil)
	var exact backgroundQueue
	if err := json.Unmarshal(filtered.Body.Bytes(), &exact); err != nil || len(exact.Jobs) != 1 {
		t.Fatalf("cannot find job by runner and state: %v %s", err, filtered.Body)
	}
	filtered = e.request(http.MethodGet, path+"revision_checks&q=runner&state=failed", admin, nil)
	if err := json.Unmarshal(filtered.Body.Bytes(), &exact); err != nil || len(exact.Jobs) != 0 {
		t.Fatalf("state filter did not narrow jobs: %v %s", err, filtered.Body)
	}
	runs := make([]cijob.PoolRun, backgroundJobLimit)
	for i := range runs {
		runs[i] = cijob.PoolRun{ID: uuid.NewString(), RepositoryID: repo, State: "queued", Created: int64(i + 2)}
	}
	if err := orm.Create(&runs).Error; err != nil {
		t.Fatal(err)
	}
	got := e.request(http.MethodGet, path+"ci", admin, nil)
	var q backgroundQueue
	if err := json.Unmarshal(got.Body.Bytes(), &q); err != nil {
		t.Fatal(err)
	}
	if !q.HasMore || len(q.Jobs) != backgroundJobLimit || q.Jobs[0].ID != runs[len(runs)-1].ID || q.Jobs[len(q.Jobs)-1].ID != runs[0].ID {
		t.Fatalf("unexpected limit/order: %+v", q)
	}
}

func TestBackgroundScheduleReportsDecisionAndPauseSeparatelyFromNextTime(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("administrator", "admin@example.test", "password-long-enough")
	orm, err := store.OpenGORMFromDB(e.db)
	if err != nil {
		t.Fatal(err)
	}
	schedules := []cijob.PipelineSchedule{
		{RepositoryID: "evaluated", IntervalMinutes: 30, LastAt: 100, NextAt: 1900, Paused: true, LastResult: "branch_unavailable", LastRun: "private-run"},
		{RepositoryID: "new", IntervalMinutes: 30, NextAt: 2000},
	}
	if err := orm.Create(&schedules).Error; err != nil {
		t.Fatal(err)
	}
	got := e.request(http.MethodGet, "/api/v1/admin/background-jobs?queue=pipeline_schedules", admin, nil)
	var result struct {
		Jobs []struct {
			ID             string `json:"id"`
			Time           int64  `json:"time_unix"`
			LastDecision   *int64 `json:"last_decision_unix"`
			SchedulePaused *bool  `json:"schedule_paused"`
			State          string `json:"state"`
		} `json:"jobs"`
	}
	if got.Code != http.StatusOK || strings.Contains(got.Body.String(), "private-run") || json.Unmarshal(got.Body.Bytes(), &result) != nil {
		t.Fatalf("unexpected snapshot: %d %s", got.Code, got.Body)
	}
	if len(result.Jobs) != 2 || result.Jobs[0].ID != "evaluated" || result.Jobs[0].Time != 1900 || result.Jobs[0].LastDecision == nil || *result.Jobs[0].LastDecision != 100 ||
		result.Jobs[0].SchedulePaused == nil || !*result.Jobs[0].SchedulePaused || result.Jobs[0].State != "branch_unavailable" ||
		result.Jobs[1].SchedulePaused == nil || *result.Jobs[1].SchedulePaused || result.Jobs[1].State != "not_run" ||
		result.Jobs[1].ID != "new" || result.Jobs[1].Time != 2000 || result.Jobs[1].LastDecision != nil {
		t.Fatalf("did not distinguish the last decision, pause and saved cursor: %s", got.Body)
	}
}

func TestBackgroundJobsPageByTimeAndID(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("administrator", "admin@example.test", "password-long-enough")
	orm, err := store.OpenGORMFromDB(e.db)
	if err != nil {
		t.Fatal(err)
	}
	// Put the page boundary inside a tie while still spanning distinct times.
	var runs []cijob.PoolRun
	var mirrors []mirrorjob.Job
	var schedules []cijob.PipelineSchedule
	for i := 0; i < 56; i++ {
		id := fmt.Sprintf("job-%02d", i)
		repo := fmt.Sprintf("repo-%02d", i)
		timestamp := int64(i / 30)
		runs = append(runs, cijob.PoolRun{ID: id, RepositoryID: repo, State: "queued", Created: timestamp})
		mirrors = append(mirrors, mirrorjob.Job{ID: id, RepositoryID: repo, Status: "synced", Enabled: true, NextDue: timestamp})
		schedules = append(schedules, cijob.PipelineSchedule{RepositoryID: id, IntervalMinutes: 30, NextAt: timestamp, Paused: i%2 == 0, LastResult: "approval_required"})
	}
	for _, rows := range []any{&runs, &mirrors, &schedules} {
		if err := orm.Create(rows).Error; err != nil {
			t.Fatal(err)
		}
	}
	const path = "/api/v1/admin/background-jobs?queue="
	for _, queue := range []string{"ci", "mirrors", "pipeline_schedules"} {
		t.Run(queue, func(t *testing.T) {
			var ids []string
			cursor := ""
			for range 3 {
				got := e.request(http.MethodGet, path+queue+cursor, admin, nil)
				var page backgroundQueue
				if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &page) != nil {
					t.Fatalf("response %d: %s", got.Code, got.Body)
				}
				for _, item := range page.Jobs {
					if queue == "pipeline_schedules" && (item.SchedulePaused == nil || *item.SchedulePaused != (len(ids)%2 == 0)) {
						t.Fatalf("repository pause did not stay with its row across the cursor: %+v", item)
					}
					ids = append(ids, item.ID)
				}
				if page.NextAfter == nil {
					if page.HasMore {
						t.Fatal("missing cursor")
					}
					break
				}
				if !page.HasMore || len(page.Jobs) != backgroundJobLimit {
					t.Fatalf("uneven page: %+v", page)
				}
				cursor = "&after=" + *page.NextAfter
				if queue == "ci" {
					mismatch := e.request(http.MethodGet, path+"mirrors"+cursor, admin, nil)
					if mismatch.Code != http.StatusBadRequest {
						t.Fatalf("cursor was accepted for the wrong queue: %d %s", mismatch.Code, mismatch.Body)
					}
				}
			}
			if len(ids) != len(runs) {
				t.Fatalf("expected %d jobs, got %v", len(runs), ids)
			}
			for i, id := range ids {
				want := i
				if queue == "ci" {
					want = len(runs) - 1 - i
				}
				if id != runs[want].ID {
					t.Fatalf("job %d = %s, want %s", i, id, runs[want].ID)
				}
			}
		})
	}
	got := e.request(http.MethodGet, path+"pipeline_schedules&q=job-26&state=approval_required", admin, nil)
	var filtered backgroundQueue
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &filtered) != nil || len(filtered.Jobs) != 1 || filtered.Jobs[0].ID != "job-26" || filtered.Jobs[0].State != "approval_required" {
		t.Fatalf("wrong filtered schedule response: HTTP %d %s", got.Code, got.Body)
	}
	for _, after := range []string{"malformed", strings.Repeat("x", 257)} {
		if got := e.request(http.MethodGet, path+"ci&after="+after, admin, nil); got.Code != http.StatusBadRequest {
			t.Fatalf("invalid cursor: %d %s", got.Code, got.Body)
		}
	}
}

func TestBackgroundPipelineFiltersRespectLeaseExpiry(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("administrator", "admin@example.test", "password-long-enough")
	orm, err := store.OpenGORMFromDB(e.db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	rows := []cijob.PoolRun{
		{ID: "expired", RunnerID: "former-runner", State: "running", LeaseUntil: now - 3600, Created: 1},
		{ID: "active", RunnerID: "current-runner", State: "running", LeaseUntil: now + 3600, Created: 2},
		{ID: "completed", RunnerID: "finished-runner", State: "success", Finished: now, LeaseUntil: now - 1, Created: 3},
	}
	if err := orm.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct{ filter, id, runner string }{
		{"state=queued", "expired", ""},
		{"state=running", "active", "current-runner"},
		{"state=success", "completed", "finished-runner"},
		{"q=current-runner", "active", "current-runner"},
		{"q=former-runner", "", ""},
	} {
		got := e.request(http.MethodGet, "/api/v1/admin/background-jobs?queue=ci&"+want.filter, admin, nil)
		var q backgroundQueue
		if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &q) != nil {
			t.Fatalf("%s: unexpected queue response: %d %s", want.filter, got.Code, got.Body)
		}
		if want.id == "" && len(q.Jobs) == 0 {
			continue
		}
		if len(q.Jobs) != 1 || q.Jobs[0].ID != want.id || q.Jobs[0].RunnerID != want.runner {
			t.Errorf("%s: unexpected queue response: %d %s", want.filter, got.Code, got.Body)
		}
	}
	var stored cijob.PoolRun
	if err := orm.First(&stored, "id = ?", "expired").Error; err != nil ||
		stored.State != "running" || stored.RunnerID != "former-runner" {
		t.Fatalf("inspection must not mutate the attempt: %+v, %v", stored, err)
	}
}

func TestExpiredRevisionCheckUsesCurrentBackgroundStatus(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("administrator", "admin@example.test", "password-long-enough")
	orm, err := store.OpenGORMFromDB(e.db)
	if err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(&cijob.Runner{ID: "runner", RepositoryID: "repository"}).Error; err != nil {
		t.Fatal(err)
	}
	rows := []cijob.Job{
		{ID: "expired", RunnerID: "runner", Revision: "a", State: "running", Created: 1, Lease: "private-lease", LeaseUntil: 1},
		{ID: "active", RunnerID: "runner", Revision: "b", State: "running", Created: 1, LeaseUntil: time.Now().Add(time.Hour).Unix()},
		{ID: "finished", RunnerID: "runner", Revision: "c", State: "failure", Created: 1, LeaseUntil: 1, Finished: 2},
	}
	if err := orm.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, example := range []struct{ state, id string }{
		{"queued", "expired"}, {"running", "active"}, {"failure", "finished"},
	} {
		got := e.request(http.MethodGet, "/api/v1/admin/background-jobs?queue=revision_checks&state="+example.state, admin, nil)
		var page backgroundQueue
		if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &page) != nil ||
			len(page.Jobs) != 1 || page.Jobs[0].ID != example.id || page.Jobs[0].RunnerID != "runner" ||
			page.Jobs[0].State != example.state || strings.Contains(got.Body.String(), "private-lease") {
			t.Fatalf("filter %s: %d %s", example.state, got.Code, got.Body)
		}
	}
	var stored cijob.Job
	if err := orm.Take(&stored, "id = ?", "expired").Error; err != nil || stored.State != "running" || stored.Lease != "private-lease" {
		t.Fatalf("read changed the stored attempt: %+v (%v)", stored, err)
	}
}

func TestBackgroundWebhookFiltersRespectLeaseExpiry(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("administrator", "admin@example.test", "password-long-enough")
	orm, err := store.OpenGORMFromDB(e.db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	rows := []repositoryhook.Delivery{
		{ID: "expired", EndpointID: "hook", State: "sending", LeaseID: "private-lease", LeaseUntil: now - 3600, CreatedAt: 1},
		{ID: "active", EndpointID: "hook", State: "sending", LeaseUntil: now + 3600, CreatedAt: 2},
		{ID: "scheduled", EndpointID: "hook", State: "queued", DueAt: now + 3600, CreatedAt: 3},
		{ID: "delivered", EndpointID: "hook", State: "delivered", LeaseUntil: now - 3600, CreatedAt: 4},
		{ID: "ready", EndpointID: "hook", State: "queued", DueAt: now - 3600, CreatedAt: 6},
		{ID: "failed", EndpointID: "hook", State: "failed", LeaseUntil: now - 3600, CreatedAt: 5},
	}
	if err := orm.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		state string
		ids   []string
	}{
		{"queued", []string{"ready", "scheduled", "expired"}},
		{"sending", []string{"active"}},
		{"delivered", []string{"delivered"}},
		{"failed", []string{"failed"}},
	} {
		got := e.request(http.MethodGet, "/api/v1/admin/background-jobs?queue=webhooks&state="+want.state, admin, nil)
		var queue struct {
			Jobs []struct {
				ID          string `json:"id"`
				State       string `json:"state"`
				NextAttempt *int64 `json:"next_attempt_unix"`
			}
			SampledAt time.Time `json:"sampled_at"`
		}
		if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &queue) != nil || len(queue.Jobs) != len(want.ids) ||
			strings.Contains(got.Body.String(), "private-lease") {
			t.Fatalf("%s: unexpected queue response: %d %s", want.state, got.Code, got.Body)
		}
		for i, job := range queue.Jobs {
			if job.ID != want.ids[i] || job.State != want.state {
				t.Errorf("%s: unexpected job: %+v", want.state, job)
			}
			if want.state == "queued" {
				expectedAt := queue.SampledAt.Unix()
				if job.ID == "scheduled" {
					expectedAt = now + 3600
				}
				if job.NextAttempt == nil || *job.NextAttempt != expectedAt {
					t.Errorf("%s: next attempt should be %d, got: %s", job.ID, expectedAt, got.Body)
				}
			} else if job.NextAttempt != nil {
				t.Errorf("next attempt should be omitted for %s: %s", want.state, got.Body)
			}
		}
	}
	var stored repositoryhook.Delivery
	if err := orm.First(&stored, "id = ?", "expired").Error; err != nil ||
		stored.State != "sending" || stored.LeaseID != "private-lease" || stored.LeaseUntil != rows[0].LeaseUntil {
		t.Fatalf("inspection must not mutate the delivery: %+v, %v", stored, err)
	}
}

func TestBackgroundMergeJobsFilterByExactOutcome(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("administrator", "admin@example.test", "password-long-enough")
	orm, err := store.OpenGORMFromDB(e.db)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"queued", "preparing", "publishing", "merged", "failed", "cancelled", "indeterminate"} {
		job := mergejob.Job{ID: "job-" + state, PullID: "pull-" + state, RepositoryID: "repo", State: state, RequestedAt: 1}
		if err := orm.Create(&job).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []string{"publishing", "indeterminate", "failed"} {
		got := e.request(http.MethodGet, "/api/v1/admin/background-jobs?queue=merges&state="+state, admin, nil)
		var q backgroundQueue
		if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &q) != nil ||
			len(q.Jobs) != 1 || q.Jobs[0].ID != "job-"+state || q.Jobs[0].State != state {
			t.Fatalf("filter %s: %d %s", state, got.Code, got.Body)
		}
	}
}

func TestBackgroundMirrorJobsFilterByDisplayedOutcome(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("administrator", "admin@example.test", "password-long-enough")
	orm, err := store.OpenGORMFromDB(e.db)
	if err != nil {
		t.Fatal(err)
	}
	const failed = "local_publish_candidate_lore_stage_failed"
	for _, row := range []mirrorjob.Job{
		{ID: "failed", RepositoryID: "repo1", Status: failed, Enabled: true},
		{ID: "running", RepositoryID: "repo2", Status: failed, Enabled: true, LeaseUntil: time.Now().Add(time.Hour).Unix()},
		{ID: "disabled", RepositoryID: "repo3", Status: failed},
		{ID: "legacy", RepositoryID: "repo4", Status: "older_status", Enabled: true},
	} {
		if err := orm.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for state, id := range map[string]string{failed: "failed", "running": "running", "disabled": "disabled", "older_status": "legacy"} {
		got := e.request(http.MethodGet, "/api/v1/admin/background-jobs?queue=mirrors&state="+state, admin, nil)
		var q backgroundQueue
		if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &q) != nil ||
			len(q.Jobs) != 1 || q.Jobs[0].ID != id || q.Jobs[0].State != state {
			t.Fatalf("filter %s: %d %s", state, got.Code, got.Body)
		}
	}
}

func TestBackgroundMergeJobsDistinguishPreparationExpiry(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("administrator", "admin@example.test", "password-long-enough")
	orm, err := store.OpenGORMFromDB(e.db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	rows := []mergejob.Job{
		{ID: "queued", PullID: "pull-queued", State: "queued"},
		{ID: "checks", PullID: "pull-checks", State: "waiting_checks", NextAt: now + 3600},
		{ID: "expired", PullID: "pull-expired", State: "preparing", NextAt: now - 3600, Lease: "private-lease"},
		{ID: "active", PullID: "pull-active", State: "preparing", NextAt: now + 3600, Lease: "private-lease"},
		{ID: "verification", PullID: "pull-verification", State: "publishing", NextAt: now - 3600, Lease: "private-lease"},
	}
	if err := orm.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct{ state, id string }{
		{"queued", "queued"}, {"waiting_checks", "checks"}, {"preparation_expired", "expired"},
		{"preparing", "active"}, {"publishing", "verification"},
	} {
		got := e.request(http.MethodGet, "/api/v1/admin/background-jobs?queue=merges&state="+want.state, admin, nil)
		var page backgroundQueue
		if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &page) != nil ||
			len(page.Jobs) != 1 || page.Jobs[0].ID != want.id || page.Jobs[0].State != want.state ||
			strings.Contains(got.Body.String(), "private-lease") {
			t.Fatalf("filter %s: %d %s", want.state, got.Code, got.Body)
		}
	}
	var stored mergejob.Job
	if err := orm.Take(&stored, "id = ?", "expired").Error; err != nil ||
		stored.State != "preparing" || stored.NextAt != now-3600 || stored.Lease != "private-lease" {
		t.Fatalf("inspection changed the stored merge: %+v (%v)", stored, err)
	}
}
