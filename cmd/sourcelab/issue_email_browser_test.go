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
	"github.com/Open-VCS/SourceLab/internal/workmail"
	"github.com/google/uuid"
)

func TestIssueEmailBrowser(t *testing.T) {
	web, script := os.Getenv("SOURCELAB_TEST_ISSUE_EMAIL_WEB"), os.Getenv("SOURCELAB_TEST_ISSUE_EMAIL_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires compiled web assets and the disposable mail browser script")
	}
	for _, width := range []string{"1440", "390"} {
		t.Run(width, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			root := t.TempDir()
			dsn := "sqlite://" + filepath.Join(root, "mail.db") + "?mode=rwc"
			db, err := store.Open(ctx, dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := store.Migrate(ctx, db); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewUnstartedServer(nil)
			origin := "http://" + server.Listener.Addr().String()
			relay := testfixture.StartSMTPRelay(t, testfixture.SMTPRelayOptions{Implicit: true})
			manager, err := instanceconfig.Open(filepath.Join(root, "sourcelab.toml"), instanceconfig.Options{
				Getenv: func(string) (string, bool) { return "", false },
				Seed: map[string]any{
					"server.public_url": origin, "smtp.email_verification_enabled": true, "smtp.email_notifications_enabled": true,
					"smtp.tls": "implicit", "smtp.address": relay.Address, "smtp.from": "forge@example.test", "smtp.ca_file": relay.CAFile,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			server.Config.Handler = applicationWithRepoOptions(lore.CLI{}, db, web, root, &serviceState{}, repoapi.Options{Root: root}, manager)
			server.Start()
			defer server.Close()
			owner := newSessionClient(t, origin).register(t, "mailowner", "mailowner@example.test", "disposable-watched-issue-password")
			reader := newSessionClient(t, origin).register(t, "mailreader", "mailreader@example.test", "disposable-watched-issue-password")
			now := time.Now().UTC().Format(time.RFC3339Nano)
			project, repo := uuid.NewString(), uuid.NewString()
			fixtures := []struct {
				sql  string
				args []any
			}{
				{"INSERT INTO projects(id,team_id,slug,name,created_at) VALUES(?,?,?,?,?)", []any{project, uuid.NewString(), "mail-project", "Mail project", now}},
				{"INSERT INTO repositories(id,project_id,storage_id,owner_id,slug,visibility,lore_remote_name,provisioning_state,created_at) VALUES(?,?,?,?,?,'private',?,'active',?)", []any{repo, project, uuid.NewString(), owner, "browser-mail-fixture", "mail-native", now}},
				{"INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at) VALUES(?,?,?,'read',?)", []any{uuid.NewString(), repo, reader, now}},
			}
			for _, seed := range fixtures {
				if _, err := db.ExecContext(ctx, seed.sql, seed.args...); err != nil {
					t.Fatal(err)
				}
			}

			// Reopen the persisted database independently only after an issue
			// receipt exists. Producer memory is not used by the cold worker.
			cold := make(chan error, 1)
			go func() {
				for ctx.Err() == nil {
					var pending int
					if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM work_email_deliveries").Scan(&pending); err != nil {
						cold <- err
						return
					}
					if pending != 0 {
						break
					}
					select {
					case <-ctx.Done():
					case <-time.After(25 * time.Millisecond):
					}
				}
				if ctx.Err() != nil {
					cold <- ctx.Err()
					return
				}
				reopened, err := store.Open(ctx, dsn)
				if err != nil {
					cold <- err
					return
				}
				defer reopened.Close()
				orm, err := store.OpenGORMFromDB(reopened)
				if err != nil {
					cold <- err
					return
				}
				ran, err := workmail.NewWorker(orm, manager).Once(ctx)
				if err == nil && !ran {
					err = fmt.Errorf("cold mail worker found no attempt")
				}
				cold <- err
			}()
			cmd := exec.CommandContext(ctx, "node", script, origin, width, repo)
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			capture := make(chan error, 1)
			go func() {
				defer stdin.Close()
				select {
				case <-ctx.Done():
					capture <- ctx.Err()
					return
				case msg := <-relay.Messages:
					if msg.To != "RCPT TO:<mailreader@example.test>" || !strings.Contains(msg.Data, "Subject: Verify your SourceLab email") {
						capture <- fmt.Errorf("unexpected verification envelope")
						return
					}
					var code string
					for _, line := range strings.Split(msg.Data, "\n") {
						if candidate := strings.TrimSpace(line); instancemail.ValidVerificationCode(candidate) {
							code = candidate
							break
						}
					}
					if code == "" {
						capture <- fmt.Errorf("missing mailbox proof")
						return
					}
					if _, err := fmt.Fprintln(stdin, code); err != nil {
						capture <- err
						return
					}
				}
				select {
				case <-ctx.Done():
					capture <- ctx.Err()
				case msg := <-relay.Messages:
					if msg.To != "RCPT TO:<mailreader@example.test>" || !strings.Contains(msg.Data, "Message-ID:") ||
						!strings.Contains(msg.Data, origin+"/dashboard/notifications") ||
						strings.Contains(msg.Data, "browser-mail-fixture") || strings.Contains(msg.Data, "Confidential title") {
						capture <- fmt.Errorf("issue notification had incorrect audience or exposed content")
						return
					}
					capture <- nil
				}
			}()
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("real issue-email browser flow: %v\n%s", err, out)
			} else {
				t.Log(string(out))
			}
			if err := <-capture; err != nil {
				t.Fatal(err)
			}
			if err := <-cold; err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM work_email_deliveries WHERE state='accepted_by_relay'").Scan(&count); err != nil || count != 1 {
				t.Fatalf("accepted receipt count=%d: %v", count, err)
			}
			select {
			case <-relay.Messages:
				t.Fatal("the mail browser flow produced an unexpected extra message")
			default:
			}
		})
	}
}
