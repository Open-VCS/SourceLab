package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-VCS/VersionLab/internal/revisionstatus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// RevisionStatusIngestPath is a machine-only exception to the instance session
// gate. No other endpoint recognises status-report credentials.
const RevisionStatusIngestPath = "/api/v1/ci/revision-status"
const (
	maxStatusCredentials = 32
	maxStatusContexts    = 64
	statusRetrySeconds   = 5
)

var statusVerificationSlots = make(chan struct{}, 6)
var errStatusScope = errors.New("revision status scope expired or changed")

func (s *Server) registerRevisionStatuses(mux *http.ServeMux) {
	mux.HandleFunc("POST "+RevisionStatusIngestPath, s.postRevisionStatus)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/revision-statuses", s.listRevisionStatuses)
	s.registerCIServiceIdentities(mux)
	const credentials = "/api/v1/repos/{repo_id}/revision-status-credentials"
	mux.HandleFunc("GET "+credentials, s.listStatusCredentials)
	mux.HandleFunc("POST "+credentials, s.createStatusCredential)
	mux.HandleFunc("DELETE "+credentials+"/{credential_id}", s.revokeStatusCredential)
}

type statusCredentialView struct {
	ID                string `json:"id"`
	Context           string `json:"context"`
	CreatedAt         int64  `json:"created_at"`
	ExpiresAt         int64  `json:"expires_at"`
	ServiceIdentityID string `json:"service_identity_id,omitempty"`
}

func viewStatusCredential(c revisionstatus.Credential) statusCredentialView {
	return statusCredentialView{ID: c.ID, Context: c.Context, CreatedAt: c.CreatedAt, ExpiresAt: c.ExpiresAt, ServiceIdentityID: c.ServiceIdentityID}
}

func decodeStatusRequest(w http.ResponseWriter, r *http.Request, target any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(target) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		fail(w, r, http.StatusBadRequest, "invalid revision status request")
		return false
	}
	return true
}

func (s *Server) listStatusCredentials(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	var rows []revisionstatus.Credential
	if err := s.orm.WithContext(r.Context()).Select("id", "status_context", "created_at", "expires_at", "service_identity_id").
		Where("repository_id = ? AND revoked_at = 0 AND expires_at > ?", repo.ID, time.Now().Unix()).
		Order("created_at DESC, id ASC").Limit(maxStatusCredentials).Find(&rows).Error; err != nil {
		fail(w, r, http.StatusInternalServerError, "could not list status-report credentials")
		return
	}
	out := make([]statusCredentialView, 0, len(rows))
	for _, row := range rows {
		out = append(out, viewStatusCredential(row))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) validStatusRepository(repo *repository) bool {
	return s.remote != "" && s.lore != nil && s.tokens != nil && !repo.Archived &&
		repo.ProvisioningState == "active" && repo.LoreRepositoryID != nil && validLoreRemoteName(repo.LoreRemoteName)
}

func (s *Server) createStatusCredential(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "status reporting requires an active managed Lore repository")
		return
	}
	var in struct {
		Context           string `json:"context"`
		Expires           int    `json:"expires_in_days"`
		ServiceIdentityID string `json:"service_identity_id"`
	}
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	if !revisionstatus.ValidContext(in.Context) || in.Expires < 1 || in.Expires > 365 {
		fail(w, r, http.StatusUnprocessableEntity, "provide a lowercase status context of up to 80 characters and an expiry from 1 to 365 days")
		return
	}
	if in.ServiceIdentityID != "" && !isUUID(in.ServiceIdentityID) {
		fail(w, r, http.StatusNotFound, "active CI service identity not found")
		return
	}
	if in.ServiceIdentityID != "" && !s.hasCIServiceReader() {
		fail(w, r, http.StatusConflict, "scoped native verification is unavailable")
		return
	}
	id, secret, hash, err := revisionstatus.Issue()
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not generate a status-report credential")
		return
	}
	now := time.Now().Unix()
	record := revisionstatus.Credential{ID: id, RepositoryID: repo.ID, ActorID: actor, Context: in.Context, Digest: hash, ServiceIdentityID: in.ServiceIdentityID,
		CreatedAt: now, ExpiresAt: now + int64(in.Expires)*86400}
	ctx := r.Context()
	err = s.auditMutation(ctx, actor, repo.ID, "create_revision_status_credential", func(tx *Server) error {
		var active int64
		if err := tx.orm.Model(&repositoryRow{}).Where("id=? AND archived=FALSE AND provisioning_state='active'", repo.ID).Count(&active).Error; err != nil {
			return err
		}
		if active != 1 {
			return &apiError{http.StatusConflict, "repository is no longer active"}
		}
		if _, err := activeCIServiceName(tx.orm, repo.ID, in.ServiceIdentityID); errors.Is(err, gorm.ErrRecordNotFound) {
			return &apiError{http.StatusNotFound, "active CI service identity not found"}
		} else if err != nil {
			return err
		}
		var count int64
		if err := tx.orm.Model(&revisionstatus.Credential{}).Where("repository_id=? AND revoked_at=0 AND expires_at>?", repo.ID, now).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxStatusCredentials {
			return &apiError{http.StatusConflict, "revoke an existing status-report credential before issuing another"}
		}
		return tx.orm.Create(&record).Error
	})
	if err != nil {
		statusMutationError(w, r, err, "could not create a status-report credential")
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		statusCredentialView
		Token string `json:"token"`
	}{viewStatusCredential(record), secret})
}

func (s *Server) revokeStatusCredential(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	id := r.PathValue("credential_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "status-report credential not found")
		return
	}
	err := s.auditMutation(r.Context(), actor, repo.ID, "revoke_revision_status_credential", func(tx *Server) error {
		res := tx.orm.Model(&revisionstatus.Credential{}).Where("id=? AND repository_id=? AND revoked_at=0", id, repo.ID).
			UpdateColumn("revoked_at", time.Now().Unix())
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			return nil
		}
		var count int64
		if err := tx.orm.Model(&revisionstatus.Credential{}).Where("id=? AND repository_id=?", id, repo.ID).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return &apiError{http.StatusNotFound, "status-report credential not found"}
		}
		return errAuditNoChange
	})
	if err != nil {
		statusMutationError(w, r, err, "could not revoke the status-report credential")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func statusMutationError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	var intent *apiError
	if errors.As(err, &intent) {
		fail(w, r, intent.status, intent.message)
		return
	}
	fail(w, r, http.StatusInternalServerError, fallback)
}

type statusReportInput struct {
	RepositoryID string `json:"repository_id,omitempty"`
	Branch       string `json:"branch_id"`
	Revision     string `json:"revision"`
	State        string `json:"state"`
	Description  string `json:"description"`
	TargetURL    string `json:"target_url"`
}

func validStatusText(value string, limit int) bool {
	return utf8.ValidString(value) && len(value) <= limit &&
		!strings.ContainsFunc(value, func(c rune) bool { return unicode.IsControl(c) || unicode.In(c, unicode.Cf) })
}

func (in statusReportInput) valid() bool {
	if (in.RepositoryID != "" && !isUUID(in.RepositoryID)) || !fullMergeHash(in.Branch, 32) || !fullMergeHash(in.Revision, 64) || !validStatusText(in.Description, 512) {
		return false
	}
	switch in.State {
	case "pending", "running", "success", "failure", "cancelled":
	default:
		return false
	}
	if in.TargetURL == "" {
		return true
	}
	if !validStatusText(in.TargetURL, 1024) || !strings.HasPrefix(in.TargetURL, "https://") ||
		strings.ContainsAny(in.TargetURL, "\\?#") {
		return false
	}
	u, err := url.Parse(in.TargetURL)
	return err == nil && u.Hostname() != "" && u.User == nil && u.Scheme == "https" && u.Opaque == ""
}

func statusDB(db *gorm.DB, ctx context.Context) *gorm.DB {
	// The credential hash and any external build details are not log data.
	return db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
}

func (s *Server) checkStatusScope(ctx context.Context, db *gorm.DB, record revisionstatus.Credential, lock bool) (*repository, string, error) {
	var row repositoryRow
	q := db
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.Where("id = ?", record.RepositoryID).Take(&row).Error; err != nil {
		return nil, "", err
	}
	repo := repositoryFromRow(row)
	if !s.validStatusRepository(&repo) {
		return nil, "", errStatusScope
	}
	var active int64
	if err := db.Table("users").Where("id = ? AND suspended = FALSE", record.ActorID).Count(&active).Error; err != nil {
		return nil, "", err
	}
	checked := &Server{orm: db}
	allowed, err := checked.canAdmin(ctx, &repo, record.ActorID)
	if err != nil {
		return nil, "", err
	}
	if !allowed || active != 1 {
		return nil, "", errStatusScope
	}
	name, err := activeCIServiceName(db, repo.ID, record.ServiceIdentityID)
	if err != nil {
		return nil, "", err
	}
	return &repo, name, nil
}

func (s *Server) postRevisionStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	deny := func() {
		w.Header().Set("WWW-Authenticate", `Bearer realm="VersionLab revision status"`)
		fail(w, r, http.StatusUnauthorized, "valid status-report credential required")
	}
	id, secret, ok := revisionstatus.ParseBearer(r.Header.Get("Authorization"))
	if !ok {
		deny()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	db := statusDB(s.orm, ctx)
	var token revisionstatus.Credential
	now := time.Now().Unix()
	err := db.Where("id=? AND expires_at>? AND revoked_at=0", id, now).Take(&token).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !revisionstatus.Matches(secret, token.Digest) {
		deny()
		return
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "status reporting temporarily unavailable")
		return
	}
	var in statusReportInput
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	if !in.valid() {
		fail(w, r, http.StatusUnprocessableEntity, "provide valid branch and revision IDs, status, and optional repository ID and credential-free HTTPS details URL")
		return
	}
	if in.RepositoryID != "" && !strings.EqualFold(in.RepositoryID, token.RepositoryID) {
		deny()
		return
	}
	in.Branch, in.Revision = strings.ToLower(in.Branch), strings.ToLower(in.Revision)
	select {
	case statusVerificationSlots <- struct{}{}:
		defer func() { <-statusVerificationSlots }()
	default:
		w.Header().Set("Retry-After", "5")
		fail(w, r, http.StatusTooManyRequests, "native revision verification is busy; retry in a few seconds")
		return
	}
	repo, _, err := s.checkStatusScope(ctx, db, token, false)
	if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
		deny()
		return
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "status reporting temporarily unavailable")
		return
	}
	// Claim before consulting Lore, not after success. Retries of invalid
	// revisions are throttled too; the rate persists across process restarts.
	res := db.Model(&revisionstatus.Credential{}).Where("id=? AND digest=? AND expires_at>? AND revoked_at=0 AND last_attempt<=?", id, token.Digest, now, now-statusRetrySeconds).
		UpdateColumn("last_attempt", now)
	if res.Error != nil {
		fail(w, r, http.StatusServiceUnavailable, "status reporting temporarily unavailable")
		return
	}
	if res.RowsAffected != 1 {
		w.Header().Set("Retry-After", "5")
		fail(w, r, http.StatusTooManyRequests, "wait five seconds between reports per credential")
		return
	}
	valid, err := s.verifyStatusRevision(ctx, repo, token.ActorID, in.Branch, in.Revision, token.ServiceIdentityID != "")
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not verify the native branch; retry once Lore is reachable")
		return
	}
	if !valid {
		fail(w, r, http.StatusUnprocessableEntity, "revision could not be verified in the named branch’s recent first-parent history")
		return
	}
	now = time.Now().Unix()
	err = db.Transaction(func(tx *gorm.DB) error {
		current, identityName, err := s.checkStatusScope(ctx, tx, token, true)
		if err != nil {
			return err
		}
		if current.LoreRepositoryID == nil || *current.LoreRepositoryID != *repo.LoreRepositoryID ||
			current.LoreRemoteName != repo.LoreRemoteName || current.StorageID != repo.StorageID {
			return errStatusScope
		}
		var existing revisionstatus.Credential
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id=? AND repository_id=? AND digest=? AND revoked_at=0 AND expires_at>?", id, repo.ID, token.Digest, now).Take(&existing).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&revisionstatus.Report{}).Where("repository_id=? AND revision=? AND status_context<>?", repo.ID, in.Revision, token.Context).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxStatusContexts {
			return &apiError{http.StatusConflict, "too many check contexts for this revision"}
		}
		record := revisionstatus.Report{RepositoryID: repo.ID, Revision: in.Revision, Context: token.Context, State: in.State,
			Description: in.Description, TargetURL: in.TargetURL, CredentialID: id, ServiceIdentityName: identityName, UpdatedAt: now}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "repository_id"}, {Name: "revision"}, {Name: "status_context"}},
			DoUpdates: clause.AssignmentColumns([]string{"state", "description", "target_url", "credential_id", "service_identity_name", "updated_at"}),
		}).Create(&record).Error; err != nil {
			return err
		}
		return appendRepositoryAudit(tx, token.ActorID, repo.ID, "report_revision_status")
	})
	if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
		deny()
		return
	}
	if err != nil {
		statusMutationError(w, r, err, "could not record the revision status")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) verifyStatusRevision(ctx context.Context, repo *repository, actor, branch, revision string, serviceIdentity bool) (bool, error) {
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return false, errStatusScope
	}
	var token string
	if serviceIdentity {
		reader, ok := s.tokens.(branchReadTokens)
		if !ok || repo.LoreRepositoryID == nil {
			return false, errStatusScope
		}
		var release func()
		token, release, err = reader.LoreBranchReadToken(ctx, actor, repo.ID, *repo.LoreRepositoryID)
		if release != nil {
			defer release()
		}
	} else {
		token, err = s.accessToken(ctx, actor)
	}
	if err != nil || token == "" {
		return false, errStatusScope
	}
	events, err := s.runMirrorLore(ctx, dir, token, false, "--remote", "branch", "info", branch)
	if err != nil {
		return false, err
	}
	row, active := branchFromInfo(events, branch)
	if !active {
		return false, nil
	}
	tip := row.Revision
	if strings.EqualFold(tip, revision) {
		return true, nil
	}
	events, err = s.runMirrorLore(ctx, dir, token, false, "--remote", "history", "--revision", branch+"@"+tip, "--only-branch", "128")
	if err != nil {
		return false, err
	}
	return mirrorDescends(events, tip, revision), nil
}

type revisionStatusView struct {
	Context             string `gorm:"column:status_context" json:"context"`
	State               string `json:"state"`
	Description         string `json:"description"`
	TargetURL           string `json:"target_url"`
	UpdatedAt           int64  `json:"updated_at"`
	ServiceIdentityName string `json:"service_identity_name,omitempty"`
}

func (s *Server) listRevisionStatuses(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	_, repo, ok := s.workbenchRepo(w, r)
	if !ok {
		return
	}
	revision := strings.ToLower(r.URL.Query().Get("revision"))
	if !fullMergeHash(revision, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "provide an exact Lore revision")
		return
	}
	items := make([]revisionStatusView, 0)
	if err := statusDB(s.orm, r.Context()).Model(&revisionstatus.Report{}).Select("status_context", "state", "description", "target_url", "updated_at", "service_identity_name").
		Where("repository_id = ? AND revision = ?", repo.ID, revision).Order("status_context ASC").Limit(maxStatusContexts).Scan(&items).Error; err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not load revision statuses")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Revision string               `json:"revision"`
		Items    []revisionStatusView `json:"items"`
	}{revision, items})
}
