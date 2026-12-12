package instanceusage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestTrendWorkerCapturesOnStartupAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	orm, err := store.OpenGORM(ctx, "sqlite:"+filepath.Join(t.TempDir(), "trend-worker.db"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := orm.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunTrends(ctx, orm, nil)
	}()
	attempt := time.NewTicker(10 * time.Millisecond)
	defer attempt.Stop()
	deadline := time.After(2 * time.Second)
	for {
		rows, err := store.ReadUsageTrend(ctx, orm, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 1 {
			break
		}
		select {
		case <-attempt.C:
		case <-deadline:
			t.Fatal("no sample recorded at startup")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("usage sampler did not stop after cancellation")
	}
}
