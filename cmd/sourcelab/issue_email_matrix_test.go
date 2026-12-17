package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/testfixture"
	"github.com/Open-VCS/SourceLab/internal/workmail"
	"github.com/google/uuid"
)

// Reuses TestDatabaseMatrix's fresh local database and authenticated accounts,
// and the production HTTP and worker paths against an actual disposable TLS relay.
func databaseMatrixIssueEmail(t *testing.T, ctx context.Context, db *sql.DB, dbURL, repository, owner, reader string, ownerCookies, readerCookies []*http.Cookie) {
	t.Helper()
	const origin = "http://localhost:8080"
	const mailbox = "matrix-member@example.test"
	collaborator := uuid.NewString()
	defer func() {
		for _, q := range []struct {
			statement string
			params    []any
		}{
			{"DELETE FROM work_email_deliveries WHERE repository_id=? AND user_id=?", []any{repository, reader}},
			{"DELETE FROM work_email_pacing WHERE scope IN (?, 'instance')", []any{reader}},
			{"DELETE FROM work_email_preferences WHERE user_id=?", []any{reader}},
			{"DELETE FROM repository_watches WHERE repository_id=? AND user_id=?", []any{repository, reader}},
			{"DELETE FROM account_email_verifications WHERE user_id=?", []any{reader}},
			{"DELETE FROM repository_collaborators WHERE id=?", []any{collaborator}},
		} {
			if _, err := db.ExecContext(ctx, q.statement, q.params...); err != nil {
				t.Error(err)
			}
		}
	}()
	now := time.Now().UTC()
	if _, err := db.ExecContext(ctx, "INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,'read',?)",
		collaborator, repository, reader, now.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := orm.WithContext(ctx).Create(&store.AccountEmailVerification{
		UserID: reader, Generation: 1, AddressDigest: store.EmailVerificationAddressDigest(mailbox), VerifiedUnix: now.Unix(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []struct {
		name   string
		revoke bool
		state  string
	}{
		{"accepted", false, "accepted_by_relay"}, {"revoked during SMTP", true, "cancelled"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			if _, err := db.ExecContext(ctx, "UPDATE work_email_pacing SET next_unix=0 WHERE scope IN (?, 'instance')", reader); err != nil {
				t.Fatal(err)
			}
			changed := make(chan error, 1)
			relay := testfixture.StartSMTPRelay(t, testfixture.SMTPRelayOptions{STARTTLS: true, BeforeData: func() {
				if scenario.revoke {
					_, err := db.ExecContext(ctx, "DELETE FROM repository_collaborators WHERE id=?", collaborator)
					changed <- err
				}
			}})
			root := t.TempDir()
			manager, err := instanceconfig.Open(filepath.Join(root, "sourcelab.toml"), instanceconfig.Options{
				Getenv: func(string) (string, bool) { return "", false },
				Seed: map[string]any{"server.public_url": origin, "smtp.email_notifications_enabled": true,
					"smtp.address": relay.Address, "smtp.from": "forge@example.test", "smtp.ca_file": relay.CAFile},
			})
			if err != nil {
				t.Fatal(err)
			}
			handler := applicationWithRepoOptions(lore.CLI{}, db, "", root, &serviceState{}, repoapi.Options{Root: root}, manager)
			request := func(method, path, data string, cookies []*http.Cookie, want int) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, path, strings.NewReader(data))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("Origin", origin)
				for _, cookie := range cookies {
					r.AddCookie(cookie)
					if cookie.Name == "sourcelab_csrf" {
						r.Header.Set("X-CSRF-Token", cookie.Value)
					}
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body.String())
				}
				return w
			}
			base := "/api/v1/repos/" + repository
			request(http.MethodPut, base+"/watch", "{}", readerCookies, http.StatusOK)
			request(http.MethodPut, "/api/v1/user/work/email-notification-preferences/issue-opened", `{"enabled":true}`, readerCookies, http.StatusOK)
			created := request(http.MethodPost, base+"/issues", `{"title":"Private delivery matrix fixture", "body":"Not sent by email"}`, ownerCookies, http.StatusCreated)
			var issue struct{ ID string }
			if err := json.Unmarshal(created.Body.Bytes(), &issue); err != nil || issue.ID == "" {
				t.Fatalf("issue receipt: %v", err)
			}
			defer func() {
				if _, err := db.ExecContext(ctx, "DELETE FROM issues WHERE id=? AND author_id=?", issue.ID, owner); err != nil {
					t.Error(err)
				}
			}()
			var queued string
			if err := db.QueryRowContext(ctx, "SELECT state FROM work_email_deliveries WHERE event_id=? AND user_id=?", issue.ID, reader).Scan(&queued); err != nil || queued != "queued" {
				t.Fatalf("initial receipt = %q: %v", queued, err)
			}
			cold, err := store.Open(ctx, dbURL)
			if err != nil {
				t.Fatal(err)
			}
			defer cold.Close()
			workerDB, err := store.OpenGORMFromDB(cold)
			if err != nil {
				t.Fatal(err)
			}
			ran, err := workmail.NewWorker(workerDB, manager).Once(ctx)
			if err != nil || !ran {
				t.Fatalf("worker ran=%v: %v", ran, err)
			}
			var state string
			if err := db.QueryRowContext(ctx, "SELECT state FROM work_email_deliveries WHERE event_id=? AND user_id=?", issue.ID, reader).Scan(&state); err != nil || state != scenario.state {
				t.Fatalf("final receipt = %q, want %q: %v", state, scenario.state, err)
			}
			if scenario.revoke {
				select {
				case err := <-changed:
					if err != nil {
						t.Fatal(err)
					}
				default:
					t.Fatal("mail did not reach the live permission assertion")
				}
				select {
				case <-relay.Messages:
					t.Fatal("lost repository access sent a complete message")
				default:
				}
			} else {
				select {
				case msg := <-relay.Messages:
					if msg.To != "RCPT TO:<"+mailbox+">" || !strings.Contains(msg.Data, origin+"/dashboard/notifications") || strings.Contains(msg.Data, "Private delivery matrix fixture") {
						t.Fatal("wrong email audience or content")
					}
				default:
					t.Fatal("new issue email did not reach the relay")
				}
			}
		})
	}
}
