// Package workdirectory provides paginated directories for the signed-in
// workspace. The SQL queries check membership/visibility before pagination.
package workdirectory

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/organisationprofile"
	"gorm.io/gorm"
)

const pageSize = 25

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
}

type milestoneCounts struct {
	Open   int `json:"open" gorm:"column:open_count"`
	Closed int `json:"closed" gorm:"column:closed_count"`
	All    int `json:"all"`
}

type result struct {
	Items      []entry          `json:"items"`
	NextOffset *int             `json:"next_offset"`
	Counts     *milestoneCounts `json:"counts,omitempty"`
}

// Register serves distinct member-only organisation and visible milestone
// listings. Repository paths are built from current owners and slugs.
func Register(mux *http.ServeMux, db *gorm.DB, userID func(*http.Request) (string, error)) {
	mux.HandleFunc("GET /api/v1/user/work/directory", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Type", "application/json")
		fail := func(code int, message string) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
		}
		id, err := userID(r)
		if err != nil || id == "" {
			fail(http.StatusUnauthorized, "Sign in to view your work.")
			return
		}
		offset := 0
		if raw := r.URL.Query().Get("offset"); raw != "" {
			offset, err = strconv.Atoi(raw)
			if err != nil || offset < 0 || offset > 10000 {
				fail(http.StatusBadRequest, "Invalid offset.")
				return
			}
		}
		q := db.WithContext(r.Context())
		var items []entry
		var counts *milestoneCounts
		switch r.URL.Query().Get("view") {
		case "organisations":
			items, err = organisations(q, id, offset)
		case "organisation":
			items, err = organisationRepos(q, id, r.URL.Query().Get("id"), offset)
		case "milestones":
			state, search := r.URL.Query().Get("state"), strings.TrimSpace(r.URL.Query().Get("q"))
			if state == "" {
				state = "open"
			}
			if state != "open" && state != "closed" && state != "all" {
				fail(http.StatusBadRequest, "Invalid milestone state.")
				return
			}
			if len(search) > 1024 {
				fail(http.StatusBadRequest, "Milestone search is too long.")
				return
			}
			var stateCounts milestoneCounts
			items, stateCounts, err = milestones(q, id, state, search, offset)
			counts = &stateCounts
		case "milestone_repositories":
			items, err = milestoneRepositories(q, id, offset)
		default:
			fail(http.StatusUnprocessableEntity, "Unknown directory.")
			return
		}
		if err != nil {
			fail(http.StatusInternalServerError, "Unable to load the directory.")
			return
		}
		var next *int
		if len(items) > pageSize {
			items = items[:pageSize]
			if offset+pageSize <= 10000 {
				value := offset + pageSize
				next = &value
			}
		}
		if items == nil {
			items = []entry{}
		}
		_ = json.NewEncoder(w).Encode(result{Items: items, NextOffset: next, Counts: counts})
	})
}

func organisations(db *gorm.DB, userID string, offset int) ([]entry, error) {
	var items []entry
	err := db.Table("organisations AS o").
		Select("o.id, o.name AS title, o.slug AS context, m.role AS state").
		Joins("JOIN memberships AS m ON m.organisation_id = o.id").
		Where("m.user_id = ? AND m.role IN ?", userID, membershipRoles).
		Order("o.name ASC, o.id ASC").Limit(pageSize + 1).Offset(offset).Scan(&items).Error
	for i := range items {
		items[i].Href = "/dashboard/directory?view=organisation&id=" + url.QueryEscape(items[i].ID)
	}
	return items, err
}

var membershipRoles = []string{"owner", "maintainer", "developer", "reporter", "guest"}

type repoEntry struct {
	Entry entry `gorm:"embedded"`
	Owner string
	Slug  string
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
				WHERE m.organisation_id = p.organisation_id AND m.user_id = ? AND m.role IN ?)
			OR EXISTS (SELECT 1 FROM repository_collaborators c
				WHERE c.repository_id = r.id AND c.user_id = ? AND c.role IN ?))`,
			userID, userID, membershipRoles, userID, []string{"read", "write", "admin"})
}

func organisationRepos(db *gorm.DB, userID, id string, offset int) ([]entry, error) {
	var rows []repoEntry
	err := repoQuery(db, userID).
		Joins("JOIN organisations AS organisation ON organisation.id = p.organisation_id").
		Where(`p.organisation_id = ? AND EXISTS (SELECT 1 FROM memberships m
			WHERE m.organisation_id = p.organisation_id AND m.user_id = ? AND m.role IN ?)`, id, userID, membershipRoles).
		Select("r.id, r.slug AS title, r.description, p.name AS context, r.visibility AS state, CASE WHEN r.slug IN ? THEN organisation.slug ELSE u.username END AS owner, r.slug", []string{organisationprofile.PublicRepository, organisationprofile.PrivateRepository}).
		Order("p.name ASC, r.slug ASC, r.id ASC").Limit(pageSize + 1).Offset(offset).Scan(&rows).Error
	items := make([]entry, 0, len(rows))
	for _, row := range rows {
		item := row.Entry
		item.Href = repoPath(row.Owner, row.Slug)
		items = append(items, item)
	}
	return items, err
}

// Matches issueapi's permWriteRepository: repository owners and organisation
// developers/maintainers/owners may create and edit milestones.
const milestoneWriteGrant = `(r.owner_id = ? OR EXISTS (SELECT 1 FROM memberships m
	WHERE m.organisation_id = p.organisation_id AND m.user_id = ?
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
		item := row.Entry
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
	var counts milestoneCounts
	if err := base.Session(&gorm.Session{}).Select(`
		COALESCE(SUM(CASE WHEN ml.state = 'open' THEN 1 ELSE 0 END), 0) AS open_count,
		COALESCE(SUM(CASE WHEN ml.state = 'closed' THEN 1 ELSE 0 END), 0) AS closed_count`).
		Scan(&counts).Error; err != nil {
		return nil, counts, err
	}
	counts.All = counts.Open + counts.Closed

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
		item := row.Entry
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
