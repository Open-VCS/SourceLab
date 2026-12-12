package repoapi

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/Open-VCS/VersionLab/internal/mirrorbridge"
)

const mergeDiskReserve = 1 << 30

var errMergeDisk = errors.New("not enough free space on the merge workspace volume")

func mergeDiskBudget(uses []mirrorbridge.LoreMergeTreeUsage) (uint64, error) {
	// Allow for both pinned trees plus their cached fragments and
	// per-entry allocation, then keep one GiB free for other operations.
	// This is a conservative preflight, not a filesystem reservation.
	total := uint64(mergeDiskReserve)
	for _, size := range uses {
		if size.Bytes > (math.MaxUint64-total)/2 {
			return 0, errMergeDisk
		}
		total += 2 * size.Bytes
		if size.Entries > (math.MaxUint64-total)/8192 {
			return 0, errMergeDisk
		}
		total += 8192 * size.Entries
	}
	return total, nil
}

func guardMergeDisk(ctx context.Context, dir string, required uint64) (context.Context, func(), error) {
	if available, err := mergeAvailableDisk(dir); err != nil || available < required {
		return nil, nil, errMergeDisk
	}
	guarded, cancel := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-guarded.Done():
				return
			case <-tick.C:
				if available, err := mergeAvailableDisk(dir); err != nil || available < mergeDiskReserve {
					cancel(errMergeDisk)
					return
				}
			}
		}
	}()
	return guarded, func() { cancel(nil); <-done }, nil
}
