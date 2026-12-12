package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

var releaseVersion = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,63}$`)

type releaseRow struct {
	ID           string `gorm:"primaryKey"`
	RepositoryID string
	Version      string
	VersionKey   string
	Title        string
	Notes        string
	BranchID     string
	BranchName   string
	Revision     string
	CreatedAt    string
	UpdatedAt    string
}

func (releaseRow) TableName() string { return "repository_releases" }

// releaseView is the HTTP representation of a release. It is deliberately
// separate from the GORM model so that persistence changes cannot alter the
// wire contract.
type releaseView struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	Title       string `json:"title"`
	Notes       string `json:"notes"`
	BranchID    string `json:"branch_id"`
	BranchName  string `json:"branch_name"`
	Revision    string `json:"revision"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
	DownloadURL string `json:"download_url,omitempty"`
}

func releaseViewFrom(release releaseRow) releaseView {
	return releaseView{
		ID: release.ID, Version: release.Version, Title: release.Title, Notes: release.Notes,
		BranchID: release.BranchID, BranchName: release.BranchName, Revision: release.Revision,
		CreatedAt: release.CreatedAt, UpdatedAt: release.UpdatedAt,
	}
}

func (s *Server) releaseView(repo *repository, actor string, release releaseRow) releaseView {
	result := releaseViewFrom(release)
	// The native server requires credentials to read a checkout. Anonymous
	// visitors still see public release notes and their exact revision.
	if s.remote != "" && (actor != "" || s.tokens == nil) && repo.ProvisioningState == "active" &&
		fullMergeHash(release.BranchID, 32) && fullMergeHash(release.Revision, 64) {
		result.DownloadURL = "/api/v1/repos/" + repo.ID + "/branches/" + release.BranchID +
			"/snapshot?" + url.Values{"revision": {release.Revision}}.Encode()
	}
	return result
}

func (s *Server) listReleases(w http.ResponseWriter, r *http.Request) {
	actor, repo, ok := s.workbenchRepo(w, r)
	if !ok {
		return
	}
	query := s.orm.WithContext(r.Context()).Model(&releaseRow{}).Where("repository_id = ?", repo.ID)
	var count int64
	if err := query.Count(&count).Error; err != nil {
		fail(w, r, http.StatusInternalServerError, "could not load releases")
		return
	}
	limit, offset := 20, 0
	params := r.URL.Query()
	for _, item := range []struct {
		key         string
		destination *int
		max         int
	}{{"limit", &limit, 50}, {"offset", &offset, 1000000}} {
		if val := params.Get(item.key); val != "" {
			n, err := strconv.Atoi(val)
			if err != nil || n < 0 || n > item.max {
				fail(w, r, http.StatusUnprocessableEntity, "invalid release pagination")
				return
			}
			*item.destination = n
		}
	}
	rows := make([]releaseRow, 0)
	if id := params.Get("id"); id != "" {
		if !isUUID(id) {
			fail(w, r, http.StatusNotFound, "release not found")
			return
		}
		if err := query.Where("id = ?", id).Find(&rows).Error; err != nil {
			fail(w, r, http.StatusInternalServerError, "could not load release")
			return
		}
		if len(rows) == 0 {
			fail(w, r, http.StatusNotFound, "release not found")
			return
		}
	} else if limit > 0 {
		if err := query.Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
			fail(w, r, http.StatusInternalServerError, "could not load releases")
			return
		}
	}
	admin, err := s.canAdmin(r.Context(), repo, actor)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not check release permissions")
		return
	}
	result := make([]releaseView, 0, len(rows))
	for _, row := range rows {
		result = append(result, s.releaseView(repo, actor, row))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"releases": result, "total": count, "can_edit": admin && !repo.Archived,
		"can_publish": admin && !repo.Archived && s.canPublishRelease(repo),
	})
}

func (s *Server) canPublishRelease(repo *repository) bool {
	return s.remote != "" && s.lore != nil && repo.ProvisioningState == "active" && repo.LoreRepositoryID != nil && *repo.LoreRepositoryID != ""
}

type releaseMetadata struct {
	Title string `json:"title"`
	Notes string `json:"notes"`
}

func (m *releaseMetadata) validate() bool {
	m.Title = strings.TrimSpace(m.Title)
	m.Notes = strings.TrimSpace(m.Notes)
	return m.Title != "" && utf8.RuneCountInString(m.Title) <= 200 &&
		!strings.ContainsFunc(m.Title, unicode.IsControl) &&
		len(m.Notes) <= 48<<10 &&
		!strings.ContainsFunc(m.Notes, func(r rune) bool {
			return unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r'
		})
}

func decodeRelease(w http.ResponseWriter, r *http.Request, value any) error {
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 320<<10))
	reader.DisallowUnknownFields()
	if err := reader.Decode(value); err != nil {
		return err
	}
	if err := reader.Decode(new(any)); err != io.EOF {
		return errors.New("unexpected data after request")
	}
	return nil
}

func (s *Server) releaseAdmin(w http.ResponseWriter, r *http.Request) (string, *repository, bool) {
	if _, ok := s.caller(w, r, true); !ok {
		return "", nil, false
	}
	actor, repo, ok := s.workbenchRepo(w, r)
	if !ok {
		return "", nil, false
	}
	admin, err := s.canAdmin(r.Context(), repo, actor)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not check release permissions")
		return "", nil, false
	}
	if !admin {
		fail(w, r, http.StatusForbidden, "repository administration permission required")
		return "", nil, false
	}
	if repo.Archived {
		fail(w, r, http.StatusConflict, "archived repositories cannot publish or edit releases")
		return "", nil, false
	}
	return actor, repo, true
}

func (s *Server) publishRelease(w http.ResponseWriter, r *http.Request) {
	actor, repo, ok := s.releaseAdmin(w, r)
	if !ok {
		return
	}
	if !s.canPublishRelease(repo) {
		fail(w, r, http.StatusConflict, "publishing requires an active native Lore repository")
		return
	}
	var input struct {
		releaseMetadata
		Version  string `json:"version"`
		BranchID string `json:"branch_id"`
		Revision string `json:"revision"`
	}
	if err := decodeRelease(w, r, &input); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid release request")
		return
	}
	input.Version = strings.TrimSpace(input.Version)
	if !input.validate() || !releaseVersion.MatchString(input.Version) {
		fail(w, r, http.StatusUnprocessableEntity, "enter a title, a valid version of up to 64 characters, and notes up to 48 KiB")
		return
	}
	if !fullMergeHash(input.BranchID, 32) || !fullMergeHash(input.Revision, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "select a valid Lore branch and revision")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "repository storage is unavailable")
		return
	}
	events, err := s.runLoreLimited(ctx, workspace, actor, false, "--remote", "branch", "info", input.BranchID)
	branch, found := branchFromInfo(events, input.BranchID)
	if err != nil || !found {
		fail(w, r, http.StatusConflict, "unable to verify the selected Lore branch; reload its revision before publishing")
		return
	}
	if !strings.EqualFold(branch.Revision, input.Revision) {
		fail(w, r, http.StatusConflict, "the branch advanced; refresh its revision before publishing")
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	row := releaseRow{ID: uuid.NewString(), RepositoryID: repo.ID, Version: input.Version,
		VersionKey: strings.ToLower(input.Version), Title: input.Title, Notes: input.Notes,
		BranchID: strings.ToLower(branch.ID), BranchName: branch.Name, Revision: strings.ToLower(branch.Revision),
		CreatedAt: now, UpdatedAt: now}
	err = s.writeRelease(r.Context(), actor, repo, "publish_release", func(tx *gorm.DB) error {
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		payload := repositoryhook.Payload{Event: repositoryhook.ReleasePublished, RepositoryID: repo.ID,
			RepositorySlug: repo.Slug, Release: &repositoryhook.Release{ID: row.ID, Version: row.Version, BranchID: row.BranchID, Revision: row.Revision}}
		if err := s.hooks.Enqueue(tx, payload, ""); err != nil {
			return err
		}
		if err := s.hooks.EnqueueTeamNamespaceRelease(tx, payload); err != nil {
			return err
		}
		return s.hooks.EnqueueSystemRelease(tx, payload)
	})
	if err != nil {
		s.releaseWriteError(w, r, err)
		return
	}
	s.audit(r.Context(), actor, repo.ID, "publish-release")
	writeJSON(w, http.StatusCreated, s.releaseView(repo, actor, row))
}

func (s *Server) editRelease(w http.ResponseWriter, r *http.Request) {
	actor, repo, ok := s.releaseAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("release_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "release not found")
		return
	}
	var input releaseMetadata
	if err := decodeRelease(w, r, &input); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid release request")
		return
	}
	if !input.validate() {
		fail(w, r, http.StatusUnprocessableEntity, "enter a title of up to 200 characters and notes up to 48 KiB")
		return
	}
	var row releaseRow
	err := s.writeRelease(r.Context(), actor, repo, "edit_release", func(tx *gorm.DB) error {
		query := tx.Where("repository_id = ? AND id = ?", repo.ID, id)
		if err := query.Take(&row).Error; err != nil {
			return err
		}
		row.Title, row.Notes, row.UpdatedAt = input.Title, input.Notes, time.Now().UTC().Format(time.RFC3339Nano)
		return tx.Model(&row).Updates(map[string]any{"title": row.Title, "notes": row.Notes, "updated_at": row.UpdatedAt}).Error
	})
	if err != nil {
		s.releaseWriteError(w, r, err)
		return
	}
	s.audit(r.Context(), actor, repo.ID, "edit-release")
	writeJSON(w, http.StatusOK, s.releaseView(repo, actor, row))
}

func (s *Server) writeRelease(ctx context.Context, actor string, repo *repository, action string, write func(*gorm.DB) error) error {
	// Release notes may be private. GORM's default slow/failed-query logs
	// interpolate values, so do not include release content in SQL logs.
	orm := s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	return orm.Transaction(func(tx *gorm.DB) error {
		var current repositoryRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", repo.ID).Take(&current).Error; err != nil {
			return err
		}
		if current.Archived || current.ProvisioningState != "active" ||
			current.LoreRepositoryID == nil || repo.LoreRepositoryID == nil || *current.LoreRepositoryID != *repo.LoreRepositoryID {
			return &apiError{http.StatusConflict, "repository changed; reload before saving the release"}
		}
		authorized := &Server{orm: tx}
		currentRepo := repositoryFromRow(current)
		allowed, err := authorized.canAdmin(ctx, &currentRepo, actor)
		if err != nil {
			return err
		}
		if !allowed {
			return &apiError{http.StatusForbidden, "repository administration permission required"}
		}
		if err := write(tx); err != nil {
			return err
		}
		return appendRepositoryAudit(tx, actor, repo.ID, action)
	})
}

func (s *Server) releaseWriteError(w http.ResponseWriter, r *http.Request, err error) {
	var api *apiError
	switch {
	case errors.As(err, &api):
		fail(w, r, api.status, api.message)
	case errors.Is(err, gorm.ErrDuplicatedKey):
		fail(w, r, http.StatusConflict, "this release version already exists")
	case errors.Is(err, gorm.ErrRecordNotFound):
		fail(w, r, http.StatusNotFound, "release not found")
	default:
		fail(w, r, http.StatusInternalServerError, "could not save release")
	}
}
