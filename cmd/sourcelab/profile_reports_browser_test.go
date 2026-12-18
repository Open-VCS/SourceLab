package main

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestProfileReportsBrowser(t *testing.T) {
	web := os.Getenv("SOURCELAB_TEST_ABUSE_REPORTS_WEB")
	script := os.Getenv("SOURCELAB_TEST_ABUSE_REPORTS_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires compiled SourceLab web assets and the abuse reports browser script")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	root := t.TempDir()
	db, err := store.Open(ctx, "sqlite://"+filepath.Join(root, "abuse-reports.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	// Represents a pre-existing decision whose reviewing account is no longer
	// available. It must remain listed without attributing it to the reporter.
	_, err = db.ExecContext(ctx, `INSERT INTO repository_reports
		(id, repository_id, repository_path, reporter_id, category, reason, status, created_at, resolved_at)
		VALUES (?, ?, ?, ?, 'other', 'Previously reviewed report', 'resolved', ?, ?)`,
		"80c08cf7-4a48-44cb-82de-6798c9045052", "3004b432-d3b7-49ae-bc26-6c20130f30ed",
		"example/historical", "901c4bdc-204d-49b3-ab39-56b2504739e1", "2025-01-01T00:00:00Z", "2025-01-02T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	origin := "http://" + server.Listener.Addr().String()
	t.Setenv("SOURCELAB_PUBLIC_URL", origin)
	manager, err := instanceconfig.Open(filepath.Join(root, "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = applicationWithRepoOptions(lore.CLI{}, db, web, root, &serviceState{}, repoapi.Options{Root: root}, manager)
	server.Start()
	defer server.Close()
	cmd := exec.CommandContext(ctx, "node", script, server.URL)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Chromium profile reports test: %v\n%s", err, output)
	}
	t.Log(string(output))
}
