package repoapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/listpage"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/Open-VCS/SourceLab/internal/teamprofile"
	"github.com/Open-VCS/SourceLab/internal/worksearch"
)

type workSearchItem struct {
	ID         string `json:"id"`
	Number     *int64 `json:"number,omitempty" gorm:"column:work_number"`
	Title      string `json:"title"`
	State      string `json:"state"`
	Draft      bool   `json:"draft,omitempty"`
	Repository string `json:"repository"`
	Href       string `json:"href"`
}

// These constant fragments are selected only by kind, never taken from the
// request. The field matches mirror the equivalent repository work lists.
type workSearchScope struct {
	table, fields, enabled, route string
	columns                       []string
	policy                        repositoryacl.Policy
}

var issueSearchScope = workSearchScope{
	table: "issues", fields: "FALSE AS draft, work.created_at AS sort_at", enabled: "r.issues_enabled = TRUE",
	columns: []string{"work.title", "work.body"},
	route:   "issues", policy: repositoryacl.IssueCompatibility,
}

var pullSearchScope = workSearchScope{
	table: "pull_requests", fields: "work.draft, work.updated_at AS sort_at", enabled: "r.pulls_enabled = TRUE AND work.state <> 'deleted'",
	columns: []string{"work.title", "work.description", "work.source_branch", "work.target_branch"},
	route:   "pulls", policy: repositoryacl.Canonical,
}

func (s *Server) searchWork(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	caller, ok := s.caller(w, r, false)
	if !ok {
		return
	}
	values := r.URL.Query()
	var scope workSearchScope
	switch values.Get("kind") {
	case "issue":
		scope = issueSearchScope
	case "pull":
		if caller == "" {
			fail(w, r, http.StatusUnauthorized, "sign in to search pull requests")
			return
		}
		scope = pullSearchScope
	default:
		fail(w, r, http.StatusBadRequest, "invalid work search kind")
		return
	}
	page, err := listpage.Parse(values, s.configuration.RepositoryWorkItemsPerPage())
	if err != nil {
		fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	term := strings.TrimSpace(values.Get("q"))
	if !utf8.ValidString(term) || utf8.RuneCountInString(term) > maxRepositorySearchQuery || strings.ContainsRune(term, 0) {
		fail(w, r, http.StatusBadRequest, "invalid work search term")
		return
	}
	result := listpage.NewResult[workSearchItem](nil, 0, page)
	if term != "" {
		result, err = s.searchWorkPage(r.Context(), caller, scope, worksearch.Pattern(term), page)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, "unable to search repository work")
			return
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) searchWorkPage(ctx context.Context, caller string, scope workSearchScope, pattern string, page listpage.Request) (listpage.Result[workSearchItem], error) {
	actorJoin := ""
	grants := "r.visibility = 'public'"
	args := make([]any, 0, 7)
	if caller != "" {
		actorJoin = " JOIN users actor ON actor.id = ? AND actor.suspended = FALSE"
		grants = "(" + grants + " OR " + scope.policy.SQL(repositoryacl.ViewRepository, "r", "actor.id") + ")"
		args = append(args, caller)
	}
	matches := make([]string, 0, len(scope.columns))
	for _, column := range scope.columns {
		matches = append(matches, "LOWER("+column+") LIKE ? ESCAPE '!'")
		args = append(args, pattern)
	}
	args = append(args, page.Size, page.Offset())

	// Apply the current repository grant before counting, sorting or paging.
	// A single statement keeps totals and results in the same database snapshot;
	// the LEFT JOIN retains the correct total for an empty/out-of-range page.
	var rows []struct {
		Item     workSearchItem `gorm:"embedded"`
		Owner    string
		Slug     string
		TeamSlug string
		Total    int
	}
	err := s.orm.WithContext(ctx).Raw(`
		WITH matches AS (
			SELECT work.id, work.work_number, work.title, work.state, `+scope.fields+`,
				owner.username AS owner, r.slug, COALESCE(team.slug, '') AS team_slug
			FROM `+scope.table+` work
			JOIN repositories r ON work.repository_id = r.id
			JOIN users owner ON owner.id = r.owner_id
			LEFT JOIN projects project ON project.id = r.project_id
			LEFT JOIN teams team ON team.id = project.team_id
			`+actorJoin+`
			WHERE r.provisioning_state = 'active' AND `+scope.enabled+` AND `+grants+` AND (`+strings.Join(matches, " OR ")+`)
		), totals AS (SELECT COUNT(*) AS total FROM matches),
		result_page AS (SELECT * FROM matches ORDER BY sort_at DESC, id ASC LIMIT ? OFFSET ?)
		SELECT result_page.*, totals.total
		FROM totals LEFT JOIN result_page ON TRUE
		ORDER BY result_page.sort_at DESC, result_page.id ASC`, args...).Scan(&rows).Error
	if err != nil {
		return listpage.Result[workSearchItem]{}, err
	}
	items := make([]workSearchItem, 0, len(rows))
	total := 0
	for _, row := range rows {
		total = row.Total
		if row.Item.ID == "" {
			continue
		}
		namespace := row.Owner
		if _, isTeamProfile := teamprofile.RequiredVisibility(row.Slug); isTeamProfile {
			namespace = row.TeamSlug
		}
		if namespace == "" {
			return listpage.Result[workSearchItem]{}, errors.New("missing search result repository namespace")
		}
		row.Item.Repository = namespace + "/" + row.Slug
		row.Item.Href = "/" + url.PathEscape(namespace) + "/" + url.PathEscape(row.Slug) + "/" + scope.route + "/" + url.PathEscape(row.Item.ID)
		items = append(items, row.Item)
	}
	return listpage.NewResult(items, total, page), nil
}
