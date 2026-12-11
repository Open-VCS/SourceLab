package adminapi

import (
	"context"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/accountnamespace"
	"github.com/Open-VCS/SourceLab/internal/instanceusage"
	"github.com/Open-VCS/SourceLab/internal/store"
)

type databaseStats struct {
	Backend string `json:"backend"`
}

type statsResponse struct {
	RepositoryUsage       store.RepositoryUsageRanking `json:"repository_usage" gorm:"-"`
	ResourceUsage         *instanceusage.Snapshot      `json:"resource_usage" gorm:"-"`
	Version               string                       `json:"version"`
	SampledAt             time.Time                    `json:"sampled_at"`
	Users                 int64                        `json:"users"`
	Admins                int64                        `json:"admins"`
	ActiveAdmins          int64                        `json:"active_admins"`
	SuspendedUsers        int64                        `json:"suspended_users"`
	Teams                 int64                        `json:"teams"`
	AccessGroups          int64                        `json:"access_groups"`
	Repositories          int64                        `json:"repositories"`
	PublicRepositories    int64                        `json:"public_repositories"`
	PrivateRepositories   int64                        `json:"private_repositories"`
	ArchivedRepositories  int64                        `json:"archived_repositories"`
	Issues                int64                        `json:"issues"`
	OpenIssues            int64                        `json:"open_issues"`
	PullRequests          int64                        `json:"pull_requests"`
	OpenPullRequests      int64                        `json:"open_pull_requests"`
	ActivePackageVersions int64                        `json:"active_package_versions"`
	PackagePayloadBytes   int64                        `json:"package_payload_bytes"`
	Database              databaseStats                `json:"database" gorm:"-"`
	Lore                  LoreStatus                   `json:"lore" gorm:"-"`
}

func (s *server) resourceSnapshot() *instanceusage.Snapshot {
	if s.opts.ResourceUsage == nil {
		return nil
	}
	sample := s.opts.ResourceUsage()
	return &sample
}

// Resource polling deliberately does not query instance counts, repository
// rankings, or Lore health. The sampler updates independently of requests.
func (s *server) getResourceStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, struct {
		ResourceUsage *instanceusage.Snapshot `json:"resource_usage"`
	}{s.resourceSnapshot()})
}

func (s *server) getStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}

	// Fixed aggregate queries read metadata without loading rows into memory or
	// traversing any Lore repository. One query gives internally consistent
	// counters within each table. Bound the total database work per request.
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var stats statsResponse
	queries := []struct {
		table, fields string
		args, dest    []any
	}{
		{"users", `COUNT(*) AS users, COUNT(CASE WHEN is_admin = ? THEN 1 END) AS admins,
			COUNT(CASE WHEN is_admin = ? AND suspended = ? THEN 1 END) AS active_admins,
			COUNT(CASE WHEN suspended = ? THEN 1 END) AS suspended_users`, []any{true, true, false, true}, []any{&stats.Users, &stats.Admins, &stats.ActiveAdmins, &stats.SuspendedUsers}},
		{"teams", `COUNT(CASE WHEN NOT (
			SUBSTR(teams.slug, 1, ?) = ? AND EXISTS (
				SELECT 1 FROM memberships
				WHERE memberships.team_id = teams.id
				AND SUBSTR(teams.slug, ?) = REPLACE(memberships.user_id, '-', '')
			)) THEN 1 END)`, []any{len(accountnamespace.DefaultNamespaceSlugPrefix), accountnamespace.DefaultNamespaceSlugPrefix,
			len(accountnamespace.DefaultNamespaceSlugPrefix) + 1}, []any{&stats.Teams}},
		{"access_groups", "COUNT(*)", nil, []any{&stats.AccessGroups}},
		{"repositories", `COUNT(*) AS repositories, COUNT(CASE WHEN visibility = ? THEN 1 END) AS public_repositories,
			COUNT(CASE WHEN visibility = ? THEN 1 END) AS private_repositories,
			COUNT(CASE WHEN archived = ? THEN 1 END) AS archived_repositories`, []any{"public", "private", true}, []any{&stats.Repositories, &stats.PublicRepositories, &stats.PrivateRepositories, &stats.ArchivedRepositories}},
		{"issues", "COUNT(*) AS issues, COUNT(CASE WHEN state = ? THEN 1 END) AS open_issues", []any{"open"}, []any{&stats.Issues, &stats.OpenIssues}},
		{"pull_requests", "COUNT(*) AS pull_requests, COUNT(CASE WHEN state = ? THEN 1 END) AS open_pull_requests", []any{"open"}, []any{&stats.PullRequests, &stats.OpenPullRequests}},
		{"repository_packages", "COUNT(*) AS active_package_versions, COALESCE(SUM(size_bytes), 0) AS package_payload_bytes", nil, []any{&stats.ActivePackageVersions, &stats.PackagePayloadBytes}},
	}
	for _, q := range queries {
		fields := s.orm.WithContext(ctx).Table(q.table).Select(q.fields, q.args...)
		if q.table == "repository_packages" {
			fields = fields.Where("removed_at IS NULL")
		}
		if err := fields.Row().Scan(q.dest...); err != nil {
			writeInternal(w, err)
			return
		}
	}
	db, err := s.orm.DB()
	if err != nil {
		writeInternal(w, err)
		return
	}
	stats.RepositoryUsage, err = store.ReadRepositoryUsageRanking(ctx, db)
	if err != nil {
		writeInternal(w, err)
		return
	}
	stats.SampledAt = s.now().UTC()
	stats.Version = s.opts.Version
	stats.Database.Backend = "unknown"
	if s.dialect != "" {
		stats.Database.Backend = s.dialect.String()
	}
	stats.Lore = LoreStatus{Status: "not_configured", Message: "Lore integration is not configured"}
	if s.opts.LoreStatus != nil {
		loreCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		stats.Lore = s.opts.LoreStatus(loreCtx)
	}
	stats.ResourceUsage = s.resourceSnapshot()
	writeJSON(w, http.StatusOK, stats)
}
