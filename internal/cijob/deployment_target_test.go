package cijob

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func createDeploymentPolicyRepositoryFixture(t *testing.T, db *gorm.DB, repository, native string) {
	t.Helper()
	if err := db.Exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, lore_repository_id TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO repositories (id,lore_repository_id) VALUES (?,?)", repository, native).Error; err != nil {
		t.Fatal(err)
	}
}

func TestDeploymentTargetFreezeRequiresFreshApprovalAfterRestart(t *testing.T) {
	db, path, run, pin := approvalDAGFixture(t)
	ctx := t.Context()
	worker, approver, author := "worker", uuid.NewString(), uuid.NewString()
	claim := func(now int64, name string) DAGAssignment {
		t.Helper()
		row, err := ClaimApprovedDAGJob(ctx, db, run.RepositoryID, run.ID, worker, now, now+20)
		if err != nil || row.Job != name {
			t.Fatalf("claim %q at %d: %+v / %v", name, now, row, err)
		}
		return row
	}
	approve := func(now int64) (string, error) {
		return ApproveDAGJob(ctx, db, run.RepositoryID, run.ID, "deploy", approver, author, pin, now, now+200)
	}
	row := DeploymentTarget{ID: uuid.NewString(), RepositoryID: run.RepositoryID, NativeID: run.NativeID,
		Branch: run.Branch, Job: "deploy", JobDigest: DeploymentJobDigest("deploy"), Name: "Staging", Generation: 1}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	base, err := approve(1)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&row).Updates(map[string]any{"frozen": true, "generation": 2}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := approve(2); !errors.Is(err, ErrDeploymentTargetFrozen) {
		t.Fatalf("freeze did not block approval: %v", err)
	}
	// Claiming the ungated preparation must not acquire the deployment
	// authority's SQLite writer on the repository row.
	if err := db.Exec(`CREATE TRIGGER reject_prep_policy_write BEFORE UPDATE ON repositories
		BEGIN SELECT RAISE(ABORT, 'unexpected preparatory policy write'); END`).Error; err != nil {
		t.Fatal(err)
	}
	build := claim(3, "build")
	if build.ApprovalID != "" {
		t.Fatal("preparatory work received deployment authority")
	}
	if err := db.Exec("DROP TRIGGER reject_prep_policy_write").Error; err != nil {
		t.Fatal(err)
	}
	if err := FinishDAGJob(ctx, db, run.RepositoryID, run.ID, build.Job, worker, build.Lease, "passed", 4); err != nil {
		t.Fatal(err)
	}
	claim(4, "")

	conn, _ := db.DB()
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = gorm.Open(sqlite.Open(path), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, err := approve(5); !errors.Is(err, ErrDeploymentTargetFrozen) {
		t.Fatalf("restarted state lost its freeze: %v", err)
	}
	claim(5, "")
	if err := db.Model(&row).Updates(map[string]any{"frozen": false, "generation": 3}).Error; err != nil {
		t.Fatal(err)
	}
	claim(6, "")
	fresh, err := approve(7)
	if err != nil || fresh == base {
		t.Fatalf("fresh approval should replace the earlier policy decision without waiting for its original expiry: %v", err)
	}
	deploy := claim(8, "deploy")
	if deploy.ApprovalID != fresh {
		t.Fatal("deployment received a stale policy approval")
	}
	var current DAGRun
	if err := db.Take(&current, "id=?", run.ID).Error; err != nil {
		t.Fatal(err)
	}
	proof, ok := current.FindApprovedDAGAttempt(pin, deploy.Job, worker, deploy.Lease, deploy.ApprovalID, 9)
	if !ok || proof.Target == nil || proof.Target.ID != row.ID || proof.Target.Generation != 3 {
		t.Fatalf("exact target generation not bound to the lease: %+v", proof)
	}
	if err := db.Model(&row).Updates(map[string]any{"frozen": true, "generation": 4}).Error; err != nil {
		t.Fatal(err)
	}
	target, err := FindDeploymentTarget(ctx, db, run.RepositoryID, pin, "deploy", false)
	if err != nil || target == nil || target.PermitsApproval(proof.Target) {
		t.Fatalf("active approval could be exchanged after freeze: %v", err)
	}
	// A display-only lookup and an already-frozen target need no writer.
	if err := db.Exec(`CREATE TRIGGER detect_unexpected_target_write BEFORE UPDATE ON repositories
		BEGIN SELECT RAISE(ABORT, 'unexpected deployment policy write'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := FindDeploymentTarget(ctx, db, run.RepositoryID, pin, "deploy", true); err != nil {
		t.Fatalf("a frozen target attempted an unnecessary write: %v", err)
	}
	for _, wrong := range []struct{ repo, branch, name string }{
		{uuid.NewString(), pin.Branch, "deploy"}, {run.RepositoryID, strings.Repeat("f", 32), "deploy"},
		{run.RepositoryID, pin.Branch, "Deploy"},
	} {
		changed := pin
		changed.Branch = wrong.branch
		got, err := FindDeploymentTarget(ctx, db, wrong.repo, changed, wrong.name, false)
		if err != nil || got != nil || got.PermitsApproval(proof.Target) || !got.PermitsApproval(nil) {
			t.Fatalf("unrelated exact target matched: %+v / %v", wrong, err)
		}
	}
}

// A reader established before a policy change cannot use the older SQLite
// snapshot. Cover both changing a known row and registering the very first
// named target for a legacy approval, with genuinely separate connections.
func TestDeploymentTargetRejectsStaleSQLiteSnapshot(t *testing.T) {
	for _, initiallyPresent := range []bool{true, false} {
		t.Run(fmt.Sprintf("target_already_registered_%t", initiallyPresent), func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "deployment-wal.sqlite")
			open := func() *gorm.DB {
				t.Helper()
				db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
				if err != nil {
					t.Fatal(err)
				}
				conn, err := db.DB()
				if err != nil {
					t.Fatal(err)
				}
				conn.SetMaxOpenConns(1)
				t.Cleanup(func() { _ = conn.Close() })
				return db
			}
			owner := open()
			var journal string
			if err := owner.Raw("PRAGMA journal_mode=WAL").Scan(&journal).Error; err != nil || journal != "wal" {
				t.Fatalf("WAL not enabled: %s / %v", journal, err)
			}
			if err := owner.AutoMigrate(&DeploymentTarget{}); err != nil {
				t.Fatal(err)
			}
			pin := DAGApprovalPin{NativeID: strings.Repeat("a", 32), Branch: strings.Repeat("b", 32)}
			row := DeploymentTarget{ID: uuid.NewString(), RepositoryID: uuid.NewString(), NativeID: pin.NativeID,
				Branch: pin.Branch, Job: "Deploy", JobDigest: DeploymentJobDigest("Deploy"), Name: "Production", Generation: 1}
			createDeploymentPolicyRepositoryFixture(t, owner, row.RepositoryID, row.NativeID)
			register := func(tx *gorm.DB) error {
				if err := FenceDeploymentTargetRegistration(ctx, tx, row.RepositoryID, row.NativeID); err != nil {
					return err
				}
				return tx.Create(&row).Error
			}
			if initiallyPresent {
				if err := owner.Transaction(register); err != nil {
					t.Fatal(err)
				}
			} else if err := owner.Transaction(func(tx *gorm.DB) error {
				found, err := FindDeploymentTarget(ctx, tx, row.RepositoryID, pin, row.Job, true)
				if err != nil || !found.PermitsApproval(nil) {
					return fmt.Errorf("fresh legacy approval not permitted: %+v / %v", found, err)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			reader := open()
			old := reader.WithContext(ctx).Begin()
			if old.Error != nil {
				t.Fatal(old.Error)
			}
			defer old.Rollback()
			seen, err := FindDeploymentTarget(ctx, old, row.RepositoryID, pin, row.Job, false)
			if err != nil || (seen != nil) != initiallyPresent || seen != nil && seen.Frozen {
				t.Fatalf("could not establish pre-change snapshot: %+v / %v", seen, err)
			}
			if !initiallyPresent {
				if err := owner.Transaction(register); err != nil {
					t.Fatal(err)
				}
			}
			if err := owner.Model(&row).Updates(map[string]any{"frozen": true, "generation": 2}).Error; err != nil {
				t.Fatal(err)
			}
			// The normal authority read must not fall back to legacy
			// when its attempt to establish a writer hits BUSY_SNAPSHOT.
			current, err := FindDeploymentTarget(ctx, old, row.RepositoryID, pin, row.Job, true)
			if !errors.Is(err, ErrDeploymentTargetBusy) || current != nil {
				t.Fatalf("old snapshot did not require retry in a fresh transaction: %+v / %v", current, err)
			}
			if err := old.Rollback().Error; err != nil {
				t.Fatal(err)
			}
			if err := reader.Transaction(func(tx *gorm.DB) error {
				fresh, err := FindDeploymentTarget(ctx, tx, row.RepositoryID, pin, row.Job, true)
				if err != nil || fresh == nil || !fresh.Frozen || fresh.Generation != 2 || fresh.PermitsApproval(seen.approvalStamp()) {
					return fmt.Errorf("fresh snapshot did not deny stale approval: %+v / %v", fresh, err)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDeploymentTargetMariaDBReadConflictClassification(t *testing.T) {
	unrelated := &mysql.MySQLError{Number: 1030, SQLState: [5]byte{'H', 'Y', '0', '0', '0'}}
	if got := deploymentTargetDatabaseError("mysql", unrelated); got != unrelated {
		t.Fatalf("unrelated HY000 was changed: %v", got)
	}
	conflict := &mysql.MySQLError{Number: 1020, SQLState: unrelated.SQLState}
	wrapped := fmt.Errorf("check deployment target: %w", conflict)
	got := deploymentTargetDatabaseError("mysql", wrapped)
	var cause *mysql.MySQLError
	if !errors.Is(got, ErrDeploymentTargetBusy) || !errors.As(got, &cause) || cause != conflict {
		t.Fatalf("expected a retryable conflict preserving the cause: %v", got)
	}
	if got := deploymentTargetDatabaseError("postgres", wrapped); got != wrapped {
		t.Fatalf("classification unexpectedly changed another dialect: %v", got)
	}
}
