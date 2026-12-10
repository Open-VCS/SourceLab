package store

import (
	"context"
	"database/sql"
	"time"
)

// RepositoryUsageFreshness limits how old a recorded tree may be to appear in
// the usage ranking. A recent row is still a snapshot, not a live branch read.
const RepositoryUsageFreshness = 24 * time.Hour

type RankedRepositoryUsage struct {
	ID           string `json:"id"`
	Slug         string `json:"slug"`
	Namespace    string `json:"namespace,omitempty"`
	LogicalBytes int64  `json:"logical_bytes"`
	MeasuredAt   string `json:"measured_at"`
	Archived     bool   `json:"archived"`
}

type RepositoryUsageRanking struct {
	EligibleCount   int64                   `json:"eligible_count"`
	MeasuredCount   int64                   `json:"measured_count"`
	StaleCount      int64                   `json:"stale_count"`
	TopRepositories []RankedRepositoryUsage `json:"top_repositories"`
}

// ReadRepositoryUsageRanking reads one database snapshot. Only the caller's
// administrator boundary may expose these minimal private-repo identifiers.
func ReadRepositoryUsageRanking(ctx context.Context, db *sql.DB) (RepositoryUsageRanking, error) {
	return readRepositoryUsageRankingAt(ctx, db, time.Now())
}

func readRepositoryUsageRankingAt(ctx context.Context, db *sql.DB, now time.Time) (RepositoryUsageRanking, error) {
	cutoff := now.Add(-RepositoryUsageFreshness).UnixMilli()
	rows, err := db.QueryContext(ctx, `
		WITH coverage AS (
			SELECT COUNT(*) AS eligible_count,
			       COUNT(CASE WHEN usage_logical_bytes IS NOT NULL AND usage_observed_at >= ? THEN 1 END) AS measured_count,
			       COUNT(CASE WHEN usage_logical_bytes IS NOT NULL AND usage_observed_at < ? THEN 1 END) AS stale_count
			FROM repositories WHERE provisioning_state = 'active'
		), ranked AS (
			SELECT id, owner_id, slug, usage_logical_bytes, usage_observed_at, archived
			FROM repositories
			WHERE provisioning_state = 'active' AND usage_logical_bytes IS NOT NULL AND usage_observed_at >= ?
			ORDER BY usage_logical_bytes DESC, id ASC LIMIT 10
		)
		SELECT c.eligible_count, c.measured_count, c.stale_count,
		       r.id, r.slug, u.username, r.usage_logical_bytes, r.usage_observed_at, r.archived
		FROM coverage c LEFT JOIN ranked r ON 1 = 1 LEFT JOIN users u ON u.id = r.owner_id
		ORDER BY r.usage_logical_bytes DESC, r.id ASC`, cutoff, cutoff, cutoff)
	if err != nil {
		return RepositoryUsageRanking{}, err
	}
	defer rows.Close()
	ranking := RepositoryUsageRanking{TopRepositories: []RankedRepositoryUsage{}}
	for rows.Next() {
		var id, slug, namespace sql.NullString
		var bytes, observed sql.NullInt64
		var archived sql.NullBool
		if err := rows.Scan(
			&ranking.EligibleCount, &ranking.MeasuredCount, &ranking.StaleCount,
			&id, &slug, &namespace, &bytes, &observed, &archived,
		); err != nil {
			return RepositoryUsageRanking{}, err
		}
		if id.Valid {
			ranking.TopRepositories = append(ranking.TopRepositories, RankedRepositoryUsage{
				ID: id.String, Slug: slug.String, Namespace: namespace.String, LogicalBytes: bytes.Int64,
				MeasuredAt: time.UnixMilli(observed.Int64).UTC().Format(time.RFC3339Nano),
				Archived:   archived.Bool,
			})
		}
	}
	return ranking, rows.Err()
}
