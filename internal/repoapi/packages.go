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
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	packageFileLimit         = 8 << 20
	packageRepoLimit         = 128 << 20
	packageActiveLimit       = 256
	packageHistoryLimit      = 4096
	packageBackendDatabase   = "database"
	packageBackendFilesystem = "filesystem"
	packageBackendS3         = "s3"
)

// Bound the live payload buffers independently of per-request upload limits.
var packageUploadSlots = make(chan struct{}, 2)
var packageDownloadSlots = make(chan struct{}, 4)
var packageName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
var packageVersion = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,63}$`)
var errPackageSize = errors.New("package file is too large")

type packageRow struct {
	ID             string `gorm:"primaryKey"`
	RepositoryID   string
	Name           string
	Version        string
	VersionKey     string
	Filename       string
	SHA256         string
	SizeBytes      int64
	StorageBackend string
	CreatedAt      string
	RemovedAt      *string
}

func (packageRow) TableName() string { return "repository_packages" }

type packageBlobRow struct {
	PackageID string `gorm:"primaryKey"`
	Payload   []byte
}

func (packageBlobRow) TableName() string { return "repository_package_blobs" }

// packageView is the HTTP representation of a package. It is deliberately
// separate from the GORM model so that persistence changes cannot alter the
// wire contract.
type packageView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Filename    string `json:"filename"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	CreatedAt   string `json:"created_at"`
	DownloadURL string `json:"download_url"`
}

func projectPackage(row packageRow) packageView {
	return packageView{
		ID: row.ID, Name: row.Name, Version: row.Version, Filename: row.Filename,
		SHA256: row.SHA256, SizeBytes: row.SizeBytes, CreatedAt: row.CreatedAt,
		DownloadURL: "/api/v1/repos/" + row.RepositoryID + "/package-download?id=" + row.ID,
	}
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
		"max_file_bytes": s.packageLimits().file,
	})
}

type packageLimits struct {
	file, repository int64
	timeout          time.Duration
}

func (s *Server) packageLimits() packageLimits {
	legacy := packageLimits{packageFileLimit, packageRepoLimit, 30 * time.Second}
	if s.packageBlobs == nil {
		return legacy
	}
	return packageLimits{s.packageMaxFile, s.packageMaxRepo, s.packageTimeout}
}

type packageUpload struct {
	name, version, filename string
	payload                 []byte
	staged                  *packageblob.Staged
}

func readPackageUpload(w http.ResponseWriter, r *http.Request, max int64, store *packageblob.Store) (packageUpload, error) {
	const overhead = 32 << 10
	if r.ContentLength > max+overhead {
		return packageUpload{}, errPackageSize
	}
	r.Body = http.MaxBytesReader(w, r.Body, max+overhead)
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
			if store != nil {
				input.staged, err = store.Stage(r.Context(), part, max)
				if err != nil {
					return input, err
				}
				if input.staged.Size == 0 {
					return input, errors.New("empty package file")
				}
			} else {
				input.payload, err = io.ReadAll(io.LimitReader(part, max+1))
				if err != nil {
					return input, err
				}
				if int64(len(input.payload)) > max {
					return input, errPackageSize
				}
				if len(input.payload) == 0 {
					return input, errors.New("empty package file")
				}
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
	if !packageName.MatchString(input.name) || !packageVersion.MatchString(input.version) || !seen["file"] {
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
	limits := s.packageLimits()
	if limits.file <= 0 || limits.repository < limits.file || limits.timeout <= 0 {
		fail(w, r, http.StatusServiceUnavailable, "package storage is unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), limits.timeout)
	defer cancel()
	if s.packageBlobs != nil {
		r = r.WithContext(ctx)
	}
	controller := http.NewResponseController(w)
	if controller.SetReadDeadline(time.Now().Add(limits.timeout)) == nil {
		defer func() { _ = controller.SetReadDeadline(time.Time{}) }()
	}
	input, err := readPackageUpload(w, r, limits.file, s.packageBlobs)
	if input.staged != nil {
		defer input.staged.Close()
	}
	if err != nil {
		var sizeErr *http.MaxBytesError
		var diskErr *os.PathError
		switch {
		case errors.Is(err, errPackageSize), errors.Is(err, packageblob.ErrTooLarge), errors.As(err, &sizeErr):
			fail(w, r, http.StatusRequestEntityTooLarge, "package file exceeds the configured limit")
		case ctx.Err() != nil:
			fail(w, r, http.StatusRequestTimeout, "package upload timed out")
		case errors.As(err, &diskErr):
			fail(w, r, http.StatusInsufficientStorage, "could not stage the package file")
		default:
			fail(w, r, http.StatusUnprocessableEntity, "provide a valid package name, version and non-empty file")
		}
		return
	}
	row := packageRow{ID: uuid.NewString(), RepositoryID: repo.ID, Name: input.name, Version: input.version,
		VersionKey: strings.ToLower(input.version), Filename: input.filename, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		StorageBackend: packageBackendDatabase}
	if input.staged != nil {
		row.StorageBackend, row.SizeBytes, row.SHA256 = packageBackendFilesystem, input.staged.Size, input.staged.SHA256
		if s.packageS3 != nil {
			row.StorageBackend = packageBackendS3
		}
	} else {
		digest := sha256.Sum256(input.payload)
		row.SizeBytes, row.SHA256 = int64(len(input.payload)), hex.EncodeToString(digest[:])
	}

	unlock, err := s.acquirePackagePublication(r.Context())
	if err != nil {
		s.packageWriteError(w, r, err)
		return
	}
	defer unlock()
	if input.staged != nil {
		// Apply the same live session, CSRF and Origin checks after the stream
		// and outside the SQL transaction (SQLite uses one connection).
		current, ok := s.caller(w, r, true)
		if !ok {
			return
		}
		if current != actor {
			fail(w, r, http.StatusUnauthorized, "authentication changed during upload")
			return
		}
	}
	if row.StorageBackend == packageBackendS3 {
		// Prove that the writer and version/quota are valid before a large
		// remote transfer. Commit a cleanup receipt first. GC is fenced by
		// the same lock across this receipt, the send, and final publication.
		err := s.packageWrite(ctx, actor, repo.ID, func(tx *gorm.DB) error {
			if err := validatePackagePublish(tx, row, limits); err != nil {
				return err
			}
			return s.queueRemotePackageRemoval(tx, row.ID)
		})
		if err != nil {
			s.packageWriteError(w, r, err)
			return
		}
		// Transfer outside the SQL transaction; a slow bucket must not pin a
		// SQLite writer. The shared publication lock still fences backup and
		// GC through the final transaction, including ambiguous responses.
		if err := s.packageS3.Publish(ctx, input.staged, row.ID); err != nil {
			if ctx.Err() != nil {
				fail(w, r, http.StatusRequestTimeout, "package upload timed out")
			} else {
				fail(w, r, http.StatusServiceUnavailable, "could not publish the package to S3 storage")
			}
			return
		}
		current, ok := s.caller(w, r, true)
		if !ok {
			return
		}
		if current != actor {
			fail(w, r, http.StatusUnauthorized, "authentication changed during upload")
			return
		}
	}
	err = s.packageWrite(r.Context(), actor, repo.ID, func(tx *gorm.DB) error {
		if err := validatePackagePublish(tx, row, limits); err != nil {
			return err
		}
		if input.staged != nil {
			// Keep the filesystem object on any ambiguous SQL error: an
			// acknowledged failed response cannot prove a failed commit.
			if row.StorageBackend == packageBackendFilesystem {
				if err := s.packageBlobs.Publish(input.staged, row.ID); err != nil {
					return &apiError{http.StatusInsufficientStorage, "could not finalize the package file"}
				}
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			if row.StorageBackend == packageBackendS3 {
				return tx.Delete(&store.RemotePackageWrite{}, "id = ? AND scope = ?", row.ID, s.packageS3.Scope()).Error
			}
			return nil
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

func validatePackagePublish(tx *gorm.DB, row packageRow, limits packageLimits) error {
	var already int64
	if err := tx.Model(&packageRow{}).Where("repository_id = ? AND name = ? AND version_key = ?", row.RepositoryID, row.Name, row.VersionKey).Count(&already).Error; err != nil {
		return err
	}
	if already > 0 {
		return &apiError{http.StatusConflict, "that package version was already published"}
	}
	var usage struct{ ActiveCount, TotalCount, TotalBytes int64 }
	if err := tx.Model(&packageRow{}).Select(`COUNT(*) AS total_count,
		COALESCE(SUM(CASE WHEN removed_at IS NULL THEN 1 ELSE 0 END), 0) AS active_count,
		COALESCE(SUM(CASE WHEN removed_at IS NULL THEN size_bytes ELSE 0 END), 0) AS total_bytes`).
		Where("repository_id = ?", row.RepositoryID).Scan(&usage).Error; err != nil {
		return err
	}
	if usage.TotalCount >= packageHistoryLimit {
		return &apiError{http.StatusConflict, "repository has reached its limit of 4,096 published package versions"}
	}
	if usage.ActiveCount >= packageActiveLimit || usage.TotalBytes > limits.repository-row.SizeBytes {
		return &apiError{http.StatusConflict, "repository package storage is full; remove a version before publishing another"}
	}
	return nil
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
	unlock, err := s.acquirePackagePublication(r.Context())
	if err != nil {
		s.packageWriteError(w, r, err)
		return
	}
	defer unlock()
	err = s.packageWrite(r.Context(), actor, repo.ID, func(tx *gorm.DB) error {
		result := tx.Model(&packageRow{}).Where("repository_id = ? AND id = ? AND removed_at IS NULL", repo.ID, id).
			Update("removed_at", time.Now().UTC().Format(time.RFC3339Nano))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if s.packageS3 != nil {
			var remote int64
			if err := tx.Model(&packageRow{}).Where("id = ? AND storage_backend = ?", id, packageBackendS3).Count(&remote).Error; err != nil {
				return err
			}
			if remote == 1 {
				if err := s.queueRemotePackageRemoval(tx, id); err != nil {
					return err
				}
			}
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

func (s *Server) acquirePackagePublication(ctx context.Context) (func(), error) {
	if s.packageBlobs == nil {
		return func() {}, nil
	}
	release, err := s.packageBlobs.Acquire(ctx, false)
	if err != nil {
		return nil, &apiError{http.StatusServiceUnavailable, "package storage is busy"}
	}
	return release, nil
}

func (s *Server) cleanPackageObjects(ctx context.Context) error {
	// Scripted failures and cancellations can leave a finalized object with
	// no row. Confirm absence after a grace period, never on a write error.
	lookup := func(backend string) func(context.Context, string) (bool, error) {
		return func(ctx context.Context, id string) (bool, error) {
			var count int64
			err := s.orm.WithContext(ctx).Model(&packageRow{}).
				Where("id = ? AND storage_backend = ? AND removed_at IS NULL", id, backend).
				Count(&count).Error
			return count != 0, err
		}
	}
	localErr := s.packageBlobs.Cleanup(ctx, lookup(packageBackendFilesystem), time.Hour, 128)
	if s.packageS3 == nil || ctx.Err() != nil {
		return localErr
	}
	return errors.Join(localErr, s.cleanRemotePackageObjects(ctx, lookup(packageBackendS3)))
}

func (s *Server) queueRemotePackageRemoval(tx *gorm.DB, id string) error {
	job := store.RemotePackageWrite{ID: id, Scope: s.packageS3.Scope(), CollectAfter: time.Now().Add(time.Hour).Unix()}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"scope", "collect_after"})}).Create(&job).Error
}

func (s *Server) queueDeletedRepositoryPackageRemovals(tx *gorm.DB, repoID string) error {
	if s.packageS3 == nil {
		return nil
	}
	var ids []string
	if err := tx.Model(&packageRow{}).Where("repository_id = ? AND storage_backend = ? AND removed_at IS NULL",
		repoID, packageBackendS3).Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.queueRemotePackageRemoval(tx, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) cleanRemotePackageObjects(ctx context.Context, isLive func(context.Context, string) (bool, error)) error {
	release, err := s.packageBlobs.Acquire(ctx, true)
	if err != nil {
		return err
	}
	defer release()
	db := s.orm.WithContext(ctx)
	now := time.Now()
	var jobs []store.RemotePackageWrite
	if err := db.Where("scope = ? AND collect_after <= ?", s.packageS3.Scope(), now.Unix()).
		Order("collect_after, id").Limit(128).Find(&jobs).Error; err != nil {
		return err
	}
	var outcomes []error
	for _, job := range jobs {
		live, err := isLive(ctx, job.ID)
		if err != nil {
			return errors.Join(append(outcomes, err)...)
		}
		if !live {
			if err := s.packageS3.Delete(ctx, job.ID); err != nil && !errors.Is(err, os.ErrNotExist) {
				// Do not let a single inaccessible object starve later work.
				outcomes = append(outcomes, err, db.Model(&job).Update("collect_after", now.Add(time.Hour).Unix()).Error)
				continue
			}
		}
		if err := db.Delete(&job).Error; err != nil {
			return errors.Join(append(outcomes, err)...)
		}
	}
	return errors.Join(outcomes...)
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
	if err != nil || row.SizeBytes < 1 || !validPackageFilename(row.Filename) {
		fail(w, r, http.StatusServiceUnavailable, "package file is unavailable")
		return
	}
	var body io.ReadSeeker
	var writeDeadline time.Time
	switch row.StorageBackend {
	case "", packageBackendDatabase:
		if row.SizeBytes > packageFileLimit {
			fail(w, r, http.StatusServiceUnavailable, "package file is unavailable")
			return
		}
		var blob packageBlobRow
		// Portable byte length guard before allocating a legacy DB blob.
		err = s.orm.WithContext(r.Context()).Where("package_id = ? AND LENGTH(payload) = ?", id, row.SizeBytes).
			Take(&blob).Error
		digest := sha256.Sum256(blob.Payload)
		if err != nil || int64(len(blob.Payload)) != row.SizeBytes || hex.EncodeToString(digest[:]) != row.SHA256 {
			fail(w, r, http.StatusServiceUnavailable, "package file failed integrity verification")
			return
		}
		body = bytes.NewReader(blob.Payload)
	case packageBackendFilesystem, packageBackendS3:
		if s.packageBlobs == nil || row.StorageBackend == packageBackendS3 && s.packageS3 == nil {
			fail(w, r, http.StatusServiceUnavailable, "package file storage is unavailable")
			return
		}
		ranges := r.Header.Values("Range")
		if len(ranges) > 1 || (len(ranges) == 1 && strings.Contains(ranges[0], ",")) {
			fail(w, r, http.StatusRequestedRangeNotSatisfiable, "only one byte range is supported")
			return
		}
		writeDeadline = time.Now().Add(s.packageTimeout)
		ctx, cancel := context.WithDeadline(r.Context(), writeDeadline)
		defer cancel()
		var file packageblob.VerifiedFile
		if row.StorageBackend == packageBackendS3 {
			file, err = s.packageS3.OpenVerified(ctx, s.packageBlobs, row.ID, row.SizeBytes, row.SHA256)
			if err == nil {
				// Recheck visibility after the slow external transfer and
				// before sending any verified bytes to the browser.
				if _, _, ok := s.workbenchRepo(w, r); !ok {
					_ = file.Close()
					return
				}
				var n int64
				if err := s.orm.WithContext(ctx).Model(&packageRow{}).Where(
					"id = ? AND repository_id = ? AND removed_at IS NULL", id, repo.ID).Count(&n).Error; err != nil || n != 1 {
					_ = file.Close()
					fail(w, r, http.StatusNotFound, "package not found")
					return
				}
			}
		} else {
			file, err = s.packageBlobs.OpenVerified(ctx, row.ID, row.SizeBytes, row.SHA256)
		}
		if err != nil {
			fail(w, r, http.StatusServiceUnavailable, "package file failed integrity verification")
			return
		}
		defer file.Close()
		body = file
	default:
		fail(w, r, http.StatusServiceUnavailable, "package file storage is unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": row.Filename}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	controller := http.NewResponseController(w)
	if writeDeadline.IsZero() {
		writeDeadline = time.Now().Add(30 * time.Second)
	}
	if controller.SetWriteDeadline(writeDeadline) == nil {
		defer func() { _ = controller.SetWriteDeadline(time.Time{}) }()
	}
	http.ServeContent(w, r, row.Filename, time.Time{}, body)
}
