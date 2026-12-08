//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package backup

import (
	"errors"
	"os"
	"syscall"
)

var ErrBusy = errors.New("backup operation is already locked")

// Lock spans processes sharing the same mounted data and config directory.
func Lock(path string) (func(), error) {
	return lock(path, syscall.LOCK_EX)
}

// LockShared fences offline runs but does not change the normal startup
// behaviour of deployments with several cooperating instances.
func LockShared(path string) (func(), error) { return lock(path, syscall.LOCK_SH) }

func lock(path string, operation int) (func(), error) {
	fd, err := syscall.Open(path, syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	if err = syscall.Flock(fd, operation|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() { _ = f.Close() }, nil
}
