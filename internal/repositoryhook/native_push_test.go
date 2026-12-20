package repositoryhook

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestNativePushReschedulesOnlyIdleSubscribersAndCollectsAuthoritativeTips(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "hints.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { pool.Close() })
	if err = db.AutoMigrate(&Endpoint{}, &Delivery{}, &BranchSubscription{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, archived BOOLEAN, provisioning_state TEXT); INSERT INTO repositories VALUES ('r',FALSE,'active')").Error; err != nil {
		t.Fatal(err)
	}
	s := New(db, []byte(strings.Repeat("k", 32)))
	native, other := strings.Repeat("a", 32), strings.Repeat("b", 32)
	branch := strings.Repeat("c", 32)
	old, fresh := strings.Repeat("1", 64), strings.Repeat("2", 64)
	var clock atomic.Int64
	now := int64(1700000000)
	clock.Store(now)
	s.now = func() time.Time { return time.Unix(clock.Load(), 0) }
	var turn atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	allowed := atomic.Bool{}
	allowed.Store(true)
	s.ConfigureBranches(func(context.Context, *gorm.DB, BranchSubscription) (bool, error) { return allowed.Load(), nil },
		func(ctx context.Context, sub BranchSubscription) ([]Tip, error) {
			if sub.NativeID != native || sub.ActorID != "owner" {
				t.Errorf("read wrong identity: %+v", sub)
			}
			switch turn.Add(1) {
			case 1:
				return []Tip{{branch, old}}, nil
			case 2:
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return []Tip{{branch, fresh}}, nil
			default:
				return nil, ErrBranchUnavailable
			}
		})
	e, err := s.Create(db, "r", "https://ci.example.com/hook", strings.Repeat("s", 32), BranchTipChanged)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetBranchSubscription(db, e, "owner", native, []string{BranchTipChanged}); err != nil {
		t.Fatal(err)
	}
	get := func() BranchSubscription {
		t.Helper()
		var sub BranchSubscription
		if err := db.Where("endpoint_id=?", e.ID).Take(&sub).Error; err != nil {
			t.Fatal(err)
		}
		return sub
	}
	scan := func() {
		t.Helper()
		if ok, err := s.ScanBranchOnce(t.Context()); !ok || err != nil {
			t.Fatalf("scan %v %v", ok, err)
		}
	}
	scan()
	if row := get(); row.Lease != "" || row.NextScan != now+60 {
		t.Fatalf("first baseline not idle: %+v", row)
	}
	s.NotifyNativePush(t.Context(), other, branch)
	if get().NextScan != now+60 || len(s.branchWake) != 0 {
		t.Fatal("other repository woke subscriber")
	}
	s.NotifyNativePush(t.Context(), native, "not-a-native-id")
	if get().NextScan != now+60 {
		t.Fatal("invalid branch woke subscriber")
	}
	for i := 0; i < 10; i++ {
		s.NotifyNativePush(t.Context(), native, branch)
	}
	if got := get().NextScan; got != now+3 || len(s.branchWake) != 1 {
		t.Fatalf("burst deadline=%d queued-wakes=%d", got, len(s.branchWake))
	}
	if ok, err := s.ScanBranchOnce(t.Context()); ok || err != nil {
		t.Fatalf("burst bypassed debounce: %t %v", ok, err)
	}
	// Start the actual observer with no work permitted yet. Wait for its
	// initial poll to miss, so startup cannot masquerade as a hook wake.
	<-s.branchWake
	polled := make(chan struct{}, 1)
	if err := db.Callback().Query().After("gorm:query").Register("test:observer-idle", func(tx *gorm.DB) {
		if tx.Statement.Table == (BranchSubscription{}).TableName() && errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			select {
			case polled <- struct{}{}:
			default:
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.RunBranchObserver(ctx, nil) }()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case <-polled:
	case <-time.After(3 * time.Second):
		t.Fatal("observer did not perform initial poll")
	}
	clock.Store(now + 3)
	s.NotifyNativePush(t.Context(), native, branch)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("observer did not read due hint")
	}
	leased := get()
	s.NotifyNativePush(t.Context(), native, branch)
	if got := get(); leased.Lease == "" || got.Lease != leased.Lease || got.NextScan != leased.NextScan {
		t.Fatal("hint modified active claim")
	}
	close(release)
	deadline := time.Now().Add(3 * time.Second)
	for get().Lease != "" {
		if time.Now().After(deadline) {
			t.Fatal("scan did not complete")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	items, err := s.List(t.Context(), e.ID)
	if err != nil || len(items) != 1 {
		t.Fatalf("webhook records=%d (%v)", len(items), err)
	}
	var d Delivery
	if err := db.Take(&d).Error; err != nil || !strings.Contains(d.Payload, old) || !strings.Contains(d.Payload, fresh) {
		t.Fatalf("authoritative previous/current tip missing: %s (%v)", d.Payload, err)
	}
	// Revocation before a hinted read may invalidate the baseline; it must
	// never open the native reader, enqueue a second delivery, or spin.
	clock.Store(now + 15)
	allowed.Store(false)
	s.NotifyNativePush(t.Context(), native, branch)
	scan()
	if turn.Load() != 2 || get().Baseline != "{}" {
		t.Fatal("revocation fence bypassed")
	}
	if n, err := s.List(t.Context(), e.ID); len(n) != 1 || err != nil {
		t.Fatal("revoked endpoint gained a delivery")
	}
	s.NotifyNativePush(t.Context(), native, branch)
	if get().NextScan != now+75 {
		t.Fatal("revoked subscriber retried early")
	}
	allowed.Store(true)
	clock.Store(now + 75)
	if work, err := s.ScanBranchOnce(t.Context()); !work || err != ErrBranchUnavailable {
		t.Fatalf("poll fallback work=%v err=%v", work, err)
	}
	s.NotifyNativePush(t.Context(), native, branch)
	if get().NextScan != now+135 {
		t.Fatal("failed native read retried early")
	}
}
