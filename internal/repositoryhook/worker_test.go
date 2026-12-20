package repositoryhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWebhookSignsLocalReceiverAndNeverFollowsRedirect(t *testing.T) {
	const body = `{"event":"ping","delivery_id":"delivery"}`
	key := []byte(strings.Repeat("k", 32))
	const stamp = "1700000000"
	h := hmac.New(sha256.New, key)
	h.Write([]byte(stamp + ".delivery." + body))
	want := "sha256=" + hex.EncodeToString(h.Sum(nil))
	var calls int
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != body || r.Method != http.MethodPost ||
			r.Header.Get("X-SourceLab-Signature") != want || r.Header.Get("X-SourceLab-Delivery") != "delivery" ||
			r.Header.Get("X-SourceLab-Timestamp") != stamp {
			t.Errorf("unexpected signed test request")
		}
		http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
	}))
	defer receiver.Close()
	target, err := url.Parse(receiver.URL)
	if err != nil {
		t.Fatal(err)
	}
	injected := fixtureTransport(func(req *http.Request) (*http.Response, error) {
		// Test only: the configured public example destination is never dialed.
		copy := req.Clone(req.Context())
		copy.URL = target
		return http.DefaultTransport.RoundTrip(copy)
	})
	status, err := postWithTransport(injected)(t.Context(), Endpoint{URL: "https://ci.example.com/hooks"},
		Delivery{ID: "delivery", Event: Ping, Payload: body}, key, 1700000000)
	if err != nil || status != http.StatusTemporaryRedirect || calls != 1 {
		t.Fatalf("redirect unexpectedly followed: %d %d %v", status, calls, err)
	}
}

func TestWebhookOutboxRetainsDeliveryAndRetryAcrossRestart(t *testing.T) {
	name := filepath.Join(t.TempDir(), "hooks.db")
	open := func() *gorm.DB {
		db, err := gorm.Open(sqlite.Open(name), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	if err := db.AutoMigrate(&Endpoint{}, &Delivery{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, archived BOOLEAN, provisioning_state TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO repositories VALUES ('repo',FALSE,'active')").Error; err != nil {
		t.Fatal(err)
	}
	master := []byte(strings.Repeat("m", 64))
	service := New(db, master)
	now := time.Unix(1700000000, 0)
	service.now = func() time.Time { return now }
	key := strings.Repeat("s", 48)
	endpoint, err := service.Create(db, "repo", "https://ci.example.com/hooks", key)
	if err != nil || endpoint.Secret == key || strings.Contains(endpoint.Secret, key) {
		t.Fatalf("secret was not encrypted: %v", err)
	}
	encoded, _ := json.Marshal(endpoint)
	if strings.Contains(string(encoded), key) || strings.Contains(string(encoded), endpoint.Secret) {
		t.Fatal("secret leaked through endpoint JSON")
	}
	if err := service.Enqueue(db, Payload{Event: ReleasePublished, RepositoryID: "repo", Release: &Release{ID: "release", Revision: strings.Repeat("a", 64)}}, ""); err != nil {
		t.Fatal(err)
	}
	var id string
	service.post = func(_ context.Context, _ Endpoint, d Delivery, got []byte, _ int64) (int, error) {
		id = d.ID
		if string(got) != key || !strings.Contains(d.Payload, "release.published") {
			t.Error("incorrect persisted delivery")
		}
		return http.StatusServiceUnavailable, nil
	}
	if worked, err := service.once(t.Context()); err != nil || !worked {
		t.Fatalf("first delivery: %v %v", worked, err)
	}
	queued, err := service.List(t.Context(), endpoint.ID)
	if err != nil || len(queued) != 1 || queued[0].State != "queued" || queued[0].Attempts != 1 || queued[0].DueAt <= now.Unix() {
		t.Fatalf("retry not persisted: %+v %v", queued, err)
	}
	rawDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	_ = rawDB.Close()
	db = open()
	service = New(db, master)
	service.now = func() time.Time { return now }
	now = now.Add(2 * time.Minute)
	service.post = func(_ context.Context, _ Endpoint, d Delivery, got []byte, _ int64) (int, error) {
		if id != d.ID || string(got) != key {
			t.Error("restart changed the delivery identity or signing key")
		}
		return http.StatusNoContent, nil
	}
	if worked, err := service.once(t.Context()); err != nil || !worked {
		t.Fatalf("retry after restart: %v %v", worked, err)
	}
	sent, err := service.List(t.Context(), endpoint.ID)
	if err != nil || len(sent) != 1 || sent[0].State != "delivered" || sent[0].Attempts != 2 {
		t.Fatalf("final delivery: %+v %v", sent, err)
	}

	// An unexpired lease belongs to another worker; after expiration the
	// restarted worker can recover the exact same job.
	if err := service.Enqueue(db, Payload{Event: Ping, RepositoryID: "repo"}, endpoint.ID); err != nil {
		t.Fatal(err)
	}
	var pending Delivery
	if err := db.Where("endpoint_id=? AND state='queued'", endpoint.ID).Take(&pending).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&pending).Updates(map[string]any{"state": "sending", "attempts": 1,
		"lease_id": "previous-worker", "lease_until": now.Add(30 * time.Second).Unix()}).Error; err != nil {
		t.Fatal(err)
	}
	if worked, err := service.once(t.Context()); worked || err != nil {
		t.Fatalf("stole live lease: %v %v", worked, err)
	}
	now = now.Add(31 * time.Second)
	id = pending.ID
	if worked, err := service.once(t.Context()); !worked || err != nil {
		t.Fatalf("did not recover expired lease: %v %v", worked, err)
	}

}

func TestWebhookURLRequiresPublicHTTPS(t *testing.T) {
	for _, u := range []string{"http://ci.example.com/hook", "https://localhost/hooks", "https://127.0.0.1/hooks", "https://192.168.1.2/hooks", "https://ci.example.com:8080/hooks", "https://ci.example.com/hooks?token=foo"} {
		if _, err := ValidateURL(u); err == nil {
			t.Errorf("accepted nonpublic webhook URL configuration")
		}
	}
	if _, err := ValidateURL("https://ci.example.com/hooks"); err != nil {
		t.Fatal(err)
	}
}

func TestWebhookManualRetryKeepsOriginalAndHonorsLiveSubscription(t *testing.T) {
	for _, scenario := range []string{"receiver-recovered", "receiver-unavailable", "unsubscribed"} {
		t.Run(scenario, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "retry.db")), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.AutoMigrate(&Endpoint{}, &Delivery{}); err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, archived BOOLEAN, provisioning_state TEXT)").Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("INSERT INTO repositories VALUES ('repo',FALSE,'active')").Error; err != nil {
				t.Fatal(err)
			}
			master := []byte(strings.Repeat("m", 48))
			s := New(db, master)
			now := time.Unix(1700000000, 0)
			s.now = func() time.Time { return now }
			e, err := s.Create(db, "repo", "https://ci.example.com/webhook", strings.Repeat("s", 48))
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Enqueue(db, Payload{Event: ReleasePublished, RepositoryID: "repo"}, e.ID); err != nil {
				t.Fatal(err)
			}
			var original Delivery
			s.post = func(_ context.Context, _ Endpoint, d Delivery, _ []byte, _ int64) (int, error) {
				original = d
				return http.StatusBadRequest, nil
			}
			if ok, err := s.once(t.Context()); !ok || err != nil || original.ID == "" {
				t.Fatalf("first dispatch: worked=%v err=%v id=%q", ok, err, original.ID)
			}
			if err := db.Transaction(func(tx *gorm.DB) error { return s.Retry(t.Context(), tx, e, original.ID) }); err != nil {
				t.Fatal(err)
			}
			if scenario == "unsubscribed" {
				if _, err := s.SetEvents(db, e, []string{PullOpened}); err != nil {
					t.Fatal(err)
				}
			}
			raw, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			// Discard the in-memory service; retry intent must be durable.
			s = New(db, master)
			s.now = func() time.Time { return now.Add(time.Minute) }
			var calls int
			s.post = func(_ context.Context, _ Endpoint, d Delivery, _ []byte, stamp int64) (int, error) {
				calls++
				if d.ID != original.ID || d.Payload != original.Payload || stamp != now.Add(time.Minute).Unix() {
					t.Error("retry did not keep the original identity/payload and a fresh signing timestamp")
				}
				if scenario == "receiver-unavailable" {
					return http.StatusServiceUnavailable, nil
				}
				return http.StatusNoContent, nil
			}
			if ok, err := s.once(t.Context()); !ok || err != nil {
				t.Fatalf("manual retry: %v %v", ok, err)
			}
			items, err := s.List(t.Context(), e.ID)
			if err != nil || len(items) != 1 || items[0].Attempts != 2 || items[0].RetryEligible(e) {
				t.Fatalf("retry record: %+v %v", items, err)
			}
			d := items[0]
			switch scenario {
			case "receiver-recovered":
				if calls != 1 || d.State != "delivered" || d.StatusCode != http.StatusNoContent {
					t.Fatalf("not delivered: calls=%d %+v", calls, d)
				}
			case "receiver-unavailable":
				if calls != 1 || d.State != "failed" || d.DueAt != 0 || d.StatusCode != http.StatusServiceUnavailable {
					t.Fatalf("manual retry started automatic backoff: calls=%d %+v", calls, d)
				}
			case "unsubscribed":
				if calls != 0 || d.State != "failed" || d.Error != "subscription_unavailable" {
					t.Fatalf("dispatched after opt-out: calls=%d %+v", calls, d)
				}
			}
		})
	}
}

func TestWebhookDeliveryPolicyPreservesQueuedAndExpiredAttempts(t *testing.T) {
	for _, state := range []string{"queued", "sending"} {
		t.Run(state, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "hooks.db")), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			sql, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			defer sql.Close()
			if err := db.AutoMigrate(&Endpoint{}, &Delivery{}); err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, archived BOOLEAN, provisioning_state TEXT)").Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec("INSERT INTO repositories VALUES ('repo',FALSE,'active')").Error; err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1700000000, 0)
			service := New(db, []byte(strings.Repeat("a", 32)))
			service.now = func() time.Time { return now }
			key := strings.Repeat("k", 32)
			endpoint, err := service.Create(db, "repo", "https://ci.example.com/hooks", key)
			if err != nil {
				t.Fatal(err)
			}
			original := Delivery{ID: "fixture", EndpointID: endpoint.ID, Event: Ping, Payload: `{"event":"ping"}`,
				State: state, DueAt: now.Unix() - 1, CreatedAt: now.Unix() - 5}
			if state == "sending" {
				original.LeaseID, original.LeaseUntil, original.Attempts = "expired", now.Unix()-1, 1
			}
			if err := db.Create(&original).Error; err != nil {
				t.Fatal(err)
			}
			var sends atomic.Int32
			receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sends.Add(1)
				if r.Header.Get("X-SourceLab-Delivery") != original.ID || r.Header.Get("X-SourceLab-Signature") != "sha256="+signature([]byte(key), now.Unix(), original.ID, original.Payload) {
					t.Error("resumed delivery lost its identity or signature")
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer receiver.Close()
			target, err := url.Parse(receiver.URL)
			if err != nil {
				t.Fatal(err)
			}
			service.post = postWithTransport(fixtureTransport(func(req *http.Request) (*http.Response, error) {
				copy := req.Clone(req.Context())
				copy.URL = target
				return http.DefaultTransport.RoundTrip(copy)
			}))
			assertPaused := func() {
				t.Helper()
				if worked, err := service.once(t.Context()); worked || err != nil {
					t.Fatalf("paused worker progressed: %v, %v", worked, err)
				}
				var stored Delivery
				if err := db.First(&stored, "id=?", original.ID).Error; err != nil || stored != original || sends.Load() != 0 {
					t.Fatalf("paused delivery was changed or sent: %+v / %d (%v)", stored, sends.Load(), err)
				}
			}
			for _, pauseAt := range []int{1, 2, 3} {
				calls := 0
				service.PauseDeliveryWhen(func() bool { calls++; return calls >= pauseAt })
				assertPaused()
			}
			service.PauseDeliveryWhen(func() bool { return false })
			if worked, err := service.once(t.Context()); !worked || err != nil || sends.Load() != 1 {
				t.Fatalf("normal delivery did not resume once: %v / %d (%v)", worked, sends.Load(), err)
			}
			var stored Delivery
			if err := db.First(&stored, "id=?", original.ID).Error; err != nil || stored.State != "delivered" || stored.Attempts != original.Attempts+1 {
				t.Fatalf("resumed attempt miscounted: %+v (%v)", stored, err)
			}
		})
	}
}
