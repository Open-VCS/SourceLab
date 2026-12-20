// Package workdirectory provides paginated directories for the signed-in
// workspace. The SQL queries check membership/visibility before pagination.
package workdirectory

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/paginate"
	"github.com/Open-VCS/SourceLab/internal/teamprofile"
	"gorm.io/gorm"
)

const (
	pageSize  = 25
	maxOffset = 10000
)

// entry is the API shape written to the wire. It must never double as a SQL
// scan target, so persistence projections below stay free of wire tags.
type entry struct {
	ID           string  `json:"id"`
	Title        string  `json:"title"`
	Description  string  `json:"description"`
	Context      string  `json:"context"`
	State        string  `json:"state"`
	Href         string  `json:"href"`
	RepositoryID string  `json:"repository_id,omitempty"`
	DueDate      *string `json:"due_date,omitempty"`
	IssuesTotal  *int    `json:"issues_total,omitempty"`
	IssuesClosed *int    `json:"issues_closed,omitempty"`
	CanManage    *bool   `json:"can_manage,omitempty"`
	Archived     *bool   `json:"archived,omitempty"`
}

type milestoneCounts struct {
	Open   int `json:"open"`
	Closed int `json:"closed"`
	All    int `json:"all"`
}

// directoryRow is the shared persistence projection for list queries. Column
// names map case-insensitively onto these fields; Href is derived after scan.
type directoryRow struct {
	ID           string
	Title        string
	Description  string
	Context      string
	State        string
	RepositoryID string
	DueDate      *string
	IssuesTotal  *int
	IssuesClosed *int
	CanManage    *bool
}

func (row directoryRow) entry() entry {
	return entry{
		ID:           row.ID,
		Title:        row.Title,
		Description:  row.Description,
		Context:      row.Context,
		State:        row.State,
		RepositoryID: row.RepositoryID,
		DueDate:      row.DueDate,
		IssuesTotal:  row.IssuesTotal,
		IssuesClosed: row.IssuesClosed,
		CanManage:    row.CanManage,
	}
}

// milestoneCountRow projects the aggregate columns of the milestone counts
// query; All is derived from the two scanned totals.
type milestoneCountRow struct {
	Open   int `gorm:"column:open_count"`
	Closed int `gorm:"column:closed_count"`
}

type result struct {
	Items         []entry          `json:"items"`
	NextOffset    *int             `json:"next_offset"`
	Counts        *milestoneCounts `json:"counts,omitempty"`
	ArchiveFilter string           `json:"archive_filter,omitempty"`
}

// Register serves distinct member-only teamNamespace and visible milestone
// listings. Repository paths are built from current owners and slugs.
func Register(mux *http.ServeMux, db *gorm.DB, userID func(*http.Request) (string, error)) {
	h := handler{db: db, userID: userID}
	mux.HandleFunc("GET /api/v1/user/work/directory", h.list)
}

type handler struct {
	db     *gorm.DB
	userID func(*http.Request) (string, error)
}

// viewError reports a request problem that should surface as a specific HTTP
// status instead of a generic internal error.
type viewError struct {
	status  int
	message string
}

func (e *viewError) Error() string { return e.message }

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := h.userID(r)
	if err != nil || id == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "Sign in to view your work.")
		return
	}
	offset, ok := offsetFrom(r)
	if !ok {
		httpjson.WriteError(w, http.StatusBadRequest, "Invalid offset.")
		return
	}
	page, err := h.listView(r.Context(), id, offset, r.URL.Query())
	if err != nil {
		var viewErr *viewError
		if errors.As(err, &viewErr) {
			httpjson.WriteError(w, viewErr.status, viewErr.message)
			return
		}
		httpjson.WriteError(w, http.StatusInternalServerError, "Unable to load the directory.")
		return
	}
	page.Items, page.NextOffset = paginate.Trim(page.Items, offset, pageSize, maxOffset)
	if page.Items == nil {
		page.Items = []entry{}
	}
	httpjson.WriteJSON(w, http.StatusOK, page)
}

func offsetFrom(r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("offset")
	if raw == "" {
		return 0, true
	}
	offset, err := strconv.Atoi(raw)
	if err != nil || offset < 0 || offset > maxOffset {
		return 0, false
	}
	return offset, true
}

func (h handler) listView(ctx context.Context, userID string, offset int, query url.Values) (result, error) {
	q := h.db.WithContext(ctx)
	switch query.Get("view") {
	case "teams":
		items, err := teamNamespaces(q, userID, offset)
		return result{Items: items}, err
	case "team":
		archive := query.Get("archive")
		if archive == "" {
			archive = "all"
		}
		if archive != "all" && archive != "active" && archive != "archived" {
			return result{}, &viewError{http.StatusBadRequest, "Invalid repository archive filter."}
		}
		items, err := teamNamespaceRepos(q, userID, query.Get("id"), archive, offset)
		return result{Items: items, ArchiveFilter: archive}, err
	case "milestones":
		state, search := query.Get("state"), strings.TrimSpace(query.Get("q"))
		if state == "" {
			state = "open"
		}
		if state != "open" && state != "closed" && state != "all" {
			return result{}, &viewError{http.StatusBadRequest, "Invalid milestone state."}
		}
		if len(search) > 1024 {
			return result{}, &viewError{http.StatusBadRequest, "Milestone search is too long."}
		}
		items, counts, err := milestones(q, userID, state, search, offset)
		return result{Items: items, Counts: &counts}, err
	case "milestone_repositories":
		items, err := milestoneRepositories(q, userID, offset)
		return result{Items: items}, err
	default:
		return result{}, &viewError{http.StatusUnprocessableEntity, "Unknown directory."}
	}
}

func teamNamespaces(db *gorm.DB, userID string, offset int) ([]entry, error) {
	var rows []directoryRow
	err := db.Table("teams AS o").
		Select("o.id, o.name AS title, o.slug AS context, m.role AS state").
		Joins("JOIN memberships AS m ON m.team_id = o.id").
		Where("m.user_id = ? AND m.role IN ?", userID, membershipRoles).
		Order("o.name ASC, o.id ASC").Limit(pageSize + 1).Offset(offset).Scan(&rows).Error
	items := make([]entry, 0, len(rows))
	for _, row := range rows {
		item := row.entry()
		item.Href = "/dashboard/directory?view=team&id=" + url.QueryEscape(item.ID)
		items = append(items, item)
	}
	return items, err
}

var membershipRoles = []string{"owner", "maintainer", "developer", "reporter", "guest"}

type repoEntry struct {
	Entry    directoryRow `gorm:"embedded"`
	Owner    string
	Slug     string
	Archived bool
}

func repoPath(owner, name string) string {
	return "/" + url.PathEscape(owner) + "/" + url.PathEscape(name)
}

func repoQuery(q *gorm.DB, userID string) *gorm.DB {
	return q.Table("repositories AS r").
		Joins("JOIN users AS u ON u.id = r.owner_id").
		Joins("JOIN projects AS p ON p.id = r.project_id").
		Where("r.provisioning_state = ?", "active").
		Where(`(r.visibility = 'public' OR r.owner_id = ?
			OR EXISTS (SELECT 1 FROM memberships m
				WHERE m.team_id = p.team_id AND m.user_id = ? AND m.role IN ?)
			OR EXISTS (SELECT 1 FROM repository_collaborators c
				WHERE c.repository_id = r.id AND c.user_id = ? AND c.role IN ?))`,
			userID, userID, membershipRoles, userID, []string{"read", "write", "admin"})
}

func teamNamespaceRepos(db *gorm.DB, userID, id, archive string, offset int) ([]entry, error) {
	query := repoQuery(db, userID).
		Joins("JOIN teams AS teamNamespace ON teamNamespace.id = p.team_id").
		Where(`p.team_id = ? AND EXISTS (SELECT 1 FROM memberships m
			WHERE m.team_id = p.team_id AND m.user_id = ? AND m.role IN ?)`, id, userID, membershipRoles)
	if archive != "all" {
		query = query.Where("r.archived = ?", archive == "archived")
	}
	var rows []repoEntry
	err := query.Select("r.id, r.slug AS title, r.description, p.name AS context, r.visibility AS state, r.archived, CASE WHEN r.slug IN ? THEN teamNamespace.slug ELSE u.username END AS owner, r.slug", []string{teamprofile.PublicRepository, teamprofile.PrivateRepository}).
		Order("p.name ASC, r.slug ASC, r.id ASC").Limit(pageSize + 1).Offset(offset).Scan(&rows).Error
	items := make([]entry, 0, len(rows))
	for _, row := range rows {
		item := row.Entry.entry()
		item.Archived = &row.Archived
		item.Href = repoPath(row.Owner, row.Slug)
		items = append(items, item)
	}
	return items, err
}

// Matches issueapi's permWriteRepository: repository owners and teamNamespace
// developers/maintainers/owners may create and edit milestones.
const milestoneWriteGrant = `(r.owner_id = ? OR EXISTS (SELECT 1 FROM memberships m
	WHERE m.team_id = p.team_id AND m.user_id = ?
		AND m.role IN ('developer','maintainer','owner')))`

func milestoneRepositories(db *gorm.DB, userID string, offset int) ([]entry, error) {
	var rows []repoEntry
	err := repoQuery(db, userID).
		Where("r.issues_enabled = ?", true).
		Where(milestoneWriteGrant, userID, userID).
		Select("r.id, r.id AS repository_id, r.slug AS title, r.description, r.visibility AS state, u.username AS owner, r.slug").
		Order("LOWER(u.username) ASC, LOWER(r.slug) ASC, r.id ASC").
		Limit(pageSize + 1).Offset(offset).Scan(&rows).Error
	items := make([]entry, 0, len(rows))
	for _, row := range rows {
		item := row.Entry.entry()
		item.Context = row.Owner + "/" + row.Slug
		item.Href = repoPath(row.Owner, row.Slug)
		items = append(items, item)
	}
	return items, err
}

var likeEscape = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func milestones(db *gorm.DB, userID, state, search string, offset int) ([]entry, milestoneCounts, error) {
	base := repoQuery(db, userID).
		Joins("JOIN milestones AS ml ON ml.repository_id = r.id").
		Where("r.issues_enabled = ? AND ml.state IN ?", true, []string{"open", "closed"})
	if search != "" {
		pattern := "%" + likeEscape.Replace(strings.ToLower(search)) + "%"
		base = base.Where(`(LOWER(ml.title) LIKE ? ESCAPE '!' OR LOWER(ml.description) LIKE ? ESCAPE '!')`, pattern, pattern)
	}
	var countRow milestoneCountRow
	if err := base.Session(&gorm.Session{}).Select(`
		COALESCE(SUM(CASE WHEN ml.state = 'open' THEN 1 ELSE 0 END), 0) AS open_count,
		COALESCE(SUM(CASE WHEN ml.state = 'closed' THEN 1 ELSE 0 END), 0) AS closed_count`).
		Scan(&countRow).Error; err != nil {
		return nil, milestoneCounts{}, err
	}
	counts := milestoneCounts{Open: countRow.Open, Closed: countRow.Closed, All: countRow.Open + countRow.Closed}

	list := base.Session(&gorm.Session{})
	if state != "all" {
		list = list.Where("ml.state = ?", state)
	}
	var rows []repoEntry
	err := list.Select(`ml.id, ml.repository_id, ml.title, ml.description, ml.state,
		COALESCE(ml.due_date, '') AS due_date, u.username AS owner, r.slug,
		CASE WHEN `+milestoneWriteGrant+` THEN TRUE ELSE FALSE END AS can_manage`, userID, userID).
		Order("CASE WHEN ml.state = 'open' THEN 0 ELSE 1 END").
		Order("CASE WHEN ml.due_date IS NULL THEN 1 ELSE 0 END").
		Order("ml.due_date ASC, ml.created_at DESC, ml.id ASC").
		Limit(pageSize + 1).Offset(offset).Scan(&rows).Error
	if err != nil {
		return nil, counts, err
	}
	items := make([]entry, 0, len(rows))
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		item := row.Entry.entry()
		item.Context = row.Owner + "/" + row.Slug
		item.Href = repoPath(row.Owner, row.Slug) + "/issues?milestone=" + url.QueryEscape(item.ID)
		items = append(items, item)
		ids = append(ids, item.ID)
	}
	if len(ids) == 0 {
		return items, counts, nil
	}

	// Limit issue aggregation to this page and only count issues belonging to
	// the same repository as their milestone (also protects against a stale
	// or malformed cross-repository assignment).
	type issueCounts struct {
		MilestoneID string
		Total       int
		Closed      int
	}
	var progress []issueCounts
	err = db.Table("issue_milestones im").
		Joins("JOIN milestones ml ON ml.id = im.milestone_id").
		Joins("JOIN issues i ON i.id = im.issue_id AND i.repository_id = ml.repository_id").
		Where("im.milestone_id IN ?", ids).
		Group("im.milestone_id").
		Select(`im.milestone_id, COUNT(*) AS total,
			COALESCE(SUM(CASE WHEN i.state = 'closed' THEN 1 ELSE 0 END), 0) AS closed`).
		Scan(&progress).Error
	if err != nil {
		return nil, counts, err
	}
	byMilestone := make(map[string]issueCounts, len(progress))
	for _, total := range progress {
		byMilestone[total.MilestoneID] = total
	}
	for i := range items {
		total := byMilestone[items[i].ID]
		items[i].IssuesTotal = &total.Total
		items[i].IssuesClosed = &total.Closed
	}
	return items, counts, nil
}
