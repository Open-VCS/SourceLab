//go:build linux

// Package packageblob holds immutable package payloads outside the database.
// Its private directory is for the application only, not web serving.
package packageblob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

const (
	objectsDir = "objects"
	stagingDir = "staging"
	lockName   = ".operation.lock"
	bufferSize = 64 << 10
)

var (
	ErrTooLarge   = errors.New("package file is too large")
	ErrCorrupt    = errors.New("package file failed integrity verification")
	ErrExists     = errors.New("package file already exists")
	errUnsafeFile = errors.New("unexpected type, owner or permissions in private package storage")
)

// Store represents one private service-owned local filesystem. Publish and
// garbage collection share an operation lock with backup readers.
type Store struct {
	root string

	gcMu   sync.Mutex
	gcDirs [2]*os.File
	gcNext int
}

// Open accepts a canonical absolute path with an existing canonical parent.
// If missing, the final directory is created with private permissions. Existing
// directories must already be service-owned and private; they are not chmod'd.
// OpenExisting opens an already initialized package volume without creating or
// syncing any directories or lock files. Acquire and OpenVerified validate
// the existing lock and object directory when used.
func OpenExisting(root string) (*Store, error) {
	if !filepath.IsAbs(root) || root != filepath.Clean(root) || root == "/" {
		return nil, errors.New("package storage requires a canonical absolute path")
	}
	parent := filepath.Dir(root)
	if path, err := filepath.EvalSymlinks(parent); err != nil || path != parent {
		return nil, errors.New("package storage requires an existing non-symlink parent")
	}
	s := &Store{root: root}
	fd, err := s.openRoot()
	if err != nil {
		return nil, err
	}
	return s, unix.Close(fd)
}

func Open(root string) (*Store, error) {
	if !filepath.IsAbs(root) || root != filepath.Clean(root) || root == "/" {
		return nil, errors.New("package storage requires a canonical absolute path")
	}
	parent := filepath.Dir(root)
	if path, err := filepath.EvalSymlinks(parent); err != nil || path != parent {
		return nil, errors.New("package storage requires an existing non-symlink parent")
	}
	created := false
	if err := os.Mkdir(root, 0700); err == nil {
		created = true
	} else if !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("create package storage root: %w", err)
	}
	s := &Store{root: root}
	fd, err := s.openRoot()
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)

	var rootStat unix.Stat_t
	if err := unix.Fstat(fd, &rootStat); err != nil {
		return nil, err
	}
	for _, name := range []string{objectsDir, stagingDir} {
		if err := unix.Mkdirat(fd, name, 0700); err != nil && !errors.Is(err, unix.EEXIST) {
			return nil, fmt.Errorf("create package storage directory: %w", err)
		}
		dir, err := openPrivateDirAt(fd, name)
		if err != nil {
			return nil, err
		}
		var stat unix.Stat_t
		err = unix.Fstat(dir, &stat)
		unix.Close(dir)
		if err != nil {
			return nil, err
		}
		if stat.Dev != rootStat.Dev {
			return nil, errors.New("package staging and objects must share the root filesystem")
		}
	}
	lock, err := openPrivateFileAt(fd, lockName, unix.O_RDWR|unix.O_CREAT, 0600)
	if err != nil {
		return nil, err
	}
	err = lock.Sync()
	closeErr := lock.Close()
	if err != nil || closeErr != nil {
		return nil, errors.Join(err, closeErr)
	}
	if err := unix.Fsync(fd); err != nil {
		return nil, err
	}
	if created {
		parentDir, err := os.Open(parent)
		if err != nil {
			return nil, err
		}
		err = errors.Join(parentDir.Sync(), parentDir.Close())
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) ObjectsPath() string { return filepath.Join(s.root, objectsDir) }

func (s *Store) openRoot() (int, error) {
	return openPrivateDirAt(unix.AT_FDCWD, s.root)
}

func (s *Store) openDir(name string) (int, error) {
	fd, err := s.openRoot()
	if err != nil {
		return -1, err
	}
	defer unix.Close(fd)
	return openPrivateDirAt(fd, name)
}

func checkFD(fd int, mode uint32, dir bool) error {
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	kind := uint32(unix.S_IFREG)
	if dir {
		kind = unix.S_IFDIR
	}
	if stat.Mode&unix.S_IFMT != kind || stat.Mode&07777 != mode || stat.Uid != uint32(os.Geteuid()) {
		return errUnsafeFile
	}
	return nil
}

func openPrivateDirAt(at int, name string) (int, error) {
	fd, err := unix.Openat(at, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	if err := checkFD(fd, 0700, true); err != nil {
		unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

func openPrivateFileAt(at int, name string, flags int, mode uint32) (*os.File, error) {
	fd, err := unix.Openat(at, name, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, mode)
	if err != nil {
		return nil, err
	}
	if err := checkFD(fd, 0600, false); err != nil {
		unix.Close(fd)
		if flags&unix.O_EXCL != 0 {
			_ = unix.Unlinkat(at, name, 0)
		}
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

func validID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed != uuid.Nil && parsed.String() == id
}

// Acquire takes a cross-process lock used by file finalization, garbage
// collection and backups. A writer must hold the shared lock from before
// Publish through the end (including uncertain errors) of its SQL transaction.
// Backup and cleanup operations take the exclusive lock. Do not replace or
// remove the operation lock file while any server or backup process runs.
func (s *Store) Acquire(ctx context.Context, exclusive bool) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := s.openRoot()
	if err != nil {
		return nil, err
	}
	f, err := openPrivateFileAt(root, lockName, unix.O_RDWR, 0)
	unix.Close(root)
	if err != nil {
		return nil, err
	}
	mode := unix.LOCK_SH
	if exclusive {
		mode = unix.LOCK_EX
	}
	for {
		if err := unix.Flock(int(f.Fd()), mode|unix.LOCK_NB); err == nil {
			if err := ctx.Err(); err != nil {
				f.Close()
				return nil, err
			}
			var once sync.Once
			return func() { once.Do(func() { _ = f.Close() }) }, nil
		} else if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) {
			f.Close()
			return nil, err
		}
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			f.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// Staged holds an upload on disk. Close always releases its lease and removes
// its temporary name, including after Publish. It never deletes a final object.
type Staged struct {
	Size   int64
	SHA256 string

	store  *Store
	file   *os.File
	dir    int
	name   string
	mu     sync.Mutex
	closed bool
	linked bool
}

func (st *Staged) Close() error {
	if st == nil {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.file == nil || st.closed {
		return nil
	}
	st.closed = true
	err := unix.Unlinkat(st.dir, st.name, 0)
	if errors.Is(err, unix.ENOENT) {
		err = nil
	}
	return errors.Join(err, st.file.Close(), unix.Close(st.dir))
}

type cancelReader struct {
	ctx context.Context
	r   io.Reader
}

func (r cancelReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// Stage streams a bounded payload to private storage and records its byte count
// and digest. It keeps only a fixed-size copy buffer. Closing the result is
// mandatory. Callers must bound blocking reads through request deadlines.
func (s *Store) Stage(ctx context.Context, r io.Reader, max int64) (*Staged, error) {
	if max <= 0 {
		return nil, ErrTooLarge
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := s.openDir(stagingDir)
	if err != nil {
		return nil, err
	}
	id, err := uuid.NewRandom()
	if err != nil {
		unix.Close(dir)
		return nil, err
	}
	name := id.String()
	file, err := openPrivateFileAt(dir, name, unix.O_CREAT|unix.O_EXCL|unix.O_RDWR, 0600)
	if err != nil {
		unix.Close(dir)
		return nil, err
	}
	st := &Staged{store: s, file: file, dir: dir, name: name}
	success := false
	defer func() {
		if !success {
			_ = st.Close()
		}
	}()
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX); err != nil {
		return nil, err
	}
	cancellable := cancelReader{ctx, r}
	h := sha256.New()
	n, err := io.CopyBuffer(io.MultiWriter(file, h), io.LimitReader(cancellable, max), make([]byte, bufferSize))
	if err != nil {
		return nil, err
	}
	var extra [1]byte
	if n == max {
		if count, err := io.ReadFull(cancellable, extra[:]); count > 0 {
			return nil, ErrTooLarge
		} else if err != io.EOF {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := file.Sync(); err != nil {
		return nil, err
	}
	st.Size, st.SHA256 = n, hex.EncodeToString(h.Sum(nil))
	success = true
	return st, nil
}

// Publish installs a finalized object without replacing any existing object.
// A failure after link creation can leave an orphan; never remove a finalized
// name on an ambiguous SQL commit. Cleanup reconciles it against database state.
func (s *Store) Publish(st *Staged, id string) error {
	if st == nil || st.store != s || !validID(id) {
		return errors.New("invalid package finalization")
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.closed || st.linked || st.Size <= 0 {
		return errors.New("invalid package finalization")
	}
	var staged, entry unix.Stat_t
	if err := unix.Fstat(int(st.file.Fd()), &staged); err != nil {
		return err
	}
	if err := unix.Fstatat(st.dir, st.name, &entry, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if staged.Dev != entry.Dev || staged.Ino != entry.Ino || entry.Size != st.Size {
		return ErrCorrupt
	}
	dir, err := s.openDir(objectsDir)
	if err != nil {
		return err
	}
	defer unix.Close(dir)
	if err := unix.Linkat(st.dir, st.name, dir, id, 0); errors.Is(err, unix.EEXIST) {
		return ErrExists
	} else if err != nil {
		return err
	}
	st.linked = true
	return unix.Fsync(dir)
}

// OpenVerified opens a regular file and checks the stored metadata against the
// same descriptor that will send the HTTP body. The caller owns the returned
// file. Hashing before serving preserves the database backend's integrity
// semantics, including for partial requests.
func (s *Store) OpenVerified(ctx context.Context, id string, size int64, digest string) (*os.File, error) {
	if !validID(id) || size < 1 || len(digest) != sha256.Size*2 {
		return nil, ErrCorrupt
	}
	dir, err := s.openDir(objectsDir)
	if err != nil {
		return nil, err
	}
	f, err := openPrivateFileAt(dir, id, unix.O_RDONLY, 0)
	unix.Close(dir)
	if err != nil {
		return nil, err
	}
	success := false
	defer func() {
		if !success {
			_ = f.Close()
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() != size {
		return nil, ErrCorrupt
	}
	h := sha256.New()
	n, err := io.CopyBuffer(h, io.LimitReader(cancelReader{ctx, f}, size), make([]byte, bufferSize))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if n != size || after.Size() != size || !after.ModTime().Equal(info.ModTime()) || hex.EncodeToString(h.Sum(nil)) != digest {
		return nil, ErrCorrupt
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	success = true
	return f, nil
}

// withReader keeps the private staged descriptor leased while an S3 SDK
// invocation streams it. Reading never opens a user-named path.
func (st *Staged) withReader(use func(io.ReadSeeker) error) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.closed || st.linked || st.file == nil {
		return ErrCorrupt
	}
	info, err := st.file.Stat()
	if err != nil || info.Size() != st.Size {
		return ErrCorrupt
	}
	if _, err := st.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return use(st.file)
}

type stagedVerifiedReader struct {
	*os.File
	staged *Staged
}

func (f stagedVerifiedReader) Close() error { return f.staged.Close() }

func (st *Staged) verifiedReader() (VerifiedFile, error) {
	if _, err := st.file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	return stagedVerifiedReader{File: st.file, staged: st}, nil
}
