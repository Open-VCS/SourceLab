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

func TestRegistrationInvitesBrowser(t *testing.T) {
	web := os.Getenv("VERSIONLAB_TEST_REGISTRATION_INVITES_WEB")
	script := os.Getenv("VERSIONLAB_TEST_REGISTRATION_INVITES_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires compiled assets and the invitations browser script")
	}
	for _, setup := range []struct{ width, theme string }{{"1440", "light"}, {"390", "dark"}} {
		t.Run(setup.theme, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			root := t.TempDir()
			db, err := store.Open(ctx, "sqlite://"+filepath.Join(root, "invitations.db")+"?mode=rwc")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := store.Migrate(ctx, db); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewUnstartedServer(nil)
			t.Setenv("VERSIONLAB_PUBLIC_URL", "http://"+server.Listener.Addr().String())
			manager, err := instanceconfig.Open(filepath.Join(root, "versionlab.toml"), instanceconfig.Options{})
			if err != nil {
				t.Fatal(err)
			}
			server.Config.Handler = applicationWithRepoOptions(lore.CLI{}, db, web, root, &serviceState{}, repoapi.Options{Root: root}, manager)
			server.Start()
			defer server.Close()
			output, err := exec.CommandContext(ctx, "node", script, server.URL, setup.width, setup.theme).CombinedOutput()
			if err != nil {
				t.Fatalf("Chromium invitation test: %v\n%s", err, output)
			}
			t.Log(string(output))
		})
	}
}
