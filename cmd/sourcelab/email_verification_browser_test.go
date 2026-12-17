package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/instancemail"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/testfixture"
)

func TestEmailVerificationBrowser(t *testing.T) {
	web := os.Getenv("SOURCELAB_TEST_EMAIL_VERIFICATION_WEB")
	script := os.Getenv("SOURCELAB_TEST_EMAIL_VERIFICATION_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires compiled SourceLab web assets and mailbox verification browser script")
	}
	for _, device := range []struct{ width, theme string }{{"1440", "light"}, {"390", "dark"}} {
		t.Run(device.theme, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			root := t.TempDir()
			db, err := store.Open(ctx, "sqlite://"+filepath.Join(root, "verification.db")+"?mode=rwc")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := store.Migrate(ctx, db); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewUnstartedServer(nil)
			origin := "http://" + server.Listener.Addr().String()
			t.Setenv("SOURCELAB_PUBLIC_URL", origin)
			relay := testfixture.StartSMTPRelay(t, testfixture.SMTPRelayOptions{Implicit: true})
			manager, err := instanceconfig.Open(filepath.Join(root, "sourcelab.toml"), instanceconfig.Options{
				// A real deployment SMTP environment must never enter this fixture.
				Getenv: func(string) (string, bool) { return "", false },
				Seed: map[string]any{
					"server.public_url": origin, "smtp.email_verification_enabled": true, "smtp.tls": "implicit", "smtp.address": relay.Address,
					"smtp.from": "forge@example.test", "smtp.ca_file": relay.CAFile,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			server.Config.Handler = applicationWithRepoOptions(lore.CLI{}, db, web, root, &serviceState{}, repoapi.Options{Root: root}, manager)
			server.Start()
			defer server.Close()
			cmd := exec.CommandContext(ctx, "node", script, server.URL, device.width, device.theme)
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			relayResult := make(chan error, 1)
			go func() {
				defer stdin.Close()
				select {
				case <-ctx.Done():
					relayResult <- ctx.Err()
				case msg := <-relay.Messages:
					if msg.To != "RCPT TO:<member@example.test>" || !strings.Contains(msg.Data, "Subject: Verify your SourceLab email") {
						relayResult <- fmt.Errorf("unexpected verification envelope")
						return
					}
					for _, line := range strings.Split(msg.Data, "\n") {
						if code := strings.TrimSpace(line); instancemail.ValidVerificationCode(code) {
							_, err := fmt.Fprintln(stdin, code)
							relayResult <- err
							return
						}
					}
					relayResult <- fmt.Errorf("relay did not receive a verification code")
				}
			}()
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("Chromium mailbox verification: %v\n%s", err, output)
			}
			if err := <-relayResult; err != nil {
				t.Fatal(err)
			}
			t.Log(string(output))
			select {
			case <-relay.Messages:
				t.Fatal("the browser flow sent a duplicate or unsolicited verification message")
			default:
			}
		})
	}
}
