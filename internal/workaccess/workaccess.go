// Package workaccess manages a signed-in user's recent items, starred repositories, and personal to-dos.
package workaccess

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	pageSize  = 24
	maxOffset = 2400
)

type visit struct {
	UserID       string    `gorm:"type:varchar(36);not null;primaryKey;index:idx_work_visit_user_time,priority:1"`
	Kind         string    `gorm:"type:varchar(16);not null;primaryKey"`
	TargetID     string    `gorm:"type:varchar(36);not null;primaryKey"`
	RepositoryID string    `gorm:"type:varchar(36);not null"`
	VisitedAt    time.Time `gorm:"not null;index:idx_work_visit_user_time,priority:2,sort:desc"`
}

func (visit) TableName() string { return "user_work_visits" }

type star struct {
	UserID       string    `gorm:"type:varchar(36);not null;primaryKey;index:idx_work_star_user_time,priority:1"`
	RepositoryID string    `gorm:"type:varchar(36);not null;primaryKey"`
	StarredAt    time.Time `gorm:"not null;index:idx_work_star_user_time,priority:2,sort:desc"`
}

func (star) TableName() string { return "user_work_stars" }

// SchemaModels exposes the private workspace tables to the central store migration.
func SchemaModels() []any { return []any{&visit{}, &star{}, &todo{}} }

// Migrate installs only the workspace tables, leaving existing repositories,
// users and other application data untouched.
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(SchemaModels()...)
}

// Register mounts the per-user work endpoints. userID must authenticate the
// session and enforce the existing Origin/CSRF rules on unsafe requests.
func Register(mux *http.ServeMux, db *gorm.DB, userID func(*http.Request) (string, error)) {
	h := handler{db: db, userID: userID, now: time.Now}
	mux.HandleFunc("GET /api/v1/user/work/access", h.list)
	mux.HandleFunc("POST /api/v1/user/work/recent", h.record)
	mux.HandleFunc("PUT /api/v1/user/work/stars/{repositoryID}", h.setStar)
	mux.HandleFunc("DELETE /api/v1/user/work/stars/{repositoryID}", h.setStar)
	mux.HandleFunc("GET /api/v1/user/work/todos", h.listTodos)
	mux.HandleFunc("POST /api/v1/user/work/todos", h.saveTodo)
	mux.HandleFunc("DELETE /api/v1/user/work/todos/{kind}/{id}", h.completeTodo)
}

type handler struct {
	db     *gorm.DB
	userID func(*http.Request) (string, error)
	now    func() time.Time
}

func (h handler) authenticate(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, err := h.userID(r)
	if err != nil || id == "" {
		fail(w, http.StatusUnauthorized, "authentication required")
		return "", false
	}
	w.Header().Set("Cache-Control", "no-store")
	return id, true
}

func fail(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func validID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.String() == value
}

type workTarget struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

func (t workTarget) valid() bool {
	return (t.Kind == "repository" || t.Kind == "issue" || t.Kind == "pull") && validID(t.ID)
}

func readTarget(w http.ResponseWriter, r *http.Request) (workTarget, bool) {
	var target workTarget
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&target); err != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || !target.valid() {
		fail(w, http.StatusBadRequest, "invalid work item")
		return workTarget{}, false
	}
	return target, true
}

func targetRepository(w http.ResponseWriter, db *gorm.DB, user string, target workTarget) string {
	query := visibleRepositories(db, user, true)
	switch target.Kind {
	case "repository":
		query = query.Where("r.id = ?", target.ID)
	case "issue":
		query = query.Joins("JOIN issues i ON i.repository_id = r.id").Where("r.issues_enabled = ? AND i.id = ?", true, target.ID)
	case "pull":
		query = query.Joins("JOIN pull_requests p ON p.repository_id = r.id").Where("r.pulls_enabled = ? AND p.id = ?", true, target.ID)
	}
	return accessibleRepository(w, query)
}

func (h handler) record(w http.ResponseWriter, r *http.Request) {
	user, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	body, ok := readTarget(w, r)
	if !ok {
		return
	}
	db := h.db.WithContext(r.Context())
	repoID := targetRepository(w, db, user, body)
	if repoID == "" {
		return
	}
	value := visit{UserID: user, Kind: body.Kind, TargetID: body.ID, RepositoryID: repoID, VisitedAt: h.now().UTC()}
	if err := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "kind"}, {Name: "target_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"visited_at"}),
	}).Create(&value).Error; err != nil {
		fail(w, http.StatusInternalServerError, "unable to record work item")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) setStar(w http.ResponseWriter, r *http.Request) {
	user, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	id := r.PathValue("repositoryID")
	if !validID(id) {
		fail(w, http.StatusBadRequest, "invalid repository ID")
		return
	}
	db := h.db.WithContext(r.Context())
	if accessibleRepository(w, visibleRepositories(db, user, true).Where("r.id = ?", id)) == "" {
		return
	}
	var err error
	if r.Method == http.MethodDelete {
		err = db.Where("user_id = ? AND repository_id = ?", user, id).Delete(&star{}).Error
	} else {
		value := star{UserID: user, RepositoryID: id, StarredAt: h.now().UTC()}
		err = db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "repository_id"}},
			DoNothing: true,
		}).Create(&value).Error
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "unable to update starred repository")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func accessibleRepository(w http.ResponseWriter, query *gorm.DB) string {
	var target struct{ ID string }
	result := query.Select("r.id").Limit(1).Find(&target)
	if result.Error != nil {
		fail(w, http.StatusInternalServerError, "unable to check work item")
		return ""
	}
	if result.RowsAffected == 0 {
		fail(w, http.StatusNotFound, "work item not found")
		return ""
	}
	return target.ID
}

// Keep this predicate aligned with repoapi.repositoryReadableBy and
// issueapi's repository grant. EXISTS avoids duplicates and N+1 grants even
// when a caller can read a repository through several grants.
func visibleRepositories(db *gorm.DB, user string, includePublic bool) *gorm.DB {
	query := db.Table("repositories AS r").Where("r.provisioning_state NOT IN ?", []string{"failed", "deleting"})
	grants := `r.owner_id = ? OR
		EXISTS (SELECT 1 FROM repository_collaborators c WHERE c.repository_id = r.id AND c.user_id = ? AND c.role IN ('read', 'write', 'admin')) OR
		EXISTS (SELECT 1 FROM projects pr JOIN memberships m ON m.organisation_id = pr.organisation_id
			WHERE pr.id = r.project_id AND m.user_id = ? AND m.role IN ('guest', 'reporter', 'developer', 'maintainer', 'owner'))`
	if includePublic {
		grants = "r.visibility = 'public' OR " + grants
	}
	return query.Where("("+grants+")", user, user, user)
}

type row struct {
	ID               string
	Kind             string
	Title            string
	Owner            string
	Slug             string
	RepositoryID     string
	StarRepositoryID *string
	OccurredAt       string
	VisitedAt        *time.Time
	StarredAt        *time.Time
}

type item struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Title        string `json:"title"`
	Repository   string `json:"repository"`
	OccurredAt   string `json:"occurred_at"`
	Href         string `json:"href"`
	RepositoryID string `json:"repository_id"`
	Starred      bool   `json:"starred"`
}

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	user, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	filter := r.URL.Query().Get("filter")
	offset, ok := readOffset(w, r)
	if !ok {
		return
	}

	db := h.db.WithContext(r.Context())
	fields := commonItemFields
	query := visibleRepositories(db, user, filter != "repositories").Joins("JOIN users u ON u.id = r.owner_id").
		Joins("LEFT JOIN user_work_stars s ON s.user_id = ? AND s.repository_id = r.id", user)
	switch filter {
	case "", "recent":
		fields += targetItemFields + ", v.visited_at"
		query = joinWorkTargets(query.Joins("JOIN user_work_visits v ON v.user_id = ? AND v.repository_id = r.id", user)).
			Order("v.visited_at DESC, v.kind ASC, v.target_id ASC")
	case "starred":
		fields += "r.id, 'repository' AS kind, r.slug AS title, s.starred_at"
		query = query.Where("s.repository_id IS NOT NULL").Order("s.starred_at DESC, r.id ASC")
	case "repositories":
		fields += "r.id, 'repository' AS kind, r.slug AS title"
		query = query.Order("r.created_at DESC, r.id ASC")
	default:
		fail(w, http.StatusBadRequest, "invalid work access filter")
		return
	}
	page, ok := loadPage(w, query, fields, offset)
	if ok {
		writePage(w, page)
	}
}

const commonItemFields = "r.id AS repository_id, r.slug, u.username AS owner, s.repository_id AS star_repository_id, r.created_at AS occurred_at, "
const targetItemFields = `v.target_id AS id, v.kind,
	CASE WHEN v.kind = 'issue' THEN i.title WHEN v.kind = 'pull' THEN p.title ELSE r.slug END AS title`

// joinWorkTargets resolves real records and drops deleted or disabled items.
// The caller must join the user-scoped work table with alias v first.
func joinWorkTargets(query *gorm.DB) *gorm.DB {
	return query.
		Joins("LEFT JOIN issues i ON v.kind = 'issue' AND i.id = v.target_id AND i.repository_id = r.id AND r.issues_enabled = ?", true).
		Joins("LEFT JOIN pull_requests p ON v.kind = 'pull' AND p.id = v.target_id AND p.repository_id = r.id AND r.pulls_enabled = ?", true).
		Where("((v.kind = 'repository' AND v.target_id = r.id) OR i.id IS NOT NULL OR p.id IS NOT NULL)")
}

func readOffset(w http.ResponseWriter, r *http.Request) (int, bool) {
	offsetText := r.URL.Query().Get("offset")
	offset := 0
	if offsetText != "" {
		value, err := strconv.Atoi(offsetText)
		if err != nil || value < 0 || value > maxOffset {
			fail(w, http.StatusBadRequest, "invalid offset")
			return 0, false
		}
		offset = value
	}

	return offset, true
}

type accessPage struct {
	Items      []item `json:"items"`
	NextOffset *int   `json:"next_offset"`
}

func loadPage(w http.ResponseWriter, query *gorm.DB, fields string, offset int) (accessPage, bool) {
	var rows []row
	if err := query.Select(fields).Limit(pageSize + 1).Offset(offset).Scan(&rows).Error; err != nil {
		fail(w, http.StatusInternalServerError, "unable to load work items")
		return accessPage{}, false
	}
	response := accessPage{Items: make([]item, 0, pageSize)}
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		if next := offset + pageSize; next <= maxOffset {
			response.NextOffset = &next
		}
	}
	for _, record := range rows {
		response.Items = append(response.Items, record.item())
	}
	return response, true
}

func writePage(w http.ResponseWriter, response any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func (r row) item() item {
	href := "/" + url.PathEscape(r.Owner) + "/" + url.PathEscape(r.Slug)
	if r.Kind == "issue" {
		href += "/issues/" + url.PathEscape(r.ID)
	}
	if r.Kind == "pull" {
		href = "/dashboard/pulls/" + url.PathEscape(r.ID)
	}
	occurredAt := r.OccurredAt
	if r.VisitedAt != nil {
		occurredAt = r.VisitedAt.UTC().Format(time.RFC3339Nano)
	}
	if r.StarredAt != nil {
		occurredAt = r.StarredAt.UTC().Format(time.RFC3339Nano)
	}
	return item{ID: r.ID, Kind: r.Kind, Title: r.Title, Repository: r.Owner + "/" + r.Slug,
		OccurredAt: occurredAt, Href: href, RepositoryID: r.RepositoryID, Starred: r.StarRepositoryID != nil}
}
