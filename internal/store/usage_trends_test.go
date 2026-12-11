package store

import (
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestUsageTrendCapturePersistsRetainsAndDoesNotBackfill(t *testing.T) {
	ctx := t.Context()
	path := "sqlite:" + filepath.Join(t.TempDir(), "usage.db")
	db, err := OpenGORM(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := Migrate(ctx, sqlDB); err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 12, 11, 2, 30, 0, 0, time.UTC)
	addUser := func(id string) {
		t.Helper()
		if err := db.Create(&userModel{ID: id, Username: id, Email: id + "@example.test", CreatedAt: first.Format(time.RFC3339)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	checkpoint := func(now time.Time) {
		t.Helper()
		if err := CaptureUsageTrend(ctx, db, now); err != nil {
			t.Fatal(err)
		}
	}
	checkpoint(first.AddDate(0, 0, -UsageTrendDays+1))
	addUser("one")
	checkpoint(first)
	addUser("two")
	checkpoint(first.Add(time.Hour)) // No mutation of the first sample.
	// An independent process reopens the same database and observes the same
	// first sample. Concurrent captures may take the key, but never duplicate it.
	other, err := OpenGORM(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	otherSQL, err := other.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = otherSQL.Close() })
	next := first.AddDate(0, 0, 2)
	var wg sync.WaitGroup
	for _, op := range []func() error{
		func() error { return CaptureUsageTrend(ctx, db, next) },
		func() error { return CaptureUsageTrend(ctx, other, next) },
	} {
		wg.Go(func() {
			if err := op(); err != nil {
				t.Errorf("concurrent capture: %v", err)
			}
		})
	}
	wg.Wait()

	got, err := ReadUsageTrend(ctx, other, next)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].SampledAt.Equal(first) || !got[1].SampledAt.Equal(next) ||
		got[0].Users != 1 || got[1].Users != 2 {
		t.Fatalf("incorrect or backfilled samples: %+v", got)
	}
	var left int64
	if err := db.Model(&usageTrendSample{}).Count(&left).Error; err != nil || left != 2 {
		t.Fatalf("retention did not delete the expired row: %d %v", left, err)
	}
	if available, err := ReadUsageTrend(ctx, other, first.AddDate(0, 0, -1)); err != nil || len(available) != 0 {
		t.Fatalf("future samples were returned: %+v %v", available, err)
	}
}
