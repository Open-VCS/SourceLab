package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// Derive the exact destination from a constrained URI instead of giving the
// backup subprocess an arbitrary URL, executable transport or local file path.
var b2RepositoryPattern = regexp.MustCompile(`^s3:https://s3\.([a-z]{2}-[a-z]+-[0-9]{3})\.backblazeb2\.com/([A-Za-z0-9][A-Za-z0-9-]{4,48}[A-Za-z0-9])(?:/[A-Za-z0-9_-]+)*$`)

func ValidateResticB2Repository(value string) error {
	if value != "" && (len(value) > 512 || !b2RepositoryPattern.MatchString(value)) {
		return errors.New("use s3:https://s3.<region>.backblazeb2.com/<private-bucket>[/prefix]")
	}
	return nil
}

func readResticB2Key(path string) ([]string, error) {
	bad := errors.New("B2 backup requires a readable, owner-only key file containing key_id and application_key")
	if !validIncrementalAbsolutePath(path) {
		return nil, bad
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, bad
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, bad
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 {
		return nil, bad
	}
	const maxKeyBytes = 4096
	data, err := io.ReadAll(io.LimitReader(f, maxKeyBytes+1))
	if err != nil || len(data) > maxKeyBytes {
		return nil, bad
	}
	var key struct {
		ID             string `json:"key_id"`
		ApplicationKey string `json:"application_key"`
	}
	validValue := func(value string) bool {
		if value == "" {
			return false
		}
		for _, r := range value {
			if r <= 32 || r >= 127 {
				return false
			}
		}
		return true
	}
	if err := json.Unmarshal(data, &key); err != nil || !validValue(key.ID) || !validValue(key.ApplicationKey) {
		return nil, bad
	}
	return []string{"AWS_ACCESS_KEY_ID=" + key.ID, "AWS_SECRET_ACCESS_KEY=" + key.ApplicationKey}, nil
}

// ValidateResticB2 checks cross-field configuration without accessing any file
// or making a network request.
func (p Policy) ValidateResticB2() error {
	if p.ResticB2Repository == "" {
		if p.ResticB2KeyFile != "" {
			return errors.New("configure a B2 backup repository when specifying its application key file")
		}
		return nil
	}
	if p.Mode != ModeIncremental {
		return errors.New("B2 backup storage requires incremental mode")
	}
	if p.ResticB2KeyFile == "" || p.ResticPasswordFile == "" {
		return errors.New("B2 backup storage requires both a B2 application key file and a restic password file")
	}
	return ValidateResticB2Repository(p.ResticB2Repository)
}

func (s Schedule) selectedDestination() (string, error) {
	if err := s.Policy.ValidateResticB2(); err != nil {
		return "", err
	}
	if s.Policy.ResticB2Repository == "" {
		return s.destination()
	}
	return s.Policy.ResticB2Repository, nil
}

func (s Schedule) b2ResticOptions(dest string) ([]string, []string, error) {
	match := b2RepositoryPattern.FindStringSubmatch(dest)
	if match == nil {
		return nil, nil, errors.New("invalid B2 backup repository")
	}
	key := s.Policy.ResticB2KeyFile
	keyReal, err := filepath.EvalSymlinks(key)
	if err != nil || !validIncrementalAbsolutePath(keyReal) {
		return nil, nil, errors.New("mount a protected B2 application key file outside backup source roots")
	}
	stage, err := filepath.Abs(s.StateFile + ".restic-stage")
	if err != nil || pathWithin(keyReal, stage) {
		return nil, nil, errors.New("B2 application key file must be outside backup source roots")
	}
	roots := append([]Root(nil), s.CreateOptions.Roots...)
	if s.CreateOptions.PackageRoot != "" {
		roots = append(roots, Root{Path: s.CreateOptions.PackageRoot})
	}
	for _, root := range roots {
		path, err := filepath.EvalSymlinks(root.Path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("could not resolve a B2 backup source root: %w", err)
		}
		path, err = filepath.Abs(path)
		if err != nil {
			return nil, nil, err
		}
		if pathWithin(keyReal, path) || pathWithin(key, path) {
			return nil, nil, errors.New("B2 application key file must be outside backup source roots")
		}
	}
	credentials, err := readResticB2Key(key)
	return []string{"-o", "s3.region=" + match[1], "-o", "s3.bucket-lookup=path"}, credentials, err
}
