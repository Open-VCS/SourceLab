package main

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/repoapi"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestAnnouncementsBrowser(t *testing.T) {
	web := os.Getenv("VERSIONLAB_TEST_ANNOUNCEMENTS_WEB")
	script := os.Getenv("VERSIONLAB_TEST_ANNOUNCEMENTS_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires built VersionLab web assets and the announcements browser script")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Second)
	defer cancel()
	root := t.TempDir()
	db, err := store.Open(ctx, "sqlite://"+filepath.Join(root, "announcements.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	origin := "http://" + server.Listener.Addr().String()
	t.Setenv("VERSIONLAB_PUBLIC_URL", origin)
	manager, err := instanceconfig.Open(filepath.Join(root, "versionlab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = applicationWithRepoOptions(lore.CLI{}, db, web, root, nil, repoapi.Options{Root: root}, manager)
	server.Start()
	defer server.Close()
	output, err := exec.CommandContext(ctx, "node", script, server.URL).CombinedOutput()
	if err != nil {
		t.Fatalf("Chromium announcements test: %v\n%s", err, output)
	}
	t.Log(string(output))
}
