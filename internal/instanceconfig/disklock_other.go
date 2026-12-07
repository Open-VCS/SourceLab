//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package instanceconfig

import "sync"

var processLock sync.Mutex

// The official server and container use Unix advisory directory locking.
// Other targets still serialize in-process managers and check disk revisions.
func lockDirectory(string) (func(), error) {
	processLock.Lock()
	return processLock.Unlock, nil
}
