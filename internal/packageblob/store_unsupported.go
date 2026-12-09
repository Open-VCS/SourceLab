//go:build !linux

package packageblob

import (
	"context"
	"errors"
	"io"
	"os"
	"time"
)

var (
	ErrTooLarge = errors.New("package file is too large")
	ErrCorrupt  = errors.New("package file failed integrity verification")
	ErrExists   = errors.New("package file already exists")
	unsupported = errors.New("filesystem package storage is supported on Linux only")
)

type Store struct{}

type Staged struct {
	Size   int64
	SHA256 string
}

func OpenExisting(string) (*Store, error)                               { return nil, unsupported }
func Open(string) (*Store, error)                                       { return nil, unsupported }
func (*Store) ObjectsPath() string                                      { return "" }
func (*Store) Close() error                                             { return nil }
func (*Staged) Close() error                                            { return nil }
func (*Store) Acquire(context.Context, bool) (func(), error)            { return nil, unsupported }
func (*Store) Stage(context.Context, io.Reader, int64) (*Staged, error) { return nil, unsupported }
func (*Store) Publish(*Staged, string) error                            { return unsupported }
func (*Store) OpenVerified(context.Context, string, int64, string) (*os.File, error) {
	return nil, unsupported
}
func (*Store) Cleanup(context.Context, func(context.Context, string) (bool, error), time.Duration, int) error {
	return unsupported
}

func (*Staged) withReader(func(io.ReadSeeker) error) error { return unsupported }
func (*Staged) verifiedReader() (VerifiedFile, error)      { return nil, unsupported }
