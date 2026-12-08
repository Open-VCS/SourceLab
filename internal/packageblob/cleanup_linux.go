//go:build linux

package packageblob

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// Close releases directory scan cursors held across Cleanup calls. It is
// optional for stores which never ran Cleanup. It does not close any handed-out
// files, staged payloads, or operation locks.
func (s *Store) Close() error {
	s.gcMu.Lock()
	defer s.gcMu.Unlock()
	var errs []error
	for i, dir := range s.gcDirs {
		if dir != nil {
			errs = append(errs, dir.Close())
			s.gcDirs[i] = nil
		}
	}
	return errors.Join(errs...)
}

// Cleanup examines at most limit directory entries (including entries that
// are retained). Cursors resume on the next call and alternate directories,
// preventing permanently live entries from starving later orphans. An entry
// must be older than minAge, have an expected UUID and be a private regular
// file. Stages with an in-flight upload lease are skipped; final objects are
// removed only if isLive confirms they are not referenced. Lookup failures
// never authorize deletion. Callers must ensure isLive reads committed
// metadata and does not itself acquire this operation lock.
func (s *Store) Cleanup(ctx context.Context, isLive func(context.Context, string) (bool, error), minAge time.Duration, limit int) error {
	if isLive == nil || limit <= 0 || minAge <= 0 {
		return errors.New("package cleanup requires a reference lookup and positive limits")
	}
	s.gcMu.Lock()
	defer s.gcMu.Unlock()

	release, err := s.Acquire(ctx, true)
	if err != nil {
		return err
	}
	defer release()
	cutoff := time.Now().Add(-minAge)
	var exhausted [2]bool
	names := [2]string{stagingDir, objectsDir}
	for entries := 0; entries < limit && !(exhausted[0] && exhausted[1]); {
		if err := ctx.Err(); err != nil {
			return err
		}
		i := s.gcNext
		s.gcNext = 1 - i
		if exhausted[i] {
			continue
		}
		if s.gcDirs[i] == nil {
			fd, err := s.openDir(names[i])
			if err != nil {
				return err
			}
			s.gcDirs[i] = os.NewFile(uintptr(fd), names[i])
		}
		dir := s.gcDirs[i]
		paths, err := dir.Readdirnames(1)
		if err != nil {
			_ = dir.Close()
			s.gcDirs[i] = nil
			if errors.Is(err, io.EOF) {
				exhausted[i] = true
				continue
			}
			return err
		}
		entries++
		if len(paths) != 1 || !validID(paths[0]) {
			continue
		}
		if err := cleanupEntry(ctx, dir, paths[0], i == 0, cutoff, isLive); err != nil {
			return err
		}
	}
	return nil
}

func cleanupEntry(ctx context.Context, dir *os.File, name string, stage bool, cutoff time.Time, isLive func(context.Context, string) (bool, error)) error {
	fd := int(dir.Fd())
	f, err := openPrivateFileAt(fd, name, unix.O_RDONLY, 0)
	if errors.Is(err, unix.ENOENT) || errors.Is(err, unix.ELOOP) || errors.Is(err, errUnsafeFile) {
		return nil // ignore unknown objects, never traverse or unlink them
	}
	if err != nil {
		return err
	}
	defer f.Close()
	if stage {
		if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); errors.Is(err, unix.EWOULDBLOCK) {
			return nil
		} else if err != nil {
			return err
		}
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.ModTime().Before(cutoff) {
		return nil
	}
	if !stage {
		live, err := isLive(ctx, name)
		if err != nil || live {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := unix.Unlinkat(fd, name, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return err
	}
	return unix.Fsync(fd)
}
