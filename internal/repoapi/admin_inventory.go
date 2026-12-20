package repoapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/authapi"
)

const repositoryInventoryPageSize = 25

type inventoryRepository struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	Owner         string `json:"owner"`
	Project       string `json:"project"`
	TeamNamespace string `json:"team"`
	Visibility    string `json:"visibility"`
	State         string `json:"state"`
	Archived      bool   `json:"archived"`
	IssuesEnabled bool   `json:"issues_enabled"`
}

type inventoryPage struct {
	Items []inventoryRepository `json:"items"`
	Next  *string               `json:"next_after"`
}

type inventoryCursor struct {
	Slug string `json:"s"`
	ID   string `json:"i"`
}

func (s *Server) registerRepositoryInventory(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/repositories", s.listRepositoryInventory)
	mux.HandleFunc("PUT /api/v1/admin/repositories/{repo_id}/archived", s.setRepositoryInventoryArchived)
	s.registerIssueModeration(mux)
}

func (s *Server) canAdministerRepositoryInventory(ctx context.Context, actor string) (bool, error) {
	var count int64
	err := s.orm.WithContext(ctx).Table("users").
		Where("id = ? AND is_admin = TRUE AND suspended = FALSE", actor).Count(&count).Error
	return err == nil && count == 1, err
}

func (s *Server) instanceAdminCaller(w http.ResponseWriter, r *http.Request) (string, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, authErr := s.userID(r)
	if authErr != nil || actor == "" {
		var reason *authapi.Error
		if errors.As(authErr, &reason) {
			authapi.WriteError(w, reason)
		} else {
			fail(w, r, http.StatusUnauthorized, "authentication required")
		}
		return "", false
	}
	allowed, err := s.canAdministerRepositoryInventory(r.Context(), actor)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not check instance administrator access")
		return "", false
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "instance administrator access required")
		return "", false
	}
	return actor, true
}

func (s *Server) listRepositoryInventory(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.instanceAdminCaller(w, r); !ok {
		return
	}
	args := r.URL.Query()
	search := strings.TrimSpace(args.Get("q"))
	visibility, state, after := args.Get("visibility"), args.Get("state"), args.Get("after")
	teamID := args.Get("team_id")
	if !utf8.ValidString(search) || len(search) > 255 ||
		(visibility != "" && visibility != "public" && visibility != "private") ||
		(state != "" && state != "active" && state != "archived" && state != "unavailable") ||
		(teamID != "" && !isUUID(teamID)) ||
		len(after) > 2048 {
		fail(w, r, http.StatusBadRequest, "invalid repository inventory filter")
		return
	}
	// Only return operational metadata, not private descriptions, clone
	// addresses, file access, membership or credential details.
	query := s.orm.WithContext(r.Context()).Table("repositories AS r").
		Select("r.id, r.slug, COALESCE(u.username, '') AS owner, COALESCE(p.name, '') AS project, COALESCE(o.name, '') AS team_namespace, r.visibility, r.provisioning_state AS state, r.archived, r.issues_enabled").
		Joins("LEFT JOIN users u ON u.id=r.owner_id").
		Joins("LEFT JOIN projects p ON p.id=r.project_id").
		Joins("LEFT JOIN teams o ON o.id=p.team_id")
	if search != "" {
		literal := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(search))
		pattern := "%" + literal + "%"
		query = query.Where("(LOWER(r.slug) LIKE ? ESCAPE '!' OR LOWER(u.username) LIKE ? ESCAPE '!' OR LOWER(p.name) LIKE ? ESCAPE '!' OR LOWER(o.name) LIKE ? ESCAPE '!')", pattern, pattern, pattern, pattern)
	}
	if teamID != "" {
		query = query.Where("o.id = ?", teamID)
	}
	if visibility != "" {
		query = query.Where("r.visibility = ?", visibility)
	}
	switch state {
	case "active":
		query = query.Where("r.provisioning_state = ? AND r.archived = FALSE", "active")
	case "archived":
		query = query.Where("r.provisioning_state = ? AND r.archived = TRUE", "active")
	case "unavailable":
		query = query.Where("r.provisioning_state <> ?", "active")
	}
	if after != "" {
		raw, err := base64.RawURLEncoding.DecodeString(after)
		var cursor inventoryCursor
		if err != nil || json.Unmarshal(raw, &cursor) != nil || !isUUID(cursor.ID) || !utf8.ValidString(cursor.Slug) || len(cursor.Slug) > 255 {
			fail(w, r, http.StatusBadRequest, "invalid repository inventory cursor")
			return
		}
		query = query.Where("(r.slug > ? OR (r.slug = ? AND r.id > ?))", cursor.Slug, cursor.Slug, cursor.ID)
	}
	reply := inventoryPage{Items: []inventoryRepository{}}
	if err := query.Order("r.slug ASC, r.id ASC").Limit(repositoryInventoryPageSize + 1).Scan(&reply.Items).Error; err != nil {
		fail(w, r, http.StatusInternalServerError, "could not load repository inventory")
		return
	}
	if len(reply.Items) > repositoryInventoryPageSize {
		reply.Items = reply.Items[:repositoryInventoryPageSize]
		last := reply.Items[len(reply.Items)-1]
		payload, _ := json.Marshal(inventoryCursor{Slug: last.Slug, ID: last.ID})
		next := base64.RawURLEncoding.EncodeToString(payload)
		reply.Next = &next
	}
	for i := range reply.Items {
		reply.Items[i].State = publicRepositoryProvisioningState(reply.Items[i].State)
	}
	writeJSON(w, http.StatusOK, reply)
}

func (s *Server) setRepositoryInventoryArchived(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.instanceAdminCaller(w, r)
	if !ok {
		return
	}
	id := r.PathValue("repo_id")
	if !isUUID(id) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	var body struct {
		Archived *bool `json:"archived"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Archived == nil {
		fail(w, r, http.StatusBadRequest, "archived must be true or false")
		return
	}
	if err := s.changeRepositoryArchive(r.Context(), actor, id, *body.Archived, true); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
