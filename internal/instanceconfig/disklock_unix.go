//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package instanceconfig

import (
	"errors"
	"os"
	"syscall"
)

// A short-lived advisory directory lock serializes cooperating writers across
// processes without leaving a mutable lock-file inode between deployments.
func lockDirectory(path string) (func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() { _ = f.Close() }, nil
}
