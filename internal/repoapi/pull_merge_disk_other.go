//go:build !aix && !darwin && !dragonfly && !freebsd && !linux && !openbsd && !windows

package repoapi

import "errors"

func mergeAvailableDisk(string) (uint64, error) {
	return 0, errors.New("merge scratch free-space accounting is unavailable")
}
