package cijob

import (
	"database/sql"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MaxRepositoryCILimit = 64
const (
	PoolDAGRootRole         = "root"
	PoolCacheDAGRootRole    = "root-v3"
	PoolDAGAttemptRole      = "job"
	PoolCacheDAGAttemptRole = "job-v3"
	PoolDAGApprovalRootRole = "root-v2"
)

func IsPoolDAGRoot(role string) bool {
	return role == PoolDAGRootRole || role == PoolDAGApprovalRootRole || role == PoolCacheDAGRootRole
}

// RepositoryConcurrency is both the policy and the admission fence. Do not
// delete this row when clearing a limit: claims keep the same lock identity.
type RepositoryConcurrency struct {
	RepositoryID string `gorm:"type:varchar(36);primaryKey" json:"-"`
	MaxActive    int    `gorm:"not null;default:0" json:"max_active"`
}

func (RepositoryConcurrency) TableName() string { return "ci_repository_concurrency" }

// RepositoryAdmissionOptions gives only CI lease admissions and repository
// cap changes a fresh statement snapshot on MySQL-family engines. InnoDB
// REPEATABLE READ can reject an upsert after waiting on a fence that was
// created by a later commit (MariaDB ER_CHECKREAD). READ COMMITTED preserves
// the explicit row lock and atomicity; it is not a connection-wide override.
func RepositoryAdmissionOptions(db *gorm.DB, admission bool) []*sql.TxOptions {
	if admission && db.Dialector.Name() == "mysql" {
		return []*sql.TxOptions{{Isolation: sql.LevelReadCommitted}}
	}
	return nil
}

// Materialize the same fence on policy changes AND new admissions, including
// when it did not exist. A first-time limit can never race an unfenced claim.
// The insert is also the SQLite write fence; row locking handles other engines.
func LockRepositoryConcurrency(tx *gorm.DB, repo string) (RepositoryConcurrency, error) {
	key := RepositoryConcurrency{RepositoryID: repo}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "repository_id"}}, DoNothing: true}).Create(&key).Error; err != nil {
		return key, err
	}
	var row RepositoryConcurrency
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("repository_id=?", repo).Take(&row).Error
	return row, err
}

// Admission-only control. Existing jobs, including those above a lowered
// limit, may finish or renew; queued, terminal and expired rows do not count.
// Locking reads avoid stale REPEATABLE READ snapshots on MySQL/MariaDB.
func RepositoryHasCapacity(tx *gorm.DB, repo string, now int64) (bool, error) {
	policy, err := LockRepositoryConcurrency(tx, repo)
	if err != nil {
		return false, err
	}
	if policy.MaxActive == 0 {
		return true, nil
	}

	type leaseID struct{ ID string }
	var active []leaseID
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&PoolRun{}).Select("id").
		Where("repository_id=? AND state=? AND finished=0 AND lease_until>? AND dag_role NOT IN ?", repo, "running", now, []string{PoolDAGRootRole, PoolDAGApprovalRootRole, PoolCacheDAGRootRole}).
		Order("id").Limit(policy.MaxActive).Find(&active).Error; err != nil {
		return false, err
	}
	remaining := policy.MaxActive - len(active)
	if remaining <= 0 {
		return false, nil
	}

	// Do not hide the runner lookup inside a locking subquery: MySQL
	// does not apply the outer FOR UPDATE to its nested consistent read.
	var runners []string
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&Runner{}).
		Where("repository_id=? AND revoked_at=0 AND expires_at>?", repo, now).Order("id").Pluck("id", &runners).Error; err != nil {
		return false, err
	}
	if len(runners) == 0 {
		return true, nil
	}
	var old []leaseID
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Model(&Job{}).Select("id").
		Where("runner_id IN ? AND state=? AND finished=0 AND lease_until>?", runners, "running", now).
		Order("id").Limit(remaining).Find(&old).Error; err != nil {
		return false, err
	}
	return len(old) < remaining, nil
}
