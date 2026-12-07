package instanceconfig

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func readConfig(path string) ([]byte, bool, error) {
	// Refuse special files before opening, including named pipes.
	stat, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read instance configuration: %w", err)
	}
	if !stat.Mode().IsRegular() || stat.Size() > maxFileBytes {
		return nil, false, invalid("configuration file must be a regular file no larger than %d bytes", maxFileBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, fmt.Errorf("read instance configuration: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, false, fmt.Errorf("read instance configuration: %w", err)
	}
	if len(data) > maxFileBytes {
		return nil, false, invalid("configuration file exceeds %d bytes", maxFileBytes)
	}
	return data, true, nil
}

func atomicWrite(path string, data, expect []byte, existing, destructive bool) error {
	if len(data) > maxFileBytes {
		return invalid("configuration file exceeds %d bytes", maxFileBytes)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create configuration directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("create configuration temporary file: %w", err)
	}
	name := temp.Name()
	defer os.Remove(name)
	if err := durableWrite(temp, data); err != nil {
		return fmt.Errorf("write configuration temporary file: %w", err)
	}

	unlock, err := lockDirectory(dir)
	if err != nil {
		return fmt.Errorf("lock configuration directory: %w", err)
	}
	defer unlock()

	current, present, err := readConfig(path)
	if err != nil {
		return err
	}
	if present != existing || !bytes.Equal(current, expect) {
		return ErrConflict
	}
	if stat, err := os.Lstat(path); err == nil {
		if stat.Mode()&os.ModeSymlink != 0 {
			return invalid("cannot rewrite a symlinked configuration file; mount the parent directory instead")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect configuration path: %w", err)
	}

	if destructive && present {
		if _, err := backup(path, current); err != nil {
			return err
		}
	}

	// Never replace a file that another process creates during first startup.
	if !existing {
		if err := os.Link(name, path); errors.Is(err, os.ErrExist) {
			return ErrConflict
		} else if err != nil {
			return fmt.Errorf("install configuration file: %w", err)
		}
	} else if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("replace configuration file: %w", err)
	}
	if err := syncDirectory(dir); err != nil {
		return fmt.Errorf("synchronise configuration directory: %w", err)
	}
	return nil
}

func backup(path string, data []byte) (string, error) {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, filepath.Base(path)+".bak-*")
	if err != nil {
		return "", fmt.Errorf("create configuration backup: %w", err)
	}
	if err := durableWrite(f, data); err != nil {
		_ = os.Remove(f.Name())
		return "", fmt.Errorf("write configuration backup: %w", err)
	}
	if err := syncDirectory(dir); err != nil {
		return "", fmt.Errorf("synchronise configuration backup: %w", err)
	}
	return f.Name(), nil
}

func durableWrite(f *os.File, data []byte) error {
	_, writeErr := f.Write(data)
	var syncErr error
	if writeErr == nil {
		syncErr = f.Sync()
	}
	return errors.Join(writeErr, syncErr, f.Close())
}

func syncDirectory(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
