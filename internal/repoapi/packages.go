package repoapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	packageFileLimit    = 8 << 20
	packageRepoLimit    = 128 << 20
	packageActiveLimit  = 256
	packageHistoryLimit = 4096
)

// Bound the live payload buffers independently of per-request upload limits.
var packageUploadSlots = make(chan struct{}, 2)
var packageDownloadSlots = make(chan struct{}, 4)
var packageName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
var packageVersion = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,63}$`)
var errPackageSize = errors.New("package file is too large")

type packageRow struct {
	ID           string  `json:"id" gorm:"primaryKey"`
	RepositoryID string  `json:"-"`
	Name         string  `json:"name"`
	Version      string  `json:"version"`
	VersionKey   string  `json:"-"`
	Filename     string  `json:"filename"`
	SHA256       string  `json:"sha256"`
	SizeBytes    int64   `json:"size_bytes"`
	CreatedAt    string  `json:"created_at"`
	RemovedAt    *string `json:"-"`
}

func (packageRow) TableName() string { return "repository_packages" }

type packageBlobRow struct {
	PackageID string `gorm:"primaryKey"`
	Payload   []byte
}

func (packageBlobRow) TableName() string { return "repository_package_blobs" }

type packageView struct {
	packageRow
	DownloadURL string `json:"download_url"`
}

func projectPackage(row packageRow) packageView {
	return packageView{row, "/api/v1/repos/" + row.RepositoryID + "/package-download?id=" + row.ID}
}

func (s *Server) listPackages(w http.ResponseWriter, r *http.Request) {
	actor, repo, ok := s.workbenchRepo(w, r)
	if !ok {
		return
	}
	limit, offset := 20, 0
	params := r.URL.Query()
	for _, item := range []struct {
		key    string
		target *int
		max    int
	}{
		{"limit", &limit, 50}, {"offset", &offset, packageActiveLimit},
	} {
		if raw := params.Get(item.key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || n > item.max {
				fail(w, r, http.StatusUnprocessableEntity, "invalid package pagination")
				return
			}
			*item.target = n
		}
	}
	query := s.orm.WithContext(r.Context()).Model(&packageRow{}).
		Where("repository_id = ? AND removed_at IS NULL", repo.ID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		fail(w, r, http.StatusInternalServerError, "could not load packages")
		return
	}
	var rows []packageRow
	if id := params.Get("id"); id != "" {
		if !isUUID(id) {
			fail(w, r, http.StatusNotFound, "package not found")
			return
		}
		if err := query.Where("id = ?", id).Find(&rows).Error; err != nil {
			fail(w, r, http.StatusInternalServerError, "could not load package")
			return
		}
		if len(rows) == 0 {
			fail(w, r, http.StatusNotFound, "package not found")
			return
		}
	} else if limit > 0 {
		if err := query.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
			fail(w, r, http.StatusInternalServerError, "could not load packages")
			return
		}
	}

	admin, err := s.canAdmin(r.Context(), repo, actor)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not check package permissions")
		return
	}
	result := make([]packageView, 0, len(rows))
	for _, row := range rows {
		result = append(result, projectPackage(row))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"packages": result, "total": total, "can_publish": admin && !repo.Archived && repo.ProvisioningState == "active",
		"max_file_bytes": packageFileLimit,
	})
}

type packageUpload struct {
	name, version, filename string
	payload                 []byte
}

func readPackageUpload(w http.ResponseWriter, r *http.Request) (packageUpload, error) {
	r.Body = http.MaxBytesReader(w, r.Body, packageFileLimit+(32<<10))
	reader, err := r.MultipartReader()
	if err != nil {
		return packageUpload{}, err
	}
	seen := make(map[string]bool, 3)
	var input packageUpload
	for {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return input, err
		}
		name := part.FormName()
		if seen[name] || len(seen) == 3 {
			return input, errors.New("duplicate or unexpected package field")
		}
		seen[name] = true
		if name == "file" {
			input.filename = part.FileName()
			if !validPackageFilename(input.filename) {
				return input, errors.New("invalid package filename")
			}
			input.payload, err = io.ReadAll(io.LimitReader(part, packageFileLimit+1))
			if err != nil {
				return input, err
			}
			if len(input.payload) > packageFileLimit {
				return input, errPackageSize
			}
			if len(input.payload) == 0 {
				return input, errors.New("empty package file")
			}
		} else if name == "name" || name == "version" {
			if part.FileName() != "" {
				return input, errors.New("unexpected upload field")
			}
			value, err := io.ReadAll(io.LimitReader(part, 65))
			if err != nil {
				return input, err
			}
			if len(value) > 64 {
				return input, errors.New("package name or version is too long")
			}
			if name == "name" {
				input.name = strings.ToLower(strings.TrimSpace(string(value)))
			} else {
				input.version = strings.TrimSpace(string(value))
			}
		} else {
			return input, errors.New("unexpected upload field")
		}
		_ = part.Close()
	}
	if !packageName.MatchString(input.name) || !packageVersion.MatchString(input.version) || len(input.payload) == 0 {
		return input, errors.New("missing or invalid package fields")
	}
	return input, nil
}

func validPackageFilename(name string) bool {
	return name != "" && name != "." && name != ".." && len(name) <= 255 &&
		utf8.ValidString(name) && !strings.ContainsAny(name, "/\\") &&
		!strings.ContainsFunc(name, unicode.IsControl) && strings.TrimSpace(name) == name
}

func (s *Server) packageAdmin(w http.ResponseWriter, r *http.Request) (string, *repository, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.caller(w, r, true)
	if !ok {
		return "", nil, false
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return "", nil, false
	}
	repo, err := s.repositoryForView(r.Context(), repoID, actor)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return "", nil, false
	}
	admin, err := s.canAdmin(r.Context(), repo, actor)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not check package permissions")
		return "", nil, false
	}
	if !admin {
		fail(w, r, http.StatusForbidden, "repository administration permission required")
		return "", nil, false
	}
	if repo.Archived || repo.ProvisioningState != "active" {
		fail(w, r, http.StatusConflict, "packages cannot be changed in an archived or inactive repository")
		return "", nil, false
	}
	return actor, repo, true
}

func (s *Server) publishPackage(w http.ResponseWriter, r *http.Request) {
	actor, repo, ok := s.packageAdmin(w, r)
	if !ok {
		return
	}
	select {
	case packageUploadSlots <- struct{}{}:
		defer func() { <-packageUploadSlots }()
	default:
		fail(w, r, http.StatusServiceUnavailable, "package uploads are busy; try again shortly")
		return
	}
	controller := http.NewResponseController(w)
	if controller.SetReadDeadline(time.Now().Add(30*time.Second)) == nil {
		defer func() { _ = controller.SetReadDeadline(time.Time{}) }()
	}
	input, err := readPackageUpload(w, r)
	if err != nil {
		var sizeErr *http.MaxBytesError
		if errors.Is(err, errPackageSize) || errors.As(err, &sizeErr) {
			fail(w, r, http.StatusRequestEntityTooLarge, "package file exceeds the 8 MiB limit")
		} else {
			fail(w, r, http.StatusUnprocessableEntity, "provide a valid package name, version and non-empty file")
		}
		return
	}
	digest := sha256.Sum256(input.payload)
	row := packageRow{ID: uuid.NewString(), RepositoryID: repo.ID, Name: input.name, Version: input.version,
		VersionKey: strings.ToLower(input.version), Filename: input.filename, SHA256: hex.EncodeToString(digest[:]),
		SizeBytes: int64(len(input.payload)), CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	err = s.packageWrite(r.Context(), actor, repo.ID, func(tx *gorm.DB) error {
		var already int64
		if err := tx.Model(&packageRow{}).Where("repository_id = ? AND name = ? AND version_key = ?", repo.ID, row.Name, row.VersionKey).Count(&already).Error; err != nil {
			return err
		}
		if already > 0 {
			return &apiError{http.StatusConflict, "that package version was already published"}
		}
		var usage struct{ ActiveCount, TotalCount, TotalBytes int64 }
		if err := tx.Model(&packageRow{}).Select(`COUNT(*) AS total_count,
			COALESCE(SUM(CASE WHEN removed_at IS NULL THEN 1 ELSE 0 END), 0) AS active_count,
			COALESCE(SUM(CASE WHEN removed_at IS NULL THEN size_bytes ELSE 0 END), 0) AS total_bytes`).
			Where("repository_id = ?", repo.ID).Scan(&usage).Error; err != nil {
			return err
		}
		if usage.TotalCount >= packageHistoryLimit {
			return &apiError{http.StatusConflict, "repository has reached its limit of 4,096 published package versions"}
		}
		if usage.ActiveCount >= packageActiveLimit || usage.TotalBytes > packageRepoLimit-row.SizeBytes {
			return &apiError{http.StatusConflict, "repository package storage is full; remove a version before publishing another"}
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return tx.Create(&packageBlobRow{PackageID: row.ID, Payload: input.payload}).Error
	})
	if err != nil {
		s.packageWriteError(w, r, err)
		return
	}
	s.audit(r.Context(), actor, repo.ID, "publish-package")
	writeJSON(w, http.StatusCreated, projectPackage(row))
}

func (s *Server) removePackage(w http.ResponseWriter, r *http.Request) {
	actor, repo, ok := s.packageAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("package_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "package not found")
		return
	}
	err := s.packageWrite(r.Context(), actor, repo.ID, func(tx *gorm.DB) error {
		result := tx.Model(&packageRow{}).Where("repository_id = ? AND id = ? AND removed_at IS NULL", repo.ID, id).
			Update("removed_at", time.Now().UTC().Format(time.RFC3339Nano))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Where("package_id = ?", id).Delete(&packageBlobRow{}).Error
	})
	if err != nil {
		s.packageWriteError(w, r, err)
		return
	}
	s.audit(r.Context(), actor, repo.ID, "remove-package")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) packageWrite(ctx context.Context, actor, repoID string, write func(*gorm.DB) error) error {
	// Never allow GORM to interpolate artifact bytes into slow/query error logs.
	db := s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	return db.Transaction(func(tx *gorm.DB) error {
		var current repositoryRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", repoID).Take(&current).Error; err != nil {
			return err
		}
		if current.Archived || current.ProvisioningState != "active" {
			return &apiError{http.StatusConflict, "repository changed; reload the packages page"}
		}
		repository := repositoryFromRow(current)
		auth := &Server{orm: tx}
		admin, err := auth.canAdmin(ctx, &repository, actor)
		if err != nil {
			return err
		}
		if !admin {
			return &apiError{http.StatusForbidden, "repository administration permission required"}
		}
		return write(tx)
	})
}

func (s *Server) packageWriteError(w http.ResponseWriter, r *http.Request, err error) {
	var api *apiError
	switch {
	case errors.As(err, &api):
		fail(w, r, api.status, api.message)
	case errors.Is(err, gorm.ErrRecordNotFound):
		fail(w, r, http.StatusNotFound, "package not found")
	case errors.Is(err, gorm.ErrDuplicatedKey):
		fail(w, r, http.StatusConflict, "that package version was already published")
	default:
		fail(w, r, http.StatusInternalServerError, "could not save package")
	}
}

func (s *Server) downloadPackage(w http.ResponseWriter, r *http.Request) {
	_, repo, ok := s.workbenchRepo(w, r)
	if !ok {
		return
	}
	id := r.URL.Query().Get("id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "package not found")
		return
	}
	select {
	case packageDownloadSlots <- struct{}{}:
		defer func() { <-packageDownloadSlots }()
	default:
		fail(w, r, http.StatusServiceUnavailable, "package downloads are busy; try again shortly")
		return
	}
	var row packageRow
	err := s.orm.WithContext(r.Context()).Where("repository_id = ? AND id = ? AND removed_at IS NULL", repo.ID, id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusNotFound, "package not found")
		return
	}
	if err != nil || row.SizeBytes < 1 || row.SizeBytes > packageFileLimit || !validPackageFilename(row.Filename) {
		fail(w, r, http.StatusServiceUnavailable, "package file is unavailable")
		return
	}
	var blob packageBlobRow
	// A portable byte length guard prevents corrupted import rows from
	// allocating beyond the upload limit. SQLite length(blob) is byte length;
	// MySQL/PostgreSQL LENGTH likewise counts bytes for binary types.
	err = s.orm.WithContext(r.Context()).Where("package_id = ? AND LENGTH(payload) = ?", id, row.SizeBytes).
		Take(&blob).Error
	digest := sha256.Sum256(blob.Payload)
	if err != nil || int64(len(blob.Payload)) != row.SizeBytes || hex.EncodeToString(digest[:]) != row.SHA256 {
		fail(w, r, http.StatusServiceUnavailable, "package file failed integrity verification")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": row.Filename}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	controller := http.NewResponseController(w)
	if controller.SetWriteDeadline(time.Now().Add(30*time.Second)) == nil {
		defer func() { _ = controller.SetWriteDeadline(time.Time{}) }()
	}
	http.ServeContent(w, r, row.Filename, time.Time{}, bytes.NewReader(blob.Payload))
}
