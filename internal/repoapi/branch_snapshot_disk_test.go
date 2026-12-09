package repoapi

import (
	"bytes"
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestSnapshotDiskReservationsAndCancellation(t *testing.T) {
	budget := &snapshotDiskBudget{}
	var available atomic.Uint64
	available.Store(snapshotDiskReserve + 100)
	free := func() (uint64, error) { return available.Load(), nil }
	parent, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	ctx, release, err := budget.reserve(parent, 55, free, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := budget.reserve(parent, 46, free, time.Millisecond); !errors.Is(err, errSnapshotDisk) {
		t.Fatalf("simultaneous archive exceeded disk budget: %v", err)
	}
	available.Store(snapshotDiskReserve - 1)
	<-ctx.Done()
	if !errors.Is(context.Cause(ctx), errSnapshotDisk) {
		t.Fatalf("staging was not canceled due to lost disk headroom: %v", context.Cause(ctx))
	}
	release()
	available.Store(snapshotDiskReserve + 100)
	_, release, err = budget.reserve(parent, 100, free, time.Millisecond)
	if err != nil {
		t.Fatalf("finished archive leaked most of its disk reservation: %v", err)
	}
	release()
}

func TestSnapshotArchiveBudgetBoundsFinalFile(t *testing.T) {
	snapshot := branchSnapshot{bytes: 64 << 30, paths: 256 << 10, pathBytes: 128 << 20}
	archive := snapshot.archiveBudget()
	if archive <= 64<<30 || snapshot.diskBudget(archive) < 3*snapshot.bytes {
		t.Fatalf("archive or disk estimate wrapped: archive=%d disk=%d", archive, snapshot.diskBudget(archive))
	}
}

func TestSnapshotArchiveWriterStopsBeforeExceedingLimit(t *testing.T) {
	var staged bytes.Buffer
	w := &snapshotWriter{Writer: &staged, left: 4}
	if n, err := w.Write([]byte("ZIP")); n != 3 || err != nil {
		t.Fatalf("initial write: %d %v", n, err)
	}
	if n, err := w.Write([]byte("64")); n != 0 || !errors.Is(err, errBranchSnapshotSize) || staged.String() != "ZIP" {
		t.Fatalf("archive writer exceeded its disk budget: n=%d err=%v contents=%q", n, err, staged.String())
	}
}
