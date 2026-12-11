package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/accountnamespace"
	"github.com/Open-VCS/SourceLab/internal/organisationprofile"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type profileContent struct {
	DisplayName string `json:"display_name"`
	Bio         string `json:"bio"`
	Readme      string `json:"readme"`
	Published   bool   `json:"published"`
}

type profileRepository struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Description string `json:"description"`
	Visibility  string `json:"visibility"`
	Archived    bool   `json:"archived"`
	IconVersion string `json:"icon_version,omitempty"`
}

type personalProfile struct {
	Username string `json:"username"`
	Joined   string `json:"joined,omitempty"`
	profileContent
	Repositories []profileRepository `json:"repositories"`
}

func (s *Server) registerPersonalProfiles(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/user/profile", s.getMyProfile)
	mux.HandleFunc("PUT /api/v1/user/profile", s.updateMyProfile)
	mux.HandleFunc("GET /api/v1/users/{username}/profile", s.getNamedProfile)
	mux.HandleFunc("POST /api/v1/users/{username}/profile/report", s.reportProfile)
}

func activeProfileAccounts(db *gorm.DB) *gorm.DB {
	return db.Table("users u").Joins("LEFT JOIN personal_profiles p ON p.user_id = u.id").Where("u.suspended = FALSE")
}

func publishedProfileAccount(db *gorm.DB, username string) *gorm.DB {
	return db.Where(accountnamespace.UsernameOrAliasSQL("u")+" AND p.published = TRUE", username, accountnamespace.AliasKey(username))
}

func (s *Server) readPersonalProfile(ctx context.Context, ownerID, username string) (personalProfile, error) {
	var identity struct {
		ID, Username, CreatedAt, DisplayName, Bio, Readme string
		Published                                         bool
	}
	own := ownerID != ""
	view := activeProfileAccounts(s.orm.WithContext(ctx)).
		Select("u.id,u.username,u.created_at,COALESCE(p.display_name,'') AS display_name,COALESCE(p.bio,'') AS bio,COALESCE(p.readme,'') AS readme,COALESCE(p.published,FALSE) AS published")
	if own {
		view = view.Where("u.id = ?", ownerID)
	} else {
		view = publishedProfileAccount(view, username)
	}
	if err := view.Take(&identity).Error; err != nil {
		return personalProfile{}, err
	}
	result := personalProfile{Username: identity.Username, profileContent: profileContent{
		DisplayName: identity.DisplayName, Bio: identity.Bio, Readme: identity.Readme, Published: identity.Published,
	}, Repositories: []profileRepository{}}
	if own {
		result.Joined = identity.CreatedAt
	}
	query := s.orm.WithContext(ctx).Model(&repositoryRow{}).
		Select("id,slug,description,visibility,archived,icon_version").
		Where("owner_id = ? AND provisioning_state = ? AND slug NOT IN ?", identity.ID, "active",
			[]string{organisationprofile.PublicRepository, organisationprofile.PrivateRepository}).
		Order("slug ASC")
	if !own {
		query = query.Where("visibility = ?", "public")
	}
	return result, query.Find(&result.Repositories).Error
}

func (s *Server) writePersonalProfile(w http.ResponseWriter, r *http.Request, ownerID, username string) {
	result, err := s.readPersonalProfile(r.Context(), ownerID, username)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusNotFound, "profile not found")
	} else if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not load profile")
	} else {
		writeJSON(w, http.StatusOK, result)
	}
}

func (s *Server) getMyProfile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if caller, ok := s.caller(w, r, true); ok {
		s.writePersonalProfile(w, r, caller, "")
	}
}

func (s *Server) getNamedProfile(w http.ResponseWriter, r *http.Request) {
	// Revocable opt-in and repository visibility must not become cache keys.
	w.Header().Set("Cache-Control", "no-store")
	s.writePersonalProfile(w, r, "", r.PathValue("username"))
}

func (s *Server) updateMyProfile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	caller, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	var in *profileContent
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil || in == nil || !errors.Is(decoder.Decode(new(any)), io.EOF) {
		fail(w, r, http.StatusBadRequest, "invalid profile")
		return
	}
	name, validName := store.NormaliseProfileDisplayName(in.DisplayName)
	in.DisplayName = name
	in.Bio = strings.TrimSpace(in.Bio)
	if !validName || utf8.RuneCountInString(in.Bio) > 320 || len(in.Readme) > 16<<10 ||
		strings.ContainsRune(in.Bio, 0) || strings.ContainsRune(in.Readme, 0) {
		fail(w, r, http.StatusUnprocessableEntity, "profile name, bio, or README exceeds its limit or contains invalid characters")
		return
	}
	row := store.PersonalProfile{UserID: caller, DisplayName: in.DisplayName, Bio: in.Bio, Readme: in.Readme, Published: in.Published}
	err := s.orm.WithContext(r.Context()).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"display_name", "bio", "readme", "published"})}).Create(&row).Error
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not save profile")
		return
	}
	writeJSON(w, http.StatusOK, in)
}
