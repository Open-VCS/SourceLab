package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Exercise first registration and freeze in the production schema using two
// independently opened pools. SQLite is in WAL mode; deliberately take a
// repeatable-read snapshot on the server databases to exercise locking reads.
func databaseMatrixDeploymentPolicy(t *testing.T, db *sql.DB, dbURL, engine string, dialect store.Dialect, repository string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	owner, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := store.OpenGORM(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	connections, err := reader.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer connections.Close()
	var previousRepositoryID sql.NullString
	if err := db.QueryRowContext(ctx, "SELECT lore_repository_id FROM repositories WHERE id=?", repository).Scan(&previousRepositoryID); err != nil {
		t.Fatal(err)
	}
	pin := cijob.DAGApprovalPin{NativeID: strings.Repeat("e", 32), Branch: strings.Repeat("b", 32)}
	if _, err := db.ExecContext(ctx, "UPDATE repositories SET lore_repository_id=? WHERE id=?", pin.NativeID, repository); err != nil {
		t.Fatal(err)
	}
	row := cijob.DeploymentTarget{ID: uuid.NewString(), RepositoryID: repository, NativeID: pin.NativeID,
		Branch: pin.Branch, Job: "deploy", JobDigest: cijob.DeploymentJobDigest("deploy"), Name: "Production", Generation: 1}
	defer func() {
		if err := owner.Delete(&cijob.DeploymentTarget{}, "id=?", row.ID).Error; err != nil {
			t.Error(err)
		}
		if _, err := db.Exec("UPDATE repositories SET lore_repository_id=? WHERE id=?", previousRepositoryID, repository); err != nil {
			t.Error(err)
		}
	}()
	check := func(tx *gorm.DB) (*cijob.DeploymentTarget, error) {
		if err := cijob.LockDeploymentPolicyRepository(ctx, tx, repository, pin.NativeID); err != nil {
			return nil, err
		}
		return cijob.FindDeploymentTarget(ctx, tx, repository, pin, row.Job, true)
	}
	if err := reader.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		found, err := check(tx)
		if err != nil || found != nil {
			return fmt.Errorf("genuine legacy absence was not found: %+v / %v", found, err)
		}
		return nil
	}, cijob.RepositoryAdmissionOptions(reader, true)...); err != nil {
		t.Fatal(err)
	}

	var old *gorm.DB
	if dialect == store.DialectSQLite {
		old = reader.WithContext(ctx).Begin()
	} else {
		old = reader.WithContext(ctx).Begin(&sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	}
	if old.Error != nil {
		t.Fatal(old.Error)
	}
	defer old.Rollback()
	seen, err := cijob.FindDeploymentTarget(ctx, old, repository, pin, row.Job, false)
	if err != nil || seen != nil {
		t.Fatalf("could not establish earlier snapshot: %+v / %v", seen, err)
	}
	write := func(change func(*gorm.DB) error) error {
		return owner.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := cijob.LockDeploymentPolicyRepository(ctx, tx, repository, pin.NativeID); err != nil {
				return err
			}
			return change(tx)
		}, cijob.RepositoryAdmissionOptions(owner, true)...)
	}
	if err := write(func(tx *gorm.DB) error {
		if err := cijob.FenceDeploymentTargetRegistration(ctx, tx, repository, pin.NativeID); err != nil {
			return err
		}
		return tx.Create(&row).Error
	}); err != nil {
		t.Fatal(err)
	}
	change := func(before int64, frozen bool) error {
		return write(func(tx *gorm.DB) error {
			result := tx.Model(&cijob.DeploymentTarget{}).Where("id=? AND generation=?", row.ID, before).
				Updates(map[string]any{"frozen": frozen, "generation": before + 1})
			if result.Error == nil && result.RowsAffected != 1 {
				return fmt.Errorf("changed %d deployment targets, want 1", result.RowsAffected)
			}
			return result.Error
		})
	}
	if err := change(1, true); err != nil {
		t.Fatal(err)
	}
	found, err := check(old)
	assertFrozen := func(found *cijob.DeploymentTarget, err error) error {
		if err != nil || found == nil || found.ID != row.ID || !found.Frozen || found.Generation != 2 || found.PermitsApproval(nil) {
			return fmt.Errorf("expected the current freeze and no legacy authority: %+v / %v", found, err)
		}
		return nil
	}
	switch engine {
	case "mysql":
		if err := assertFrozen(found, err); err != nil {
			t.Fatal(err)
		}
	case "mariadb":
		// The pinned MariaDB 11.8 default enables snapshot isolation.
		// A conflicting locking read must deny authority and preserve the
		// exact server error as the cause of a retryable domain conflict.
		var cause *mysql.MySQLError
		if found != nil || !errors.Is(err, cijob.ErrDeploymentTargetBusy) ||
			!errors.As(err, &cause) || cause.Number != 1020 || string(cause.SQLState[:]) != "HY000" {
			t.Fatalf("expected fail-closed MariaDB ER_CHECKREAD in the stale transaction: %+v / %v", found, err)
		}
	default:
		if !errors.Is(err, cijob.ErrDeploymentTargetBusy) || found != nil {
			t.Fatalf("stale snapshot should fail closed on %s: %+v / %v", dialect, found, err)
		}
	}
	if err := old.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	// Both the default isolation used by native authorization and the
	// production admission isolation must deny the conflicting old grant
	// from a fresh independent transaction before we test unfreeze.
	for _, options := range [][]*sql.TxOptions{nil, cijob.RepositoryAdmissionOptions(reader, true)} {
		if err := reader.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return assertFrozen(check(tx))
		}, options...); err != nil {
			t.Fatal(err)
		}
	}

	if err := change(2, false); err != nil {
		t.Fatal(err)
	}
	if err := reader.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		found, err := check(tx)
		if err != nil || found == nil || found.PermitsApproval(nil) ||
			found.PermitsApproval(&cijob.DeploymentTargetStamp{ID: row.ID, Generation: 1}) ||
			!found.PermitsApproval(&cijob.DeploymentTargetStamp{ID: row.ID, Generation: 3}) {
			return fmt.Errorf("unfreeze revived old authority or lost the fresh generation: %+v / %v", found, err)
		}
		return nil
	}, cijob.RepositoryAdmissionOptions(reader, true)...); err != nil {
		t.Fatal(err)
	}
}
