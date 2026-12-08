//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package repoapi

import (
	"os"
	"syscall"
)

const mergeScratchAvailable = true

// Lock the directory inode itself. Disjoint job IDs cannot alias other
// workspaces, and cleanup never unlinks a live worker's held directory.
func tryMergeScratchLock(dir string) (*os.File, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
