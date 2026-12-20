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

func TestQueuedMergeDeleteRequiresRepositoryAdministration(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "delete-queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	head, base, source, target := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 32), strings.Repeat("d", 32)
	id := seedChecklistPull(t, db, seed.OwnerID, repo, base, head, source, target)
	var resolved string
	if err = db.QueryRow("SELECT lore_repository_id FROM repositories WHERE id=?", repo).Scan(&resolved); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,'write',?)`,
		uuid.NewString(), repo, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOURCELAB_REQUIRED_WEB_MERGE_CHECKS", "")
	t.Setenv("SOURCELAB_REQUIRE_REFRESHED_SOURCE_APPROVAL", "")
	config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{orm: orm, configuration: config}
	job := mergejob.Job{PullID: id, ID: uuid.NewString(), RepositoryID: repo, NativeID: resolved, ActorID: seed.OwnerID,
		Head: head, Base: base, SourceID: source, TargetID: target, State: "queued", DeleteSourceBranch: true}
	if !s.checkQueuedPolicies(t.Context(), job) {
		t.Fatal("repository administrator could not queue source branch deletion")
	}
	job.ActorID = seed.OutsiderID
	if s.checkQueuedPolicies(t.Context(), job) {
		t.Fatal("write collaborator could queue source branch deletion")
	}
	if _, err = db.Exec("UPDATE repository_collaborators SET role='admin' WHERE repository_id=? AND user_id=?", repo, seed.OutsiderID); err != nil {
		t.Fatal(err)
	}
	if !s.checkQueuedPolicies(t.Context(), job) {
		t.Fatal("repository administrator collaborator could not queue source branch deletion")
	}
}

func TestQueuedMergeFencesCancellationAndLatePolicyChanges(t *testing.T) {
	for _, tc := range []struct {
		name    string
		change  string
		allowed bool
	}{
		{"unchanged", "", true},
		{"late Team source branch retention", "UPDATE teams SET retain_merge_source_branch=TRUE WHERE id=?", false},
		{"late repository source branch retention", "UPDATE repositories SET retain_merge_source_branch=TRUE WHERE id=?", false},
		{"late instance source branch retention", "", false},
		{"ordinary merge with late source branch retention", "UPDATE repositories SET retain_merge_source_branch=TRUE WHERE id=?", true},
		{"late teamNamespace approval floor", "UPDATE teams SET minimum_web_merge_approvals=1 WHERE id=?", false},
		{"late Team required CI", "INSERT INTO team_required_revision_checks (team_id,status_context) VALUES (?,'ci/exact')", false},
		{"late instance required CI", "", false},
		{"late Team fresh approval rule", "UPDATE teams SET require_refreshed_source_approval=TRUE WHERE id=?", false},
		{"late instance fresh approval rule", "", false},
		{"late unresolved discussion", "", false},
		{"late Code Owner policy without evidence", "UPDATE repositories SET require_code_owner_approval=TRUE WHERE id=?", false},
		{"late Team Code Owner policy without evidence", "UPDATE teams SET require_code_owner_approval=TRUE WHERE id=?", false},
		{"late instance Code Owner policy without evidence", "", false},
		{"late required CI", "INSERT INTO required_revision_checks (repository_id,status_context) VALUES (?,'ci/exact')", false},
		{"actor suspended", "UPDATE users SET suspended=TRUE WHERE id=?", false},
		{"draft", "UPDATE pull_requests SET draft=TRUE WHERE id=?", false},
		{"source changed", "UPDATE pull_requests SET head_revision='changed' WHERE id=?", false},
		{"native identity rebound", "UPDATE repositories SET lore_repository_id='changed' WHERE id=?", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "fence.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := store.Migrate(t.Context(), db); err != nil {
				t.Fatal(err)
			}
			seed := seedBase(t, db)
			repo, _ := insertActiveRepository(t, db, seed, "private")
			head, base, source, target := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 32), strings.Repeat("d", 32)
			id := seedChecklistPull(t, db, seed.OwnerID, repo, base, head, source, target)
			var resolved string
			if err = db.QueryRow("SELECT lore_repository_id FROM repositories WHERE id=?", repo).Scan(&resolved); err != nil {
				t.Fatal(err)
			}
			orm, err := store.OpenGORMFromDB(db)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("SOURCELAB_REQUIRED_WEB_MERGE_CHECKS", "")
			t.Setenv("SOURCELAB_REQUIRE_REFRESHED_SOURCE_APPROVAL", "")
			config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
			if err != nil {
				t.Fatal(err)
			}
			s := &Server{orm: orm, configuration: config}
			job := mergejob.Job{PullID: id, ID: uuid.NewString(), RepositoryID: repo, NativeID: resolved, ActorID: seed.OwnerID, Head: head, Base: base, SourceID: source, TargetID: target,
				DeleteSourceBranch: strings.HasPrefix(tc.name, "late ") && strings.HasSuffix(tc.name, "source branch retention"),
				State:              "preparing", Lease: uuid.NewString(), NextAt: time.Now().Add(time.Minute).Unix()}
			if err = orm.Create(&job).Error; err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(tc.name, "fresh approval rule") {
				setup := []struct {
					query string
					args  []any
				}{
					{"UPDATE repositories SET minimum_pull_approvals=1, invalidate_approvals_on_source_refresh=FALSE WHERE id=?", []any{repo}},
					{"UPDATE pull_requests SET source_refreshed=TRUE WHERE id=?", []any{id}},
					{"INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,'read',?)", []any{uuid.NewString(), repo, seed.OutsiderID, nowTimestamp()}},
					{"INSERT INTO pull_request_discussion (id,pull_request_id,author_id,body,kind,verdict,occurred_at,head_revision) VALUES (?,?,?,'Previous source','review','approve',?,?)", []any{uuid.NewString(), id, seed.OutsiderID, nowTimestamp(), strings.Repeat("f", 64)}},
				}
				for _, stmt := range setup {
					if _, err := db.Exec(stmt.query, stmt.args...); err != nil {
						t.Fatal(err)
					}
				}
			}
			if !s.checkQueuedPolicies(t.Context(), job) {
				t.Fatal("positive initial policy failed")
			}
			if tc.name == "late instance source branch retention" {
				if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RetainMergeSourceBranchKey: json.RawMessage("true")}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "late instance fresh approval rule" {
				if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequireRefreshedSourceApprovalKey: json.RawMessage("true")}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "late instance required CI" {
				if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequiredWebMergeChecksKey: json.RawMessage(`["ci/exact"]`)}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "late unresolved discussion" {
				if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequireResolvedMergeThreadsKey: json.RawMessage("true")}); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`INSERT INTO pull_review_threads (id,pull_id,author_id,body,base,head,file_path,side,start_line,end_line,occurred_at)
VALUES (?,?,?,'Unresolved discussion',?,?,'README.md','head',1,1,?)`, uuid.NewString(), id, seed.OwnerID, base, head, nowTimestamp()); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "late instance Code Owner policy without evidence" {
				if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequireCodeOwnerApprovalKey: json.RawMessage("true")}); err != nil {
					t.Fatal(err)
				}
			}
			if tc.change != "" {
				key := repo
				if tc.name == "late teamNamespace approval floor" || tc.name == "late Team required CI" || tc.name == "late Team Code Owner policy without evidence" || tc.name == "late Team fresh approval rule" || tc.name == "late Team source branch retention" {
					key = seed.TeamNamespaceID
				}
				if tc.name == "actor suspended" {
					key = seed.OwnerID
				}
				if tc.name == "draft" || tc.name == "source changed" {
					key = id
				}
				if _, err = db.Exec(tc.change, key); err != nil {
					t.Fatal(err)
				}
			}
			candidate := strings.Repeat("e", 64)
			err = s.admitQueuedPublish(t.Context(), job, candidate)
			pull, found, readErr := s.readMergePull(t.Context(), repo, id)
			if readErr != nil || !found {
				t.Fatalf("read: %v", readErr)
			}
			var persisted mergejob.Job
			if e := orm.Where("pull_id=?", id).Take(&persisted).Error; e != nil {
				t.Fatal(e)
			}
			if !tc.allowed {
				if !errors.Is(err, errMergeJobConflict) || pull.MergeRevision != "" || persisted.State != "preparing" || persisted.Revision != "" {
					t.Fatalf("late policy changed durable publication: %v %s %+v", err, pull.MergeRevision, persisted)
				}
				if e := orm.Transaction(func(tx *gorm.DB) error { return finishPrepublication(tx, persisted, "cancelled", "") }); e != nil {
					t.Fatal(e)
				}
				if e := s.admitQueuedPublish(t.Context(), job, candidate); !errors.Is(e, errMergeJobConflict) {
					t.Fatalf("cancelled job regained admission: %v", e)
				}
				return
			}
			if err != nil || pull.MergeRevision != candidate || persisted.Revision != candidate || persisted.State != "publishing" {
				t.Fatalf("receipt not saved atomically: %v %s %+v", err, pull.MergeRevision, persisted)
			}
			if e := orm.Transaction(func(tx *gorm.DB) error { return finishPrepublication(tx, persisted, "cancelled", "") }); !errors.Is(e, errMergeJobConflict) {
				t.Fatalf("publication was cancelled: %v", e)
			}
			if e := s.admitQueuedPublish(t.Context(), job, candidate); !errors.Is(e, errMergeJobConflict) {
				t.Fatalf("duplicate publish was admitted: %v", e)
			}
		})
	}
}
