package cijob

import "gorm.io/gorm"

const expiredAttempt = "finished = 0 AND state = 'running' AND lease_until <= ?"

const listedAttemptState = "CASE WHEN " + expiredAttempt + " THEN 'queued' ELSE state END AS state"

// RevisionCheckListing projects a revision check's current display state.
// Its runner is a persistent assignment, not the holder of a single lease.
func RevisionCheckListing(db *gorm.DB, nowUnix int64) *gorm.DB {
	return db.Model(&Job{}).Select("id, runner_id, created, "+listedAttemptState, nowUnix)
}

// RunnerJobListing keeps the pinned job and assignment count in the runner's
// history, even when an unfinished attempt's lease is no longer live. The
// private lease matches completed outputs, and is never returned as JSON.
func RunnerJobListing(db *gorm.DB, nowUnix int64) *gorm.DB {
	return db.Model(&Job{}).Select("id, runner_id, branch, pull_id, revision, pipeline_digest, attempts, created, finished, lease, "+listedAttemptState, nowUnix)
}

// PoolRunListing is the read-only projection for repository and instance
// pipeline lists. An unfinished attempt without a live lease is available
// to be claimed again. Project that state before downstream filters run,
// without exposing the lease or changing the stored attempt.
func PoolRunListing(db *gorm.DB, nowUnix int64) *gorm.DB {
	// Named child attempts use the same lease storage as ordinary jobs but
	// are not independent pipeline runs. A DAG root has no single lease.
	const expiredPoolAttempt = "dag_role='' AND " + expiredAttempt
	return db.Model(&PoolRun{}).Where("dag_role NOT IN ?", []string{PoolDAGAttemptRole, PoolCacheDAGAttemptRole}).Select(
		"id, repository_id, branch, revision, attempts, created, finished, executor, os, arch, retry_of, dag_role, actor_id, lease_until, serial_approval_policy, "+
			"CASE WHEN "+expiredPoolAttempt+" THEN 'queued' ELSE state END AS state, "+
			"CASE WHEN "+expiredPoolAttempt+" THEN '' ELSE runner_id END AS runner_id",
		nowUnix, nowUnix)
}
