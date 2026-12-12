package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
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

func TestPasskeysBrowser(t *testing.T) {
	web, script := os.Getenv("VERSIONLAB_TEST_PASSKEYS_WEB"), os.Getenv("VERSIONLAB_TEST_PASSKEYS_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires compiled VersionLab web assets and Chromium browser script")
	}
	for _, v := range []struct{ width, theme string }{{"1440", "light"}, {"390", "dark"}} {
		t.Run(v.theme, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			root := t.TempDir()
			db, e := store.Open(ctx, "sqlite://"+filepath.Join(root, "source.db")+"?mode=rwc")
			if e != nil {
				t.Fatal(e)
			}
			defer db.Close()
			if e = store.Migrate(ctx, db); e != nil {
				t.Fatal(e)
			}
			server := httptest.NewUnstartedServer(nil)
			defer server.Close()
			origin := fmt.Sprintf("http://localhost:%d", server.Listener.Addr().(*net.TCPAddr).Port)
			var key [32]byte
			if _, e := rand.Read(key[:]); e != nil {
				t.Fatal(e)
			}
			manager, e := instanceconfig.Open(filepath.Join(root, "versionlab.toml"), instanceconfig.Options{Seed: map[string]any{
				"security.totp_encryption_key":          hex.EncodeToString(key[:]),
				"server.public_url":                     origin,
				"authentication.require_authentication": true,
				instanceconfig.WebPasskeysEnabledKey:    true,
			}})
			if e != nil {
				t.Fatal(e)
			}
			server.Config.Handler = applicationWithRepoOptions(lore.CLI{}, db, web, root, &serviceState{}, repoapi.Options{Root: root}, manager)
			server.Start()
			output, e := exec.CommandContext(ctx, "node", script, origin, v.width, v.theme).CombinedOutput()
			if e != nil {
				t.Fatalf("Browser passkeys test: %v\n%s", e, output)
			}
			t.Log(string(output))
		})
	}
}
