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

func TestMarkdownEmbedsBrowser(t *testing.T) {
	web, script := os.Getenv("VERSIONLAB_TEST_MARKDOWN_EMBEDS_WEB"), os.Getenv("VERSIONLAB_TEST_MARKDOWN_EMBEDS_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires built VersionLab assets and Markdown embeds browser script")
	}
	for _, variant := range []string{"desktop", "mobile"} {
		t.Run(variant, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			root := t.TempDir()
			db, err := store.Open(ctx, "sqlite://"+filepath.Join(root, "versionlab.db")+"?mode=rwc")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := store.Migrate(ctx, db); err != nil {
				t.Fatal(err)
			}
			s := httptest.NewUnstartedServer(nil)
			defer s.Close()
			origin := "http://" + s.Listener.Addr().String()
			manager, err := instanceconfig.Open(filepath.Join(root, "versionlab.toml"), instanceconfig.Options{Seed: map[string]any{
				"server.public_url": origin,
			}})
			if err != nil {
				t.Fatal(err)
			}
			s.Config.Handler = applicationWithRepoOptions(lore.CLI{}, db, web, root, &serviceState{}, repoapi.Options{Root: root}, manager)
			s.Start()
			cmd := exec.CommandContext(ctx, "node", script, origin, variant)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("Chromium Markdown embeds: %v\n%s", err, output)
			}
			t.Log(string(output))
		})
	}
}
