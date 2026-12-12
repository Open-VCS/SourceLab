package repositoryhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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

func TestObservedBranchTipSignedRetryAndAuthorization(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "branches.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	rawDB, _ := db.DB()
	defer rawDB.Close()
	if err = db.AutoMigrate(&Endpoint{}, &Delivery{}, &BranchSubscription{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, archived BOOLEAN, provisioning_state TEXT); INSERT INTO repositories VALUES ('repo',FALSE,'active')").Error; err != nil {
		t.Fatal(err)
	}
	master := []byte(strings.Repeat("fixture", 8))
	key := strings.Repeat("fixture-key", 4)
	now := time.Unix(1700000000, 0)
	id := strings.Repeat("a", 32)
	old, current := strings.Repeat("b", 64), strings.Repeat("c", 64)
	heads := []Tip{{id, old}}
	calls := 0
	allowed := true
	var deliveries atomic.Int32
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, err := io.ReadAll(r.Body)
		var p Payload
		if err != nil || json.Unmarshal(payload, &p) != nil || p.Branch == nil || *p.Branch != (BranchTip{ID: id, Revision: current, PreviousRevision: old}) {
			t.Errorf("wrong branch payload: %s", payload)
		}
		mac := hmac.New(sha256.New, []byte(key))
		_, _ = mac.Write([]byte(r.Header.Get("X-VersionLab-Timestamp") + "." + p.DeliveryID + "." + string(payload)))
		if get := r.Header.Get("X-VersionLab-Signature"); get != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
			t.Errorf("invalid branch signature: %s", get)
		}
		if deliveries.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer receiver.Close()
	receiverURL, _ := url.Parse(receiver.URL)
	makeService := func() *Service {
		s := New(db, master)
		s.now = func() time.Time { return now }
		s.ConfigureBranches(func(context.Context, *gorm.DB, BranchSubscription) (bool, error) { return allowed, nil },
			func(context.Context, BranchSubscription) ([]Tip, error) {
				calls++
				return append([]Tip(nil), heads...), nil
			})
		s.post = postWithTransport(fixtureTransport(func(r *http.Request) (*http.Response, error) {
			req := r.Clone(r.Context())
			req.URL = receiverURL
			return http.DefaultTransport.RoundTrip(req)
		}))
		return s
	}
	s := makeService()
	e, err := s.Create(db, "repo", "https://ci.example.com/hook", key, BranchTipChanged)
	if err != nil {
		t.Fatal(err)
	}
	scan := func(work bool) {
		t.Helper()
		if result, err := s.ScanBranchOnce(t.Context()); err != nil || result != work {
			t.Fatalf("scan: %v %v", result, err)
		}
	}
	records := func(n int) []Delivery {
		t.Helper()
		r, err := s.List(t.Context(), e.ID)
		if err != nil || len(r) != n {
			t.Fatalf("got %d outbox, want %d: %v", len(r), n, err)
		}
		return r
	}
	scan(false)
	if err = s.SetBranchSubscription(db, e, "actor", strings.Repeat("d", 32), []string{BranchTipChanged}); err != nil {
		t.Fatal(err)
	}
	scan(true)
	records(0)
	now = now.Add(time.Minute)
	heads[0].Revision = current
	scan(true)
	first := records(1)[0].ID
	if worked, err := s.once(t.Context()); !worked || err != nil {
		t.Fatalf("delivery failed: %v %v", worked, err)
	}
	if records(1)[0].State != "queued" {
		t.Fatal("retry not durable")
	}
	now = now.Add(2 * time.Minute)
	s = makeService()
	scan(true)
	if worked, err := s.once(t.Context()); !worked || err != nil {
		t.Fatalf("retry failed: %v %v", worked, err)
	}
	retried := records(1)[0]
	if retried.State != "delivered" || retried.Attempts != 2 || retried.ID != first || deliveries.Load() != 2 {
		t.Fatalf("retry changed event: %+v", retried)
	}
	now = now.Add(time.Minute)
	heads[0].Revision = old
	scan(true)
	records(2)
	var second Delivery
	if err := db.Where("endpoint_id=? AND state='queued'", e.ID).Take(&second).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&second).Updates(map[string]any{"state": "failed", "attempts": 1, "error": "receiver_rejected"}).Error; err != nil {
		t.Fatal(err)
	}
	history := records(2)
	s.MarkRetryable(t.Context(), e, history)
	if len(history) != 2 || !history[0].CanRetry || history[0].ID != second.ID {
		t.Fatalf("authorized failed branch event not retryable: %+v", history)
	}
	allowed = false
	history = records(2)
	s.MarkRetryable(t.Context(), e, history)
	if history[0].CanRetry {
		t.Fatal("revoked branch event still offered retry")
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return s.Retry(t.Context(), tx, e, second.ID) }); !errors.Is(err, ErrRetryUnavailable) {
		t.Fatalf("revoked branch delivery was accepted: %v", err)
	}
	allowed = true
	if err := db.Transaction(func(tx *gorm.DB) error { return s.Retry(t.Context(), tx, e, second.ID) }); err != nil {
		t.Fatal(err)
	}
	allowed = false
	if worked, err := s.once(t.Context()); !worked || err != nil || deliveries.Load() != 2 {
		t.Fatalf("revoked endpoint got delivery: %v %v", worked, err)
	}
	now = now.Add(time.Minute)
	prev := calls
	scan(true)
	if calls != prev {
		t.Fatal("revoked actor retained native scan access")
	}
	allowed = true
	now = now.Add(time.Minute)
	scan(true)
	records(2)
}
