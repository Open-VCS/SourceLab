package repoapi

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/teamprofile"
	"github.com/Open-VCS/SourceLab/internal/worksearch"
)

const repositoryTemplatePageSize = 10

type repositoryTemplateChoice struct {
	ID    string `json:"id"`
	Owner string `json:"owner"`
	Slug  string `json:"slug"`
}

type repositoryTemplatePage struct {
	Items []repositoryTemplateChoice `json:"items"`
	Next  *string                    `json:"next_after"`
}

// The catalog contains only public routing metadata. Selection still has to
// fetch the live consent and exact native revision from getRepositoryTemplate.
func (s *Server) listRepositoryTemplates(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	if s.configuration.ReadOnlyMode() {
		fail(w, r, http.StatusForbidden, "this SourceLab instance is read-only")
		return
	}
	ctx := r.Context()
	active, err := activeTemplateActor(ctx, s.orm, actor)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not check repository creation access")
		return
	}
	if !active {
		fail(w, r, http.StatusForbidden, "repository creation is not available for this account")
		return
	}
	allowed, err := instance.CanCreate(ctx, s.orm, s.configuration, instanceconfig.AllowUserRepositoryCreationKey, actor)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not check repository creation access")
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "only instance administrators can create repositories on this instance")
		return
	}
	if s.remote == "" || s.lore == nil || s.tokens == nil {
		fail(w, r, http.StatusServiceUnavailable, "native repository templates are not available")
		return
	}
	args := r.URL.Query()
	search, after := strings.TrimSpace(args.Get("q")), args.Get("after")
	if len(search) > maxRepositorySearchQuery || !utf8.ValidString(search) || strings.ContainsRune(search, 0) {
		fail(w, r, http.StatusBadRequest, "invalid template search")
		return
	}
	// A public Team profile's canonical route is under its Team; other
	// public repositories use the owning account, as repositoryRouteNamespace does.
	const namespace = "CASE WHEN r.slug = '" + teamprofile.PublicRepository + "' THEN team.slug ELSE owner.username END"
	query := s.orm.WithContext(ctx).Table("repositories AS r").
		Select("r.id, r.slug, r.archived, r.visibility, r.provisioning_state, r.lore_repository_id, r.lore_remote_name, " + namespace + " AS route_owner").
		Joins("JOIN users owner ON owner.id = r.owner_id").
		Joins("LEFT JOIN projects project ON project.id = r.project_id").
		Joins("LEFT JOIN teams team ON team.id = project.team_id").
		Where("r.visibility = 'public' AND r.provisioning_state = 'active' AND r.archived = FALSE").
		Where("r.template_sharing_generation <> '' AND r.lore_repository_id <> '' AND r.lore_remote_name <> ''").
		Where(namespace + " <> ''")
	if search != "" {
		slugMatch := "LOWER(r.slug) LIKE ? ESCAPE '!'"
		ownerMatch := "LOWER(" + namespace + ") LIKE ? ESCAPE '!'"
		if owner, slug, qualified := strings.Cut(search, "/"); qualified {
			query = query.Where("("+ownerMatch+" AND "+slugMatch+")", worksearch.Pattern(owner), worksearch.Pattern(slug))
		} else {
			pattern := worksearch.Pattern(search)
			query = query.Where("("+slugMatch+" OR "+ownerMatch+")", pattern, pattern)
		}
	}
	if after != "" {
		slug, id, found := strings.Cut(after, "/")
		normalized, err := normalizeRepositoryName(slug)
		if !found || err != nil || normalized != slug || !isUUID(id) {
			fail(w, r, http.StatusBadRequest, "invalid template page cursor")
			return
		}
		query = query.Where("(r.slug > ? OR (r.slug = ? AND r.id > ?))", slug, slug, id)
	}

	var rows []struct {
		Repo       repositoryRow `gorm:"embedded"`
		RouteOwner string
	}
	if err := query.Order("r.slug ASC, r.id ASC").Limit(repositoryTemplatePageSize + 1).Scan(&rows).Error; err != nil {
		fail(w, r, http.StatusInternalServerError, "could not load repository templates")
		return
	}
	page := repositoryTemplatePage{Items: make([]repositoryTemplateChoice, 0, repositoryTemplatePageSize)}
	if len(rows) > repositoryTemplatePageSize {
		rows = rows[:repositoryTemplatePageSize]
		last := rows[len(rows)-1].Repo
		next := last.Slug + "/" + last.ID
		page.Next = &next
	}
	for _, row := range rows {
		if s.eligiblePublicTemplate(row.Repo) && fullMergeHash(*row.Repo.LoreRepositoryID, 32) {
			page.Items = append(page.Items, repositoryTemplateChoice{ID: row.Repo.ID, Owner: row.RouteOwner, Slug: row.Repo.Slug})
		}
	}
	writeJSON(w, http.StatusOK, page)
}
