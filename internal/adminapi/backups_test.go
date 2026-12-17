package adminapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/backup"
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

func TestBackupStatusDoesNotSubstituteAnOlderArchiveFromThePreviousDestination(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("backup-admin", "backup-admin@example.test", "operator-test-password")
	var databasePath string
	if err := e.db.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&databasePath); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, dest := range []string{"first", "second"} {
		if err := os.Mkdir(filepath.Join(root, dest), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC)
	s := backup.Schedule{
		Policy: backup.Policy{Enabled: true, Scope: backup.ScopeDatabase, Mode: backup.ModeFull,
			DailyUTC: "02:00", StorageRoot: root, Destination: "first"},
		StateFile: filepath.Join(t.TempDir(), "schedule.json"),
		CreateOptions: backup.CreateOptions{DatabaseURL: "sqlite://" + databasePath,
			SourceLabVersion: "test", LoreVersion: "test"},
	}
	e.mux = http.NewServeMux()
	Register(e.mux, e.db, func(r *http.Request) (string, error) {
		return authapi.UserID(r, e.db)
	}, Options{BackupStatus: func(context.Context) (backup.ScheduleStatus, error) { return s.Status(at) }})
	run := func(at time.Time) {
		t.Helper()
		if ran, err := s.Try(t.Context(), at, backup.ScopeDatabase); err != nil || !ran {
			t.Fatalf("backup at %s: ran=%v err=%v", at, ran, err)
		}
	}
	check := func(want backup.ArchivePresence) string {
		t.Helper()
		rec := e.request(http.MethodGet, "/api/v1/admin/backups", admin, nil)
		got := decodeJSONBody[backup.ScheduleStatus](t, rec)
		if rec.Code != http.StatusOK || got.Result != "verified" || got.ArchivePresence != want || got.Archive == "" {
			t.Fatalf("admin backup status: HTTP %d result=%q presence=%q; want %q", rec.Code, got.Result, got.ArchivePresence, want)
		}
		return got.Archive
	}
	run(at)
	name := check("matches_record")
	s.Policy.Destination = "second"
	run(at.AddDate(0, 0, 1))
	run(at) // A clock correction reuses the name in a different directory.
	if got := check("matches_record"); got != name {
		t.Fatalf("different archive name: %q vs %q", name, got)
	}
	s.Policy.Destination = "first"
	check("not_checked")
	for _, dest := range []string{"first", "second"} {
		if _, err := backup.Verify(t.Context(), filepath.Join(root, dest, name)); err != nil {
			t.Fatalf("%s archive lost: %v", dest, err)
		}
	}
}
