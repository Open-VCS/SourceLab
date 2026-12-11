package repoapi

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

const instanceServiceAccountPage = 25

// The instance inventory is intentionally limited to the existing CI status
// principal. It cannot create a User, grant repository ACLs, or issue tokens.
func (s *Server) registerInstanceServiceAccounts(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/service-accounts", s.listInstanceServiceAccounts)
	mux.HandleFunc("POST /api/v1/admin/service-accounts/{repo_id}", func(w http.ResponseWriter, r *http.Request) {
		s.createScopedCIServiceIdentity(w, r, true)
	})
	mux.HandleFunc("POST /api/v1/admin/service-accounts/{repo_id}/{identity_id}/disable", func(w http.ResponseWriter, r *http.Request) {
		s.disableScopedCIServiceIdentity(w, r, true)
	})
}

type instanceServiceAccount struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	RepoID     string `json:"repository_id"`
	RepoSlug   string `json:"repository_slug"`
	Owner      string `json:"repository_owner"`
	CreatedAt  int64  `json:"created_at"`
	DisabledAt int64  `json:"disabled_at"`
	Archived   bool   `json:"repository_archived"`
}

func (s *Server) listInstanceServiceAccounts(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.instanceAdminCaller(w, r); !ok {
		return
	}
	q, after := strings.TrimSpace(r.URL.Query().Get("q")), r.URL.Query().Get("after")
	if !utf8.ValidString(q) || len(q) > 128 || after != "" && !isUUID(after) {
		fail(w, r, http.StatusBadRequest, "invalid service account search or cursor")
		return
	}
	query := statusDB(s.orm, r.Context()).Table("revision_status_service_identities i").
		Select("i.id,i.name,i.created_at,i.disabled_at,r.id AS repo_id,r.slug AS repo_slug,COALESCE(u.username,'') AS owner,r.archived").
		Joins("JOIN repositories r ON r.id=i.repository_id").
		Joins("LEFT JOIN users u ON u.id=r.owner_id").
		Where("r.provisioning_state='active'")
	if q != "" {
		literal := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(q))
		like := "%" + literal + "%"
		query = query.Where("(LOWER(i.name) LIKE ? ESCAPE '!' OR LOWER(r.slug) LIKE ? ESCAPE '!' OR LOWER(u.username) LIKE ? ESCAPE '!')", like, like, like)
	}
	if after != "" {
		query = query.Where("i.id > ?", after)
	}
	result := struct {
		Items []instanceServiceAccount `json:"items"`
		Next  *string                  `json:"next_after"`
	}{Items: []instanceServiceAccount{}}
	if err := query.Order("i.id ASC").Limit(instanceServiceAccountPage + 1).Scan(&result.Items).Error; err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not load service accounts")
		return
	}
	if len(result.Items) > instanceServiceAccountPage {
		next := result.Items[instanceServiceAccountPage-1].ID
		result.Items, result.Next = result.Items[:instanceServiceAccountPage], &next
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) serviceIdentityRepository(w http.ResponseWriter, r *http.Request, instanceAdmin bool) (*repository, string, bool) {
	if !instanceAdmin {
		return s.loadAdminRepository(w, r)
	}
	actor, ok := s.instanceAdminCaller(w, r)
	if !ok {
		return nil, "", false
	}
	id := r.PathValue("repo_id")
	if !isUUID(id) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return nil, "", false
	}
	repo, err := s.findRepository(r.Context(), id)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return nil, "", false
	}
	if repo == nil || !repo.isUserVisible() {
		fail(w, r, http.StatusNotFound, "repository not found")
		return nil, "", false
	}
	return repo, actor, true
}
