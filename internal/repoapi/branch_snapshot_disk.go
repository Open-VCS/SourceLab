package repoapi

import (
	"context"
	"errors"
	"sync"
	"time"
)

const snapshotDiskReserve uint64 = 1 << 30

var errSnapshotDisk = errors.New("not enough free space on the ZIP staging volume")

// 1% is generous for raw deflate blocks plus up to two path copies and fixed
// entry headers (including ZIP64 and timestamps). The writer caps output
// before it reaches disk, even if the compressor exceeds this estimate.
func (s branchSnapshot) archiveBudget() uint64 {
	return s.bytes + s.bytes/100 + uint64(s.pathBytes)*2 + uint64(s.paths)*256 + (4 << 20)
}

func (s branchSnapshot) diskBudget(archiveBytes uint64) uint64 {
	// Working tree + an allowance for the native cache, per-path allocation,
	// and the complete staged ZIP. The fixed reserve is accounted separately.
	return 2*s.bytes + 8192*uint64(s.paths) + archiveBytes
}

type snapshotDiskBudget struct {
	mu       sync.Mutex
	reserved uint64
}

var archiveDisk snapshotDiskBudget

func reserveSnapshotDisk(ctx context.Context, dir string, size uint64) (context.Context, func(), error) {
	return archiveDisk.reserve(ctx, size, func() (uint64, error) {
		return mergeAvailableDisk(dir)
	}, time.Second)
}

func (b *snapshotDiskBudget) reserve(ctx context.Context, size uint64, free func() (uint64, error), interval time.Duration) (context.Context, func(), error) {
	b.mu.Lock()
	available, err := free()
	// Count the other live estimate (including bytes perhaps already on
	// disk) in full. This deliberately errs on the conservative side.
	if err != nil || available < snapshotDiskReserve ||
		b.reserved > available-snapshotDiskReserve ||
		size > available-snapshotDiskReserve-b.reserved {
		b.mu.Unlock()
		return nil, nil, errSnapshotDisk
	}
	b.reserved += size
	b.mu.Unlock()

	ctx, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				// Other tasks on the same volume aren't included in our
				// reservation. Cancel staging as real free space falls.
				if free, err := free(); err != nil || free < snapshotDiskReserve {
					cancel(errSnapshotDisk)
					return
				}
			}
		}
	}()
	return ctx, func() {
		cancel(nil)
		<-done
		b.mu.Lock()
		b.reserved -= size
		b.mu.Unlock()
	}, nil
}
