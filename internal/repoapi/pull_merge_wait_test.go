package repoapi

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mergejob"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestExplicitCheckWaitTransitions(t *testing.T) {
	if !mergeScratchAvailable {
		t.Skip("native merge queue not available on this platform")
	}
	for _, tc := range []struct{ change, state, reason string }{
		{"pending", "waiting_checks", ""},
		{"wrong-revision", "waiting_checks", ""},
		{"success", "queued", ""},
		{"add-context", "failed", "changed"},
		{"remove-context", "failed", "changed"},
		{"failure", "failed", "checks_failed"},
		{"cancelled-report", "failed", "checks_failed"},
		{"revoked", "failed", "changed"},
		{"revised", "failed", "changed"},
		{"late-source-branch-retention", "failed", "changed"},
		{"late-discussion", "failed", "changed"},
		{"expired", "failed", "wait_expired"},
		{"disabled", "failed", "changed"},
		{"actor-cancelled", "cancelled", ""},
	} {
		t.Run(tc.change, func(t *testing.T) {
			db := newPullSettingsDB(t)
			seed := seedBase(t, db)
			repo, _ := insertActiveRepository(t, db, seed, "private")
			head, base, source, target := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 32), strings.Repeat("d", 32)
			pull := seedChecklistPull(t, db, seed.OwnerID, repo, base, head, source, target)
			var native string
			if err := db.QueryRow("SELECT lore_repository_id FROM repositories WHERE id=?", repo).Scan(&native); err != nil {
				t.Fatal(err)
			}
			orm, err := store.OpenGORMFromDB(db)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{
				Seed:   map[string]any{queueMergeSetting: true, instanceconfig.RequiredWebMergeChecksKey: []string{"ci/build"}},
				Getenv: func(string) (string, bool) { return "", false },
			})
			if err != nil {
				t.Fatal(err)
			}
			s := Server{orm: orm, configuration: cfg, mergeQueueWorker: true}
			now := time.Now()
			j := mergejob.Job{PullID: pull, ID: uuid.NewString(), RepositoryID: repo, NativeID: native, ActorID: seed.OwnerID,
				Head: head, Base: base, SourceID: source, TargetID: target, State: mergeWaitingChecks, RequestedAt: now.Unix(),
				DeleteSourceBranch: true}
			if err = orm.WithContext(t.Context()).Transaction(func(tx *gorm.DB) error {
				if err := s.admitCheckWait(tx, &j); err != nil {
					return err
				}
				return tx.Create(&j).Error
			}); err != nil {
				t.Fatal(err)
			}
			if j.WaitContexts != `["ci/build"]` {
				t.Fatalf("wrong frozen context: %s", j.WaitContexts)
			}
			setPolicy := func(key, value string) {
				t.Helper()
				if _, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{key: json.RawMessage(value)}); err != nil {
					t.Fatal(err)
				}
			}
			exec := func(q string, args ...any) {
				t.Helper()
				if _, err := db.Exec(q, args...); err != nil {
					t.Fatal(err)
				}
			}
			report := func(pin, state string) {
				t.Helper()
				exec(`INSERT INTO revision_status_reports (repository_id,revision,status_context,state,description,target_url,credential_id,updated_at)
					VALUES (?,?, 'ci/build',?, '', '', ?, ?)`, repo, pin, state, uuid.NewString(), nowTimestamp())
			}
			switch tc.change {
			case "wrong-revision":
				report(base, "success")
			case "success":
				report(head, "success")
			case "add-context":
				setPolicy(instanceconfig.RequiredWebMergeChecksKey, `["ci/build","ci/extra"]`)
			case "remove-context":
				setPolicy(instanceconfig.RequiredWebMergeChecksKey, `[]`)
			case "failure":
				report(head, "failure")
			case "cancelled-report":
				report(head, "cancelled")
			case "revoked":
				exec("UPDATE users SET suspended=TRUE WHERE id=?", seed.OwnerID)
			case "revised":
				exec("UPDATE pull_requests SET head_revision=? WHERE id=?", base, pull)
			case "late-source-branch-retention":
				setPolicy(instanceconfig.RetainMergeSourceBranchKey, "true")
				report(head, "success")
			case "late-discussion":
				setPolicy(instanceconfig.RequireResolvedMergeThreadsKey, "true")
				exec(`INSERT INTO pull_review_threads (id,pull_id,author_id,body,base,head,file_path,side,start_line,end_line,occurred_at)
					VALUES (?,?,?,'Resolve before merge',?,?,'README.md','head',1,1,?)`, uuid.NewString(), pull, seed.OwnerID, base, head, nowTimestamp())
				report(head, "success")
			case "expired":
				now = now.Add(mergeWaitDeadline)
			case "disabled":
				setPolicy(queueMergeSetting, "false")
			case "actor-cancelled":
				if err = orm.Transaction(func(tx *gorm.DB) error { return finishPrepublication(tx, j, "cancelled", "") }); err != nil {
					t.Fatal(err)
				}
				report(head, "success")
			}
			if err = s.advanceCheckWait(t.Context(), j, now); err != nil {
				t.Fatal(err)
			}
			var result mergejob.Job
			if err = orm.Where("pull_id=?", pull).Take(&result).Error; err != nil {
				t.Fatal(err)
			}
			if result.ID != j.ID || result.State != tc.state || result.Reason != tc.reason || result.Revision != "" {
				t.Fatalf("unexpected bounded transition %s/%s, expected %s/%s", result.State, result.Reason, tc.state, tc.reason)
			}
			if tc.state == mergeWaitingChecks && result.NextAt <= now.Unix() {
				t.Fatal("pending receipt was not backed off")
			}
			if tc.change == "success" {
				// A policy change after promotion must also stop its final admission.
				setPolicy(instanceconfig.RequiredWebMergeChecksKey, `[]`)
				result.State = "preparing"
				result.Lease = uuid.NewString()
				result.NextAt = now.Add(time.Minute).Unix()
				if err = orm.Save(&result).Error; err != nil {
					t.Fatal(err)
				}
				if err = s.admitQueuedPublish(t.Context(), result, strings.Repeat("e", 64)); !errors.Is(err, errMergeJobConflict) {
					t.Fatalf("removed checks changed exact publication eligibility: %v", err)
				}
			}
		})
	}
}
