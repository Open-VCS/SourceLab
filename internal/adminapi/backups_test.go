package adminapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/authapi"
	"github.com/Open-VCS/VersionLab/internal/backup"
)

func TestBackupStatusRequiresAdministratorAndHidesInternalErrors(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("backup-admin", "backup-admin@example.test", "operator-test-password")
	viewer := e.register("backup-viewer", "backup-viewer@example.test", "viewer-test-password")
	e.mux = http.NewServeMux()
	fail := false
	Register(e.mux, e.db, func(r *http.Request) (string, error) {
		return authapi.UserID(r, e.db)
	}, Options{BackupStatus: func(context.Context) (backup.ScheduleStatus, error) {
		if fail {
			return backup.ScheduleStatus{}, errors.New("private DB password and secret filesystem path")
		}
		return backup.ScheduleStatus{Enabled: true, Scope: backup.ScopeDatabase, Mode: backup.ModeIncremental, Runner: "online", Result: "verified", Archive: "fake-test-backup"}, nil
	}})
	const route = "/api/v1/admin/backups"
	assertError(t, e.request(http.MethodGet, route, testClient{}, nil), http.StatusUnauthorized, "")
	assertError(t, e.request(http.MethodGet, route, viewer, nil), http.StatusForbidden, "")
	rec := e.request(http.MethodGet, route, admin, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("admin backup status: %d %s", rec.Code, rec.Body)
	}
	got := decodeJSONBody[backup.ScheduleStatus](t, rec)
	if !got.Enabled || got.Mode != backup.ModeIncremental || got.Scope != backup.ScopeDatabase || got.Archive != "fake-test-backup" {
		t.Fatalf("incorrect status: %+v", got)
	}
	fail = true
	rec = e.request(http.MethodGet, route, admin, nil)
	assertError(t, rec, http.StatusServiceUnavailable, "backup status unavailable")
	if strings.Contains(rec.Body.String(), "password") || strings.Contains(rec.Body.String(), "filesystem") {
		t.Fatalf("revealed internal error: %s", rec.Body)
	}
}
