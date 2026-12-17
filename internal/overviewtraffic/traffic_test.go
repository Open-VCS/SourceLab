package overviewtraffic

import (
	"fmt"
	"testing"
	"time"
)

func TestPendingCardinalityBound(t *testing.T) {
	ids := make([]string, MaxRepositories)
	for i := range ids {
		ids[i] = fmt.Sprintf("00000000-0000-4000-8000-%012x", i)
	}
	recorder := New(ids, false)
	now := time.Date(2026, 12, 17, 18, 0, 0, 0, time.UTC)
	for i := range Days {
		for _, id := range ids {
			recorder.Record(id, now.AddDate(0, 0, i))
		}
	}
	if len(recorder.pending) != 2*MaxRepositories {
		t.Fatalf("pending count buckets: %d", len(recorder.pending))
	}
}

func BenchmarkRecordOverview(b *testing.B) {
	const repo = "00000000-0000-4000-8000-000000000001"
	recorder := New([]string{repo}, false)
	now := time.Now()
	recorder.Record(repo, now)
	b.ReportAllocs()
	for b.Loop() {
		recorder.Record(repo, now)
	}
}
