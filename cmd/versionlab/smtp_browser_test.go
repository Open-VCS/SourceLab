package main

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/repoapi"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/Open-VCS/VersionLab/internal/testfixture"
)

func TestSMTPBrowser(t *testing.T) {
	web := os.Getenv("VERSIONLAB_TEST_SMTP_WEB")
	script := os.Getenv("VERSIONLAB_TEST_SMTP_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires compiled VersionLab web assets and SMTP browser script")
	}
	for _, setup := range []struct{ width, theme string }{{"1440", "light"}, {"390", "dark"}} {
		t.Run(setup.theme, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			root := t.TempDir()
			db, err := store.Open(ctx, "sqlite://"+filepath.Join(root, "smtp.db")+"?mode=rwc")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := store.Migrate(ctx, db); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewUnstartedServer(nil)
			t.Setenv("VERSIONLAB_PUBLIC_URL", "http://"+server.Listener.Addr().String())
			relay := testfixture.StartSMTPRelay(t, testfixture.SMTPRelayOptions{Implicit: true})
			manager, err := instanceconfig.Open(filepath.Join(root, "versionlab.toml"), instanceconfig.Options{
				Seed: map[string]any{"smtp.tls": "implicit", "smtp.address": relay.Address, "smtp.from": "forge@example.test", "smtp.ca_file": relay.CAFile,
					"smtp.username": "browser-only-private-fixture-user", "smtp.password": "browser-only-private-fixture-password"},
			})
			if err != nil {
				t.Fatal(err)
			}
			server.Config.Handler = applicationWithRepoOptions(lore.CLI{}, db, web, root, &serviceState{}, repoapi.Options{Root: root}, manager)
			server.Start()
			defer server.Close()
			cmd := exec.CommandContext(ctx, "node", script, server.URL, setup.width, setup.theme)
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("Chromium SMTP test: %v\n%s", err, output)
			}
			t.Log(string(output))
			select {
			case got := <-relay.Messages:
				if got.To != "RCPT TO:<operator@example.test>" || !strings.Contains(got.Data, "Subject: VersionLab SMTP test") {
					t.Fatalf("unexpected message: %+v", got)
				}
			default:
				t.Fatal("SMTP relay did not receive a message")
			}
			select {
			case extra := <-relay.Messages:
				t.Fatalf("received unconfirmed duplicate: %+v", extra)
			default:
			}
		})
	}
}
