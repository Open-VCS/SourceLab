//go:build aix || darwin || dragonfly || freebsd || linux || openbsd

package repoapi

import (
	"golang.org/x/sys/unix"
	"math"
)

func mergeAvailableDisk(dir string) (uint64, error) {
	var stats unix.Statfs_t
	if err := unix.Statfs(dir, &stats); err != nil {
		return 0, err
	}
	if stats.Bavail <= 0 || stats.Bsize <= 0 {
		return 0, nil
	}
	blocks, blockSize := uint64(stats.Bavail), uint64(stats.Bsize)
	if blocks > math.MaxUint64/blockSize {
		return math.MaxUint64, nil
	}
	return blocks * blockSize, nil
}
