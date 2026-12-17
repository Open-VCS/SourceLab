package workmail

import (
	"database/sql"
	"fmt"
	"net/mail"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/testfixture"
	"gorm.io/gorm"
)

type fixture struct {
	t     *testing.T
	path  string
	sql   *sql.DB
	db    *gorm.DB
	cfg   *instanceconfig.Manager
	relay testfixture.SMTPRelay
	now   time.Time
}

func newFixture(t *testing.T, reply func(testfixture.SMTPMessage) string, beforeData ...func()) *fixture {
	t.Helper()
	f := &fixture{t: t, path: "sqlite://" + filepath.Join(t.TempDir(), "mail.db") + "?mode=rwc",
		now: time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)}
	relayOptions := testfixture.SMTPRelayOptions{STARTTLS: true, DataReply: reply}
	if len(beforeData) != 0 {
		relayOptions.BeforeData = beforeData[0]
	}
	f.relay = testfixture.StartSMTPRelay(t, relayOptions)
	var err error
	f.cfg, err = instanceconfig.Open(filepath.Join(t.TempDir(), "config.toml"), instanceconfig.Options{
		Getenv: func(string) (string, bool) { return "", false },
		Seed: map[string]any{"smtp.email_notifications_enabled": true, "smtp.address": f.relay.Address,
			"smtp.ca_file": f.relay.CAFile, "smtp.from": "forge@example.test", "server.public_url": "http://127.0.0.1:8091"},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.reopen(true)
	t.Cleanup(func() { _ = f.sql.Close() })
	f.user("writer", true, true)
	f.exec("INSERT INTO projects(id,team_id,slug,name,created_at) VALUES('project','team','project','Project',?)", f.timestamp(-time.Hour))
	f.exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_remote_name,provisioning_state,created_at)
	VALUES('repo','project','storage','writer','private-fixture','private','lore-fixture','active',?)`, f.timestamp(-time.Hour))
	return f
}

func (f *fixture) reopen(migrate bool) {
	f.t.Helper()
	if f.sql != nil {
		if err := f.sql.Close(); err != nil {
			f.t.Fatal(err)
		}
	}
	var err error
	f.sql, err = store.Open(f.t.Context(), f.path)
	if err != nil {
		f.t.Fatal(err)
	}
	if migrate {
		if err = store.Migrate(f.t.Context(), f.sql); err != nil {
			f.t.Fatal(err)
		}
	}
	f.db, err = store.OpenGORMFromDB(f.sql)
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) timestamp(delta time.Duration) string {
	return f.now.Add(delta).Format(time.RFC3339Nano)
}

func (f *fixture) exec(q string, args ...any) {
	f.t.Helper()
	if err := f.db.Exec(q, args...).Error; err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) user(id string, verified, opted bool) {
	f.t.Helper()
	email := id + "@example.test"
	f.exec("INSERT INTO users(id,username,email,created_at) VALUES(?,?,?,?)", id, id, email, f.timestamp(-time.Hour))
	if verified {
		if err := f.db.Create(&store.AccountEmailVerification{UserID: id, AddressDigest: store.EmailVerificationAddressDigest(email), VerifiedUnix: f.now.Add(-time.Minute).Unix()}).Error; err != nil {
			f.t.Fatal(err)
		}
	}
	if opted {
		if err := f.db.Create(&store.WorkEmailPreference{UserID: id, EventKind: IssueOpened, Generation: "generation-" + id}).Error; err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) watch(id, watch string, grant bool, at time.Time) {
	f.t.Helper()
	f.exec("INSERT INTO repository_watches(id,repository_id,user_id,started_at) VALUES(?, 'repo', ?, ?)", watch, id, at.Format(time.RFC3339Nano))
	if grant {
		f.exec("INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at) VALUES(?,'repo',?,'read',?)", "grant-"+id, id, f.timestamp(-time.Minute))
	}
}

func (f *fixture) issue(id string) {
	f.t.Helper()
	err := f.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("INSERT INTO issues(id,repository_id,author_id,title,body,state,created_at) VALUES(?,'repo','writer','private title','secret content','open',?)", id, f.timestamp(0)).Error; err != nil {
			return err
		}
		return EnqueueIssueOpened(tx, f.cfg, id, f.now)
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) run() bool {
	f.t.Helper()
	worker := NewWorker(f.db, f.cfg)
	worker.now = func() time.Time { return f.now }
	ran, err := worker.Once(f.t.Context())
	if err != nil {
		f.t.Fatal(err)
	}
	return ran
}

func (f *fixture) row() store.WorkEmailDelivery {
	f.t.Helper()
	var d store.WorkEmailDelivery
	if err := f.db.Take(&d).Error; err != nil {
		f.t.Fatal(err)
	}
	return d
}

func (f *fixture) message() string {
	f.t.Helper()
	select {
	case msg := <-f.relay.Messages:
		message, err := mail.ReadMessage(strings.NewReader(msg.Data))
		if err != nil {
			f.t.Fatal(err)
		}
		if msg.To != "RCPT TO:<reader@example.test>" || message.Header.Get("Message-ID") == "" ||
			strings.Contains(msg.Data, "private title") || strings.Contains(msg.Data, "secret content") ||
			strings.Contains(msg.Data, "private-fixture") || !strings.Contains(msg.Data, "http://127.0.0.1:8091/dashboard/notifications") {
			f.t.Fatal("a watched issue email had an incorrect audience or non-generic content")
		}
		return message.Header.Get("Message-ID")
	default:
		f.t.Fatal("the disposable relay did not receive a complete message")
		return ""
	}
}

func (f *fixture) noMessage() {
	f.t.Helper()
	select {
	case <-f.relay.Messages:
		f.t.Fatal("unexpected email")
	default:
	}
}

func TestIssueEmailSnapshotSurvivesRestartAndDoesNotBackfill(t *testing.T) {
	f := newFixture(t, nil)
	for _, entry := range []struct {
		id                     string
		verified, opted, grant bool
	}{
		{"reader", true, true, true}, {"unverified", false, true, true}, {"disabled", true, false, true}, {"denied", true, true, false},
	} {
		f.user(entry.id, entry.verified, entry.opted)
		f.watch(entry.id, "watch-"+entry.id, entry.grant, f.now.Add(-time.Minute))
	}
	f.watch("writer", "watch-writer", false, f.now.Add(-time.Minute))
	f.issue("issue-test")
	f.user("late", true, true)
	f.watch("late", "watch-late", true, f.now.Add(time.Second))
	if err := changePreference(f.db, "disabled", true, f.cfg); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := f.db.Model(&store.WorkEmailDelivery{}).Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("snapshot count = %d: %v", n, err)
	}
	f.reopen(false)
	if !f.run() || f.row().State != accepted {
		t.Fatalf("wrong restart delivery: %+v", f.row())
	}
	f.message()
	f.now = f.now.Add(time.Minute)
	if f.run() {
		t.Fatal("an accepted mail was reclaimed")
	}
	f.noMessage()
}

func TestQueuedIssueEmailRechecksAllRevocations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		revoke func(*fixture)
	}{
		{"unwatch_rewatch", func(f *fixture) {
			f.exec("DELETE FROM repository_watches WHERE user_id='reader'")
			f.watch("reader", "rewatch", false, f.now.Add(time.Second))
		}},
		{"private_access", func(f *fixture) { f.exec("DELETE FROM repository_collaborators WHERE user_id='reader'") }},
		{"address_generation", func(f *fixture) {
			f.exec("UPDATE account_email_verifications SET generation=generation+1 WHERE user_id='reader'")
			f.exec("UPDATE work_email_preferences SET email_generation=email_generation+1 WHERE user_id='reader'")
		}},
		{"unverified_current_address", func(f *fixture) { f.exec("UPDATE users SET email='different@example.test' WHERE id='reader'") }},
		{"opt_out_then_in", func(f *fixture) {
			if err := changePreference(f.db, "reader", false, f.cfg); err != nil {
				t.Fatal(err)
			}
			if err := changePreference(f.db, "reader", true, f.cfg); err != nil {
				t.Fatal(err)
			}
		}},
		{"archived", func(f *fixture) { f.exec("UPDATE repositories SET archived=TRUE WHERE id='repo'") }},
		{"deleted", func(f *fixture) { f.exec("DELETE FROM issues WHERE id='issue-test'") }},
		{"suspended", func(f *fixture) { f.exec("UPDATE users SET suspended=TRUE WHERE id='reader'") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, nil)
			f.user("reader", true, true)
			f.watch("reader", "watch-reader", true, f.now.Add(-time.Minute))
			f.issue("issue-test")
			tc.revoke(f)
			if !f.run() || f.row().State != cancelled {
				t.Fatal("revoked email remained eligible")
			}
			f.noMessage()
		})
	}
}

func TestIssueEmailDefiniteRetryAndIndeterminateAreDifferent(t *testing.T) {
	for _, script := range []struct{ name, reply, want string }{
		{"temporary", "451 try again", queued}, {"permanent", "550 refused", failed}, {"ambiguous", "", indeterminate},
	} {
		t.Run(script.name, func(t *testing.T) {
			var count atomic.Int32
			f := newFixture(t, func(testfixture.SMTPMessage) string {
				if count.Add(1) == 1 {
					return script.reply
				}
				return "250 accepted"
			})
			f.user("reader", true, true)
			f.watch("reader", "watch-reader", true, f.now.Add(-time.Minute))
			f.issue("issue-test")
			if !f.run() || f.row().State != script.want {
				t.Fatalf("wrong first SMTP outcome: %+v", f.row())
			}
			first := f.message()
			f.reopen(false)
			f.now = f.now.Add(61 * time.Second)
			if script.want == queued {
				if !f.run() || f.row().State != accepted || f.message() != first {
					t.Fatal("the retry did not preserve the exact delivery ID")
				}
			} else {
				if f.run() {
					t.Fatal("non-retryable delivery was retried")
				}
				f.noMessage()
			}
		})
	}
}

func TestIssueEmailLeaseAndAcceptanceFenceSurviveRestart(t *testing.T) {
	for _, state := range []string{preparing, finalizing} {
		t.Run(state, func(t *testing.T) {
			f := newFixture(t, nil)
			f.user("reader", true, true)
			f.watch("reader", "watch-reader", true, f.now.Add(-time.Minute))
			f.issue("issue-test")
			f.exec("UPDATE work_email_deliveries SET state=?,lease='old',lease_until=?,attempts=1", state, f.now.Unix()-1)
			f.reopen(false)
			if !f.run() {
				t.Fatal("stale entry was not reconciled")
			}
			if state == finalizing {
				if f.row().State != indeterminate {
					t.Fatal("fenced message was replayed")
				}
				f.noMessage()
			} else {
				if f.row().State != accepted {
					t.Fatal("unfenced expired lease was not safely retried")
				}
				f.message()
			}
		})
	}
}

func TestIssueEmailConcurrentClaimSendsOnlyOnce(t *testing.T) {
	f := newFixture(t, nil)
	f.user("reader", true, true)
	f.watch("reader", "watch-reader", true, f.now.Add(-time.Minute))
	f.issue("issue-test")
	var group sync.WaitGroup
	for range 3 {
		group.Go(func() {
			w := NewWorker(f.db, f.cfg)
			w.now = func() time.Time { return f.now }
			_, err := w.Once(t.Context())
			if err != nil {
				t.Errorf("claim: %v", err)
			}
		})
	}
	group.Wait()
	if f.row().State != accepted {
		t.Fatal("concurrent queue did not produce one accepted receipt")
	}
	f.message()
	f.noMessage()
}

func TestRevokedIssueEmailCannotFinishSMTPData(t *testing.T) {
	var f *fixture
	change := make(chan error, 1)
	f = newFixture(t, nil, func() {
		// The envelope has already been accepted. The normal authorization
		// change takes effect before the worker can finish the body.
		change <- f.db.Exec("DELETE FROM repository_watches WHERE user_id='reader'").Error
	})
	f.user("reader", true, true)
	f.watch("reader", "watch-reader", true, f.now.Add(-time.Minute))
	f.issue("issue-test")
	if !f.run() || f.row().State != cancelled {
		t.Fatal("the final authorization statement admitted withdrawn consent")
	}
	select {
	case err := <-change:
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("test did not reach the SMTP envelope")
	}
	f.noMessage()
}

func TestIssueMailOffOrUnconfiguredDoesNotEnqueue(t *testing.T) {
	for _, tc := range []struct {
		name           string
		enabled, relay bool
	}{
		{"off_by_default", false, true}, {"no_relay", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, nil)
			f.user("reader", true, true)
			f.watch("reader", "watch-reader", true, f.now.Add(-time.Minute))
			seed := map[string]any{"smtp.email_notifications_enabled": tc.enabled}
			if tc.relay {
				seed["smtp.address"] = f.relay.Address
				seed["smtp.from"] = "forge@example.test"
			}
			cfg, err := instanceconfig.Open(filepath.Join(t.TempDir(), "disabled.toml"), instanceconfig.Options{
				Getenv: func(string) (string, bool) { return "", false }, Seed: seed,
			})
			if err != nil {
				t.Fatal(err)
			}
			f.cfg = cfg
			f.issue("issue-test")
			var n int64
			if err = f.db.Model(&store.WorkEmailDelivery{}).Count(&n).Error; err != nil || n != 0 {
				t.Fatalf("unexpected queue count=%d: %v", n, err)
			}
			if err = f.db.Table("issues").Count(&n).Error; err != nil || n != 1 {
				t.Fatalf("issue was not committed: count=%d err=%v", n, err)
			}
			f.noMessage()
		})
	}
}

func TestIssueEmailSnapshotKeepsEveryEligibleWatcher(t *testing.T) {
	for _, watchers := range []int{100, 1000, 10000} {
		t.Run(fmt.Sprint(watchers), func(t *testing.T) {
			f := newFixture(t, nil)
			f.exec("UPDATE repositories SET visibility='public'")
			for i := range watchers {
				id := fmt.Sprintf("viewer-%05d", i)
				f.user(id, true, true)
				f.watch(id, "watch-"+id, false, f.now.Add(-time.Minute))
			}
			start := time.Now()
			f.issue("issue-test")
			elapsed := time.Since(start)
			var n int64
			if err := f.db.Model(&store.WorkEmailDelivery{}).Count(&n).Error; err != nil || n != int64(watchers) {
				t.Fatalf("snapshot count=%d: %v", n, err)
			}
			t.Logf("SQLite issue transaction captured all %d eligible watchers in %s", n, elapsed)
		})
	}
}
