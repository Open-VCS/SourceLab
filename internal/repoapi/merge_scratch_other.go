//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package repoapi

import (
	"errors"
	"os"
)

const mergeScratchAvailable = false

func tryMergeScratchLock(string) (*os.File, error) {
	return nil, errors.New("safe native merge scratch locking is unavailable")
}
