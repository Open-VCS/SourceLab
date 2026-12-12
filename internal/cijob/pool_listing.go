package cijob

import "gorm.io/gorm"

// PoolRunListing is the read-only projection for repository and instance
// pipeline lists. An unfinished attempt without a live lease is available
// to be claimed again. Project that state before downstream filters run,
// without exposing the lease or changing the stored attempt.
func PoolRunListing(db *gorm.DB, nowUnix int64) *gorm.DB {
	const expired = "finished = 0 AND state = 'running' AND lease_until <= ?"
	return db.Model(&PoolRun{}).Select(
		"id, repository_id, branch, revision, attempts, created, finished, executor, os, arch, "+
			"CASE WHEN "+expired+" THEN 'queued' ELSE state END AS state, "+
			"CASE WHEN "+expired+" THEN '' ELSE runner_id END AS runner_id",
		nowUnix, nowUnix)
}
