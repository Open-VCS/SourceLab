// Package adminapi implements the instance administration surface.
//
// Routes:
//
//	GET    /api/v1/instance (public display metadata)
//	GET    /api/v1/admin/configuration
//	PATCH  /api/v1/admin/configuration
//
//	GET    /api/v1/admin/settings
//	PATCH  /api/v1/admin/settings
//	GET    /api/v1/admin/users
//	POST   /api/v1/admin/users
//	PATCH  /api/v1/admin/users/{user_id}
//	DELETE /api/v1/admin/users/{user_id}
//	GET    /api/v1/admin/stats
//
// Every handler resolves the session through the shared authentication seam
// (which also enforces CSRF and Origin for unsafe methods) and then requires
// the account to be a non-suspended administrator in the database. The UI is
// never the authority.
package adminapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/backup"
	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

// LoreStatus is the Lore health snapshot included in admin statistics. String
// fields keep the DTO independent of the Lore package.
type LoreStatus struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Message string `json:"message"`
}

// Options configures the admin surface. LoreStatus is optional; when nil the
// stats endpoint reports Lore as not configured.
type Options struct {
	ReauthenticateAdmin  authapi.AdminDestructiveProof
	Configuration        *instanceconfig.Manager
	Version              string
	LoreStatus           func(context.Context) LoreStatus
	BackupStatus         func(context.Context) (backup.ScheduleStatus, error)
	DatabaseBackupStatus func(context.Context) (backup.ScheduleStatus, error)
}

type server struct {
	orm      *gorm.DB
	dialect  store.Dialect
	userID   func(*http.Request) (string, error)
	opts     Options
	now      func() time.Time
	branding iconCache
}

// Register mounts the instance administration routes on mux.
func Register(
	mux *http.ServeMux,
	db *sql.DB,
	userID func(*http.Request) (string, error),
	opts Options,
) {
	if db == nil {
		panic("adminapi: nil database handle")
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		panic(fmt.Errorf("adminapi: initialize gorm store: %w", err))
	}
	dialect, _ := store.DialectOf(db)
	s := &server{
		orm:     orm,
		dialect: dialect,
		userID:  userID,
		opts:    opts,
		now:     func() time.Time { return time.Now().UTC() },
	}
	s.routes(mux)
}

func (s *server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/instance", s.getPublicInstance)
	mux.HandleFunc("GET /api/v1/instance/icon", s.getInstanceIcon)
	mux.HandleFunc("GET /manifest.webmanifest", s.getInstanceManifest)
	mux.HandleFunc("GET /api/v1/admin/configuration", s.getConfiguration)
	mux.HandleFunc("PATCH /api/v1/admin/configuration", s.updateConfiguration)
	mux.HandleFunc("GET /api/v1/admin/settings", s.getSettings)
	mux.HandleFunc("GET /api/v1/admin/backups", s.getBackupStatus)
	mux.HandleFunc("GET /api/v1/admin/backups/database", s.getDatabaseBackupStatus)
	mux.HandleFunc("PATCH /api/v1/admin/settings", s.updateSettings)
	mux.HandleFunc("GET /api/v1/admin/users", s.listUsers)
	mux.HandleFunc("POST /api/v1/admin/users", s.createUser)
	mux.HandleFunc("PATCH /api/v1/admin/users/{user_id}", s.updateUser)
	mux.HandleFunc("PATCH /api/v1/admin/users/{user_id}/display-name", s.updateUserDisplayName)
	mux.HandleFunc("DELETE /api/v1/admin/users/{user_id}", s.deleteUser)
	mux.HandleFunc("GET /api/v1/admin/stats", s.getStats)
	mux.HandleFunc("GET /api/v1/admin/repository-reports", s.listRepositoryReports)
	mux.HandleFunc("PATCH /api/v1/admin/repository-reports/{report_id}", s.resolveRepositoryReport)
	s.registerPreviewCatalog(mux)
	s.registerInstanceTeams(mux)
}

// requireAdmin resolves the caller and enforces database-backed administrator
// authority. Authentication failures keep their original status; an
// authenticated non-administrator receives 403.
func (s *server) requireAdmin(w http.ResponseWriter, r *http.Request) (string, bool) {
	if s.userID == nil {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return "", false
	}
	callerID, err := s.userID(r)
	if err != nil {
		authapi.WriteError(w, err)
		return "", false
	}
	if callerID == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return "", false
	}

	var account adminUserRow
	err = s.orm.WithContext(r.Context()).
		Select("id, is_admin, suspended").
		Where("id = ?", callerID).
		Take(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return "", false
	}
	if err != nil {
		writeInternal(w, err)
		return "", false
	}
	if !account.IsAdmin || account.Suspended {
		writeError(w, http.StatusForbidden, "administrator access required")
		return "", false
	}
	return callerID, true
}

type settingsResponse struct {
	InstanceName                string `json:"instance_name"`
	AllowPublicRegistration     bool   `json:"allow_public_registration"`
	RequireAuthentication       bool   `json:"require_authentication"`
	DefaultRepositoryVisibility string `json:"default_repository_visibility"`
}

func settingsResponseFrom(settings instance.Settings) settingsResponse {
	return settingsResponse{
		InstanceName:                settings.InstanceName,
		AllowPublicRegistration:     settings.AllowPublicRegistration,
		RequireAuthentication:       settings.RequireAuthentication,
		DefaultRepositoryVisibility: settings.DefaultRepositoryVisibility,
	}
}

type updateSettingsRequest struct {
	InstanceName                *string `json:"instance_name"`
	AllowPublicRegistration     *bool   `json:"allow_public_registration"`
	RequireAuthentication       *bool   `json:"require_authentication"`
	DefaultRepositoryVisibility *string `json:"default_repository_visibility"`
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	settings, err := instance.Policy(r.Context(), s.orm, s.opts.Configuration)
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settingsResponseFrom(settings))
}

func (s *server) updateSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actorID, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var body updateSettingsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if manager := s.opts.Configuration; manager != nil {
		if body.InstanceName != nil {
			name := strings.TrimSpace(*body.InstanceName)
			body.InstanceName = &name
		}
		if _, err := manager.Update(manager.Snapshot().Revision, body.configurationChanges()); err != nil {
			writeConfigurationError(w, err)
			return
		}
		settings, err := instance.Policy(r.Context(), s.orm, manager)
		if err != nil {
			writeInternal(w, err)
			return
		}
		log.Printf("sourcelab: instance_admin_audit actor=%s action=update_settings", actorID)
		writeJSON(w, http.StatusOK, settingsResponseFrom(settings))
		return
	}

	settings, err := instance.Policy(r.Context(), s.orm, s.opts.Configuration)
	if err != nil {
		writeInternal(w, err)
		return
	}
	if body.InstanceName != nil {
		settings.InstanceName = *body.InstanceName
	}
	if body.AllowPublicRegistration != nil {
		settings.AllowPublicRegistration = *body.AllowPublicRegistration
	}
	if body.RequireAuthentication != nil {
		settings.RequireAuthentication = *body.RequireAuthentication
	}
	if body.DefaultRepositoryVisibility != nil {
		settings.DefaultRepositoryVisibility = *body.DefaultRepositoryVisibility
	}
	settings, err = settings.Normalize()
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err := instance.SaveSettings(r.Context(), s.orm, settings); err != nil {
		writeInternal(w, err)
		return
	}

	log.Printf(
		"sourcelab: instance_admin_audit actor=%s action=update_settings registration=%t authentication_required=%t visibility=%s",
		actorID,
		settings.AllowPublicRegistration,
		settings.RequireAuthentication,
		settings.DefaultRepositoryVisibility,
	)
	writeJSON(w, http.StatusOK, settingsResponseFrom(settings))
}

type adminUserResponse struct {
	ID                   string `json:"id"`
	Username             string `json:"username"`
	DisplayName          string `json:"display_name"`
	Email                string `json:"email"`
	IsAdmin              bool   `json:"is_admin"`
	Suspended            bool   `json:"suspended"`
	OwnedRepositoryCount int64  `json:"owned_repository_count"`
	CreatedAt            string `json:"created_at"`
}

func (u adminUserRow) response() adminUserResponse {
	return adminUserResponse{
		ID:                   u.ID,
		Username:             u.Username,
		DisplayName:          u.DisplayName,
		Email:                u.Email,
		IsAdmin:              u.IsAdmin,
		Suspended:            u.Suspended,
		OwnedRepositoryCount: u.OwnedRepositoryCount,
		CreatedAt:            u.CreatedAt,
	}
}

type userListResponse struct {
	Users   []adminUserResponse `json:"users"`
	Total   int64               `json:"total"`
	Page    int                 `json:"page"`
	PerPage int                 `json:"per_page"`
}

type createUserRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
	IsAdmin  bool   `json:"is_admin"`
}

type updateUserRequest struct {
	IsAdmin   *bool `json:"is_admin"`
	Suspended *bool `json:"suspended"`
}

func (s *server) listUsers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}

	page := positiveInt(r.URL.Query().Get("page"), 1)
	perPage := positiveInt(r.URL.Query().Get("per_page"), 50)
	if perPage > 200 {
		perPage = 200
	}
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if len(query) > 100 {
		query = query[:100]
	}

	where := "1 = 1"
	var args []any
	if query != "" {
		pattern := "%" + strings.ToLower(query) + "%"
		where = "LOWER(username) LIKE ? OR LOWER(email) LIKE ?"
		args = []any{pattern, pattern}
	}

	var total int64
	if err := s.orm.WithContext(r.Context()).
		Model(&adminUserRow{}).
		Where(where, args...).
		Count(&total).Error; err != nil {
		writeInternal(w, err)
		return
	}

	var rows []adminUserRow
	err := s.orm.WithContext(r.Context()).
		Model(&adminUserRow{}).
		Select(userColumns).
		Where(where, args...).
		Order("created_at ASC").
		Order("id ASC").
		Limit(perPage).
		Offset((page - 1) * perPage).
		Find(&rows).Error
	if err != nil {
		writeInternal(w, err)
		return
	}

	users := make([]adminUserResponse, 0, len(rows))
	for _, row := range rows {
		users = append(users, row.response())
	}
	writeJSON(w, http.StatusOK, userListResponse{
		Users:   users,
		Total:   total,
		Page:    page,
		PerPage: perPage,
	})
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actorID, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var body createUserRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	body.Email = strings.TrimSpace(body.Email)
	if body.Username == "" || body.Email == "" || body.Password == "" {
		writeError(w, http.StatusUnprocessableEntity, "username, email, and password are required")
		return
	}
	if len(body.Username) > 255 || len(body.Email) > 255 {
		writeError(w, http.StatusUnprocessableEntity, "username and email must be at most 255 characters")
		return
	}

	hash, err := authapi.HashPassword(body.Password)
	if err != nil {
		writeInternal(w, err)
		return
	}
	user, err := s.insertUser(r.Context(), actorID, body.Username, body.Email, hash, body.IsAdmin)
	if err != nil {
		if errors.Is(err, errUserExists) {
			writeError(w, http.StatusConflict, "user already exists")
			return
		}
		s.writeUserError(w, err)
		return
	}

	log.Printf(
		"sourcelab: instance_admin_audit actor=%s action=create_user target=%s is_admin=%t",
		actorID, user.ID, user.IsAdmin,
	)
	created, err := s.findUser(r.Context(), user.ID)
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created.response())
}

func (s *server) updateUser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actorID, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	targetID := r.PathValue("user_id")
	if !isUUID(targetID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid user ID")
		return
	}
	var body updateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if body.IsAdmin == nil && body.Suspended == nil {
		writeError(w, http.StatusUnprocessableEntity, "no fields to update")
		return
	}

	if err := s.patchUser(r.Context(), actorID, targetID, body.IsAdmin, body.Suspended); err != nil {
		s.writeUserError(w, err)
		return
	}
	updated, err := s.findUser(r.Context(), targetID)
	if err != nil {
		writeInternal(w, err)
		return
	}

	log.Printf(
		"sourcelab: instance_admin_audit actor=%s action=update_user target=%s is_admin=%t suspended=%t",
		actorID, targetID, updated.IsAdmin, updated.Suspended,
	)
	writeJSON(w, http.StatusOK, updated.response())
}

func (s *server) deleteUser(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actorID, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	targetID := r.PathValue("user_id")
	if !isUUID(targetID) {
		writeError(w, http.StatusUnprocessableEntity, "invalid user ID")
		return
	}
	if targetID == actorID {
		writeError(w, http.StatusConflict, "you cannot delete your own account")
		return
	}
	var proof struct {
		Username string `json:"confirmation"`
		Password string `json:"current_password"`
		Code     string `json:"code"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if err := d.Decode(&proof); err != nil || !errors.Is(d.Decode(new(any)), io.EOF) {
		writeError(w, http.StatusBadRequest, "expected account deletion confirmation and administrator credentials")
		return
	}
	if proof.Username == "" || proof.Password == "" {
		writeError(w, http.StatusUnprocessableEntity, "type the username and enter your administrator password")
		return
	}
	if s.opts.ReauthenticateAdmin == nil {
		writeError(w, http.StatusServiceUnavailable, "administrator reauthentication is unavailable")
		return
	}
	var operationErr error
	ok, err := s.opts.ReauthenticateAdmin(w, r, actorID, proof.Password, proof.Code, func(tx *gorm.DB) error {
		operationErr = s.removeUserLocked(tx, targetID, proof.Username)
		return operationErr
	})
	proof.Password, proof.Code = "", ""
	switch {
	case operationErr != nil:
		s.writeUserError(w, operationErr)
		return
	case err != nil:
		authapi.WriteAdminProofError(w, err)
		return
	case !ok:
		return
	}

	log.Printf("sourcelab: instance_admin_audit actor=%s action=delete_user target=%s", actorID, targetID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) getStats(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}

	counts := make(map[string]int64)
	queries := []struct {
		name  string
		where string
		args  []any
	}{
		{name: "users"},
		{name: "admins", where: "is_admin = ?", args: []any{true}},
		{name: "suspended_users", where: "suspended = ?", args: []any{true}},
		{name: "repositories"},
		{name: "issues"},
		{name: "pull_requests"},
	}
	for _, query := range queries {
		var n int64
		q := s.orm.WithContext(r.Context()).Table(tableForCount(query.name))
		if query.where != "" {
			q = q.Where(query.where, query.args...)
		}
		if err := q.Count(&n).Error; err != nil {
			writeInternal(w, err)
			return
		}
		counts[query.name] = n
	}

	backend := "unknown"
	if s.dialect != "" {
		backend = s.dialect.String()
	}
	lore := LoreStatus{Status: "not_configured", Message: "Lore integration is not configured"}
	if s.opts.LoreStatus != nil {
		lore = s.opts.LoreStatus(r.Context())
	}

	writeJSON(w, http.StatusOK, statsResponse{
		Version:        s.opts.Version,
		Users:          counts["users"],
		Admins:         counts["admins"],
		SuspendedUsers: counts["suspended_users"],
		Repositories:   counts["repositories"],
		Issues:         counts["issues"],
		PullRequests:   counts["pull_requests"],
		Database:       databaseStats{Backend: backend},
		Lore:           lore,
	})
}

// tableForCount maps a statistics bucket to its physical table. The values are
// fixed strings, never user input.
func tableForCount(name string) string {
	switch name {
	case "users", "admins", "suspended_users":
		return "users"
	case "pull_requests":
		return "pull_requests"
	default:
		return name
	}
}

func positiveInt(value string, fallback int) int {
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 1 {
		return fallback
	}
	return parsed
}

func isUUID(value string) bool {
	parts := strings.Split(value, "-")
	if len(parts) != 5 {
		return false
	}
	for i, part := range parts {
		want := 4
		switch i {
		case 0:
			want = 8
		case 4:
			want = 12
		}
		if len(part) != want {
			return false
		}
		for _, char := range part {
			if !strings.ContainsRune("0123456789abcdefABCDEF", char) {
				return false
			}
		}
	}
	return true
}

type databaseStats struct {
	Backend string `json:"backend"`
}

type statsResponse struct {
	Version        string        `json:"version"`
	Users          int64         `json:"users"`
	Admins         int64         `json:"admins"`
	SuspendedUsers int64         `json:"suspended_users"`
	Repositories   int64         `json:"repositories"`
	Issues         int64         `json:"issues"`
	PullRequests   int64         `json:"pull_requests"`
	Database       databaseStats `json:"database"`
	Lore           LoreStatus    `json:"lore"`
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func writeInternal(w http.ResponseWriter, err error) {
	// Keep database details out of responses; operators get the server log.
	log.Printf("sourcelab: adminapi internal error: %v", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func (s *server) getBackupStatus(w http.ResponseWriter, r *http.Request) {
	s.serveBackupStatus(w, r, s.opts.BackupStatus)
}

func (s *server) getDatabaseBackupStatus(w http.ResponseWriter, r *http.Request) {
	s.serveBackupStatus(w, r, s.opts.DatabaseBackupStatus)
}

func (s *server) serveBackupStatus(w http.ResponseWriter, r *http.Request, read func(context.Context) (backup.ScheduleStatus, error)) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	if read == nil {
		writeError(w, http.StatusServiceUnavailable, "backup status unavailable")
		return
	}
	status, err := read(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "backup status unavailable")
		return
	}
	writeJSON(w, http.StatusOK, status)
}
