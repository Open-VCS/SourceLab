package cijob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MaxDeploymentTargets = 32

var (
	ErrDeploymentTargetFrozen = errors.New("deployment target is frozen")
	ErrDeploymentTargetBusy   = errors.New("deployment target changed or is temporarily busy")
)

// DeploymentTarget binds one repository, native branch and existing gated job.
// The job-name digest deliberately preserves exact case across SQL collations.
// Configuration and a freeze survive restart. Changing the freeze state always
// changes the generation, so an unfrozen target cannot revive an old approval.
type DeploymentTarget struct {
	ID           string `gorm:"type:varchar(36);primaryKey" json:"id"`
	RepositoryID string `gorm:"type:varchar(36);not null;uniqueIndex:idx_ci_deployment_target,priority:1" json:"-"`
	NativeID     string `gorm:"type:varchar(32);not null;uniqueIndex:idx_ci_deployment_target,priority:2" json:"-"`
	Branch       string `gorm:"type:varchar(32);not null;uniqueIndex:idx_ci_deployment_target,priority:3" json:"branch_id"`
	JobDigest    string `gorm:"type:varchar(64);not null;uniqueIndex:idx_ci_deployment_target,priority:4" json:"-"`
	Job          string `gorm:"type:varchar(32);not null" json:"job_name"`
	Name         string `gorm:"type:varchar(48);not null" json:"name"`
	Frozen       bool   `gorm:"not null" json:"frozen"`
	Generation   int64  `gorm:"not null" json:"generation"`
}

func (DeploymentTarget) TableName() string { return "ci_deployment_targets" }

func DeploymentJobDigest(job string) string {
	digest := sha256.Sum256([]byte(job))
	return hex.EncodeToString(digest[:])
}

func ValidDeploymentTargetJob(job string) bool { return dagJobName.MatchString(job) }

// DeploymentTargetStamp is evidence that an independent approval covered the
// exact target generation. It is not a lease credential or worker wire field.
type DeploymentTargetStamp struct {
	ID         string `json:"id"`
	Generation int64  `json:"generation"`
}

func (stamp *DeploymentTargetStamp) valid() bool {
	return stamp == nil || (approvalUUID(stamp.ID) && stamp.Generation > 0)
}

func (target *DeploymentTarget) approvalStamp() *DeploymentTargetStamp {
	if target == nil {
		return nil
	}
	return &DeploymentTargetStamp{ID: target.ID, Generation: target.Generation}
}

// PermitsApproval is shared by claim, worker/native checkout, and the job
// status display. A nil target permits only a legacy unbound approval.
func (target *DeploymentTarget) PermitsApproval(stamp *DeploymentTargetStamp) bool {
	if target == nil {
		return stamp == nil
	}
	return !target.Frozen && stamp != nil && stamp.ID == target.ID && stamp.Generation == target.Generation
}

// LockDeploymentPolicyRepository protects the exact repository's entire
// target key space, including not-yet-created rows. On server databases all
// authority transactions take this before worker/parent locks, in the same
// order as repository administration and runner revocation. On SQLite the
// guarded lookup below acquires a writer only for an approval-required job
// that may be admitted (or continues to have legacy unbound authority).
func LockDeploymentPolicyRepository(ctx context.Context, tx *gorm.DB, repository, native string) error {
	if tx.Dialector.Name() == "sqlite" {
		return nil
	}
	var row struct{ ID string }
	err := deploymentPolicyRepository(ctx, tx, repository, native).Select("id").
		Where("archived=FALSE AND provisioning_state='active'").
		Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error
	return deploymentTargetDatabaseError(tx.Dialector.Name(), err)
}

func deploymentPolicyRepository(ctx context.Context, tx *gorm.DB, repository, native string) *gorm.DB {
	return tx.WithContext(ctx).Table("repositories").Where("id=? AND lore_repository_id=?", repository, native)
}

// FenceDeploymentTargetRegistration versions the already-locked repository
// row without changing its values. This is the SQLite write fence and also
// prevents a PostgreSQL REPEATABLE READ snapshot established before target
// registration from locking an unchanged anchor and observing stale absence.
// MySQL locking reads observe current data; with snapshot isolation MariaDB
// may instead fail closed with ER_CHECKREAD for an old view.
func FenceDeploymentTargetRegistration(ctx context.Context, tx *gorm.DB, repository, native string) error {
	switch tx.Dialector.Name() {
	case "sqlite", "postgres":
		return touchDeploymentPolicyRepository(ctx, tx, repository, native)
	}
	return nil
}

func touchDeploymentPolicyRepository(ctx context.Context, tx *gorm.DB, repository, native string) error {
	res := deploymentPolicyRepository(ctx, tx, repository, native).UpdateColumn("id", gorm.Expr("id"))
	if res.Error != nil {
		return deploymentTargetDatabaseError(tx.Dialector.Name(), res.Error)
	}
	if res.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// A conflict must abort the current authorization transaction rather than
// permitting a legacy approval or retrying within the same stale snapshot.
func deploymentTargetDatabaseError(dialect string, err error) error {
	var stale bool
	switch dialect {
	case "sqlite":
		// SQLite's BUSY or LOCKED primary cause is in the low byte,
		// including extended SQLITE_BUSY_SNAPSHOT.
		var cause interface{ Code() int }
		if errors.As(err, &cause) {
			code := cause.Code() & 0xff
			stale = code == 5 || code == 6
		}
	case "postgres":
		var cause interface{ SQLState() string }
		stale = errors.As(err, &cause) && cause.SQLState() == "40001"
	case "mysql":
		// The MariaDB driver reports ER_CHECKREAD as MySQLError. Do not
		// lump unrelated HY000 errors in with snapshot conflicts.
		var cause *mysql.MySQLError
		stale = errors.As(err, &cause) && cause.Number == 1020
	}
	if stale {
		return errors.Join(ErrDeploymentTargetBusy, err)
	}
	return err
}

// FindDeploymentTarget resolves current DB policy. An authority lookup (lock
// true) must run inside the caller's transaction, after the stable repository
// lock on a server database. SQLite must attempt a writer after reading both
// a usable target and an absent target; a stale snapshot never grants either.
// Frozen targets already deny authority and do not need a writer.
func FindDeploymentTarget(ctx context.Context, db *gorm.DB, repository string, pin DAGApprovalPin, job string, lock bool) (*DeploymentTarget, error) {
	var row DeploymentTarget
	q := db.WithContext(ctx).Where("repository_id=? AND native_id=? AND branch=? AND job_digest=?",
		repository, pin.NativeID, pin.Branch, DeploymentJobDigest(job))
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := q.Take(&row).Error
	missing := errors.Is(err, gorm.ErrRecordNotFound)
	if err != nil && !missing {
		if lock {
			err = deploymentTargetDatabaseError(db.Dialector.Name(), err)
		}
		return nil, err
	}
	if !missing && (row.Job != job || row.Generation < 1 || !approvalUUID(row.ID)) {
		return nil, errors.New("invalid persisted deployment target")
	}
	if lock && db.Dialector.Name() == "sqlite" && (missing || !row.Frozen) {
		if err := touchDeploymentPolicyRepository(ctx, db, repository, pin.NativeID); err != nil {
			return nil, err
		}
	}
	if missing {
		return nil, nil
	}
	return &row, nil
}
