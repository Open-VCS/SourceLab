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

func TestIndependentDatabaseBackupStatusRequiresAdminAndHasSeparateProvider(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("db-backup-admin", "db-backup-admin@example.test", "operator-test-password")
	viewer := e.register("db-backup-viewer", "db-backup-viewer@example.test", "viewer-test-password")
	e.mux = http.NewServeMux()
	fail := false
	Register(e.mux, e.db, func(r *http.Request) (string, error) {
		return authapi.UserID(r, e.db)
	}, Options{
		BackupStatus: func(context.Context) (backup.ScheduleStatus, error) {
			return backup.ScheduleStatus{Enabled: false, Scope: backup.ScopeFull}, nil
		},
		DatabaseBackupStatus: func(context.Context) (backup.ScheduleStatus, error) {
			if fail {
				return backup.ScheduleStatus{}, errors.New("credential with abs path /absolute/private/container")
			}
			return backup.ScheduleStatus{Enabled: true, Scope: backup.ScopeDatabase, Mode: backup.ModeFull,
				Runner: "online", Result: "verified", Archive: "versionlab-sql-database-fixture.tar.gz"}, nil
		},
	})
	const route = "/api/v1/admin/backups/database"
	assertError(t, e.request(http.MethodGet, route, testClient{}, nil), http.StatusUnauthorized, "")
	assertError(t, e.request(http.MethodGet, route, viewer, nil), http.StatusForbidden, "")
	rec := e.request(http.MethodGet, route, admin, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("admin database backup status: %d %s", rec.Code, rec.Body)
	}
	status := decodeJSONBody[backup.ScheduleStatus](t, rec)
	if !status.Enabled || status.Scope != backup.ScopeDatabase || status.Result != "verified" {
		t.Fatalf("wrong schedule: %+v", status)
	}
	legacy := decodeJSONBody[backup.ScheduleStatus](t, e.request(http.MethodGet, "/api/v1/admin/backups", admin, nil))
	if legacy.Enabled || legacy.Scope != backup.ScopeFull {
		t.Fatalf("legacy schedule changed: %+v", legacy)
	}
	fail = true
	rec = e.request(http.MethodGet, route, admin, nil)
	assertError(t, rec, http.StatusServiceUnavailable, "backup status unavailable")
	if strings.Contains(rec.Body.String(), "credential") || strings.Contains(rec.Body.String(), "absolute") {
		t.Fatalf("disclosed the internal error: %s", rec.Body)
	}
}
