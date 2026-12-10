package projectapi

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/Open-VCS/SourceLab/internal/organisationprofile"
	"gorm.io/gorm"
)

const organisationProfilePageSize = 20

type organisationProfileAPI struct {
	*server
	db *gorm.DB
}

type profileRepository struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Href        string `json:"href"`
}

type profileResponse struct {
	Name             string              `json:"name"`
	Slug             string              `json:"slug"`
	View             string              `json:"view"`
	MemberID         string              `json:"member_organisation_id,omitempty"`
	CanCreateProject bool                `json:"can_create_project,omitempty"`
	CanPublish       bool                `json:"can_publish,omitempty"`
	Published        *bool               `json:"published,omitempty"`
	ReadmeRepository *profileRepository  `json:"readme_repository,omitempty"`
	Repositories     []profileRepository `json:"repositories"`
	NextOffset       *int                `json:"next_offset"`
}

func (p organisationProfileAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/organisation-profiles/{slug}", p.profile)
	mux.HandleFunc("PUT /api/v1/organisations/{org_id}/profile-visibility", p.setVisibility)
}

func (p organisationProfileAPI) profile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	query := r.URL.Query()
	view := query.Get("view")
	if view != "" && view != "public" {
		writeError(w, errInvalidOperation("unknown organisation view"))
		return
	}
	offset := 0
	if raw := query.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeError(w, errInvalidOperation("invalid repository offset"))
			return
		}
		offset = n
	}
	callerID, authErr := p.userID(r)
	if authErr != nil {
		callerID = ""
	}
	slug := r.PathValue("slug")
	var row struct {
		ID, Slug, Name string
		ProfilePublic  bool
		MemberRole     string
	}
	q := p.db.WithContext(r.Context()).Table("organisations AS o").
		Select("o.id, o.slug, o.name, o.profile_public, COALESCE(m.role, '') AS member_role").
		Joins("LEFT JOIN memberships m ON m.organisation_id = o.id AND m.user_id = ?", callerID).
		Where("o.slug = ?", slug)
	err := q.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, errNotFound("organisation"))
		return
	}
	if err != nil {
		writeInternal(w, err)
		return
	}
	member := callerID != "" && role(row.MemberRole).allows(permissionViewRepository)
	if !row.ProfilePublic && !member {
		writeError(w, errNotFound("organisation"))
		return
	}
	out := profileResponse{Name: row.Name, Slug: row.Slug, View: "public", Repositories: []profileRepository{}}
	readmeSlug := organisationprofile.PublicRepository
	if member {
		out.MemberID = row.ID
		out.CanPublish = role(row.MemberRole).allows(permissionManageOrganisation)
		out.CanCreateProject = role(row.MemberRole).allows(permissionManageProject)
		out.Published = &row.ProfilePublic
		if view != "public" {
			out.View = "member"
			readmeSlug = organisationprofile.PrivateRepository
		}
	}
	if offset == 0 {
		var readme struct{ ID string }
		visibility, _ := organisationprofile.RequiredVisibility(readmeSlug)
		readmeQuery := p.db.WithContext(r.Context()).Table("repositories AS r").
			Select("r.id").
			Joins("JOIN projects j ON j.id = r.project_id").
			Joins("JOIN organisations o ON o.id = j.organisation_id").
			Where("o.id = ? AND r.slug = ? AND r.visibility = ? AND r.provisioning_state = ?", row.ID, readmeSlug, visibility, "active").
			Where("r.lore_remote_name = ?", organisationprofile.RemoteName(row.ID, readmeSlug))
		if !member {
			readmeQuery = readmeQuery.Where("o.profile_public = ?", true)
		}
		err := readmeQuery.Take(&readme).Error
		if err == nil {
			out.ReadmeRepository = &profileRepository{ID: readme.ID, Title: readmeSlug, Href: "/" + url.PathEscape(row.Slug) + "/" + url.PathEscape(readmeSlug)}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			writeInternal(w, err)
			return
		}
	}
	if out.View == "member" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	var repos []struct {
		ID, Title, Description, Owner string
	}
	repoQuery := p.db.WithContext(r.Context()).Table("repositories AS r").
		Select("r.id, r.slug AS title, r.description, u.username AS owner").
		Joins("JOIN users u ON u.id = r.owner_id").
		Joins("JOIN projects j ON j.id = r.project_id").
		Joins("JOIN organisations o ON o.id = j.organisation_id").
		Where("o.id = ? AND r.visibility = ? AND r.provisioning_state = ?", row.ID, "public", "active").
		Where("r.slug NOT IN ?", []string{organisationprofile.PublicRepository, organisationprofile.PrivateRepository})
	if !member {
		repoQuery = repoQuery.Where("o.profile_public = ?", true)
	}
	if err := repoQuery.Order("r.slug ASC, r.id ASC").Offset(offset).Limit(organisationProfilePageSize + 1).Scan(&repos).Error; err != nil {
		writeInternal(w, err)
		return
	}
	if len(repos) > organisationProfilePageSize {
		nextOffset := offset + organisationProfilePageSize
		out.NextOffset = &nextOffset
		repos = repos[:organisationProfilePageSize]
	}
	for _, repo := range repos {
		out.Repositories = append(out.Repositories, profileRepository{
			ID: repo.ID, Title: repo.Title, Description: repo.Description,
			Href: "/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Title),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (p organisationProfileAPI) setVisibility(w http.ResponseWriter, r *http.Request) {
	callerID, ok := p.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("org_id")
	if !validUUID(orgID) {
		writeError(w, errInvalidOperation("invalid organisation ID"))
		return
	}
	var body struct {
		Published *bool `json:"published"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Published == nil {
		writeError(w, errInvalidOperation("published is required"))
		return
	}
	err := p.organisationWrite(r.Context(), orgID, callerID, permissionManageOrganisation, "only organisation owners can publish its profile",
		func(tx dataStore, _ *membership) error {
			return tx.(*sqlStore).orm.WithContext(r.Context()).Table("organisations").Where("id = ?", orgID).Update("profile_public", *body.Published).Error
		})
	if writeOrganisationError(w, err) {
		return
	}
	writeJSON(w, http.StatusNoContent, nil)
}
