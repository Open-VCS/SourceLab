//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package backup

import "errors"

var ErrBusy = errors.New("backup operation is already locked")

func Lock(string) (func(), error) {
	return nil, errors.New("scheduled backups require platform support for file locking")
}

func LockShared(string) (func(), error) { return func() {}, nil }

func observeRunLock(string) BackupAttemptActivity { return backupLockUnknown }
