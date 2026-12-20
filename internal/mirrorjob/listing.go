package mirrorjob

import "gorm.io/gorm"

// BackgroundJobListing is a read-only queue projection. A scoped pause does
// not replace the stored outcome or an active lease, and the saved due time
// remains the sort key even when a new run cannot start.
func BackgroundJobListing(db *gorm.DB, nowUnix int64) *gorm.DB {
	return withMirrorTeam(db.Table((Job{}).TableName()+" AS mirror_jobs").
		Joins("LEFT JOIN repositories r ON r.id = mirror_jobs.repository_id")).
		Select(`mirror_jobs.id, mirror_jobs.repository_id, '' AS runner_id,
			CASE WHEN mirror_jobs.enabled = ? THEN 'disabled' WHEN mirror_jobs.lease_until > ? THEN 'running' ELSE mirror_jobs.status END AS state,
			mirror_jobs.next_due AS observed_unix,
			CASE WHEN mirror_jobs.enabled = ? THEN '' WHEN t.pause_managed_mirrors = ? THEN 'team'
				WHEN r.pause_managed_mirrors = ? THEN 'repository' ELSE '' END AS mirror_pause_scope`, false, nowUnix, false, true, true)
}
