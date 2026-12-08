// Package mirrorbridge prepares pinned content snapshots between Git and
// official Lore. It does not authenticate, fetch, push, or update remote refs.
package mirrorbridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const MaxFiles = 4096
const MaxBytes = 64 << 20
const maxMetadata = 4 << 20

type File struct {
	Path       string
	Executable bool
	Data       []byte
}
type Snapshot struct {
	VCS      string
	Revision string
	Files    []File
	// Verified content-address metadata from stock Lore materialization.
	// Never included in the cross-VCS snapshot digest.
	loreBlobs map[string]loreBlob
}
type Result struct {
	Revision string
	Digest   string
	Changed  bool
}

func (s Snapshot) Digest() (string, error) {
	files, err := s.validated()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	io.WriteString(h, "sourcelab-mirror-tree-v1\x00")
	for _, f := range files {
		_ = binary.Write(h, binary.BigEndian, uint64(len(f.Path)))
		io.WriteString(h, f.Path)
		if f.Executable {
			h.Write([]byte{1})
		} else {
			h.Write([]byte{0})
		}
		_ = binary.Write(h, binary.BigEndian, uint64(len(f.Data)))
		h.Write(f.Data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (s Snapshot) validated() ([]File, error) {
	if len(s.Files) > MaxFiles {
		return nil, errors.New("mirror snapshot has too many files")
	}
	var total int
	for _, f := range s.Files {
		if lfsPointer(f.Data) {
			return nil, errors.New("Git LFS pointer needs object hydration before mirroring")
		}
		if len(f.Data) > MaxBytes-total {
			return nil, errors.New("mirror snapshot exceeds byte limit")
		}
		total += len(f.Data)
	}
	names := make([]string, 0, len(s.Files))
	for _, f := range s.Files {
		names = append(names, f.Path)
	}
	if err := validatePaths(names); err != nil {
		return nil, err
	}
	files := slices.Clone(s.Files)
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return files, nil
}

func validatePaths(names []string) error {
	fold := cases.Fold()
	type named struct {
		raw  string
		file bool
	}
	seen := make(map[string]named)
	for _, name := range names {
		if name == "" || name != path.Clean(name) || path.IsAbs(name) || len(name) > 1024 || !utf8.ValidString(name) {
			return errors.New("nonportable mirror path")
		}
		parts := strings.Split(name, "/")
		if len(parts) > 64 {
			return errors.New("mirror path exceeds directory depth")
		}
		var raw, canonical string
		for i, part := range parts {
			key := norm.NFC.String(fold.String(part))
			if part == "" || part == "." || part == ".." || len(part) > 255 || strings.ContainsAny(part, "<>:\"\\|?*") ||
				strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || strings.ContainsFunc(part, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
				return errors.New("nonportable mirror path")
			}
			stem, _, _ := strings.Cut(key, ".")
			if key == ".git" || key == ".lore" || key == "git~1" || key == "lore~1" ||
				strings.Contains("|con|prn|aux|nul|conin$|conout$|", "|"+stem+"|") ||
				(strings.HasPrefix(stem, "com") || strings.HasPrefix(stem, "lpt")) && len([]rune(stem)) == 4 && strings.ContainsRune("123456789¹²³", []rune(stem)[3]) {
				return errors.New("protected or reserved mirror path")
			}
			raw += "/" + part
			canonical += "/" + key
			final := i == len(parts)-1
			if prev, ok := seen[canonical]; ok && (prev.raw != raw || prev.file || final) {
				return errors.New("colliding mirror paths")
			}
			seen[canonical] = named{raw, final}
		}
	}
	return nil
}

// Git sends LFS pointer blobs rather than asset bytes through object
// plumbing. Do not silently publish those as if they were the asset.
func lfsPointer(data []byte) bool {
	first, _, _ := bytes.Cut(data, []byte{'\n'})
	first = bytes.TrimSuffix(first, []byte{'\r'})
	return bytes.Equal(first, []byte("version https://git-lfs.github.com/spec/v1")) ||
		bytes.Equal(first, []byte("version https://hawser.github.com/spec/v1"))
}

func validRevision(rev string, lengths ...int) bool {
	if !slices.Contains(lengths, len(rev)) || rev != strings.ToLower(rev) || strings.Trim(rev, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(rev)
	return err == nil
}
func sourceMessage(s Snapshot) (string, error) {
	if s.VCS != "git" && s.VCS != "lore" ||
		s.VCS == "git" && !validRevision(s.Revision, 40, 64) || s.VCS == "lore" && !validRevision(s.Revision, 64) {
		return "", errors.New("mirror source must have an immutable revision")
	}
	return "Mirror " + s.VCS + " snapshot\n\nSourceLab-Mirror-Source: " + s.VCS + ":" + s.Revision, nil
}

type limited struct {
	bytes.Buffer
	cap int
}

func (l *limited) Write(p []byte) (int, error) {
	if len(p) > l.cap-l.Len() {
		return 0, errors.New("snapshot subprocess output exceeds limit")
	}
	return l.Buffer.Write(p)
}
func command(ctx context.Context, binary, dir string, timeout time.Duration, limit int, input io.Reader, env []string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	proc := exec.CommandContext(ctx, binary, args...)
	proc.Dir = dir
	proc.Stdin = input
	if env != nil {
		proc.Env = env
	}
	stdout := &limited{cap: limit}
	proc.Stdout = stdout
	if err := proc.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("snapshot command failed: %w", err)
	}
	return stdout.Bytes(), nil
}

func git(ctx context.Context, dir, index string, limit int, input io.Reader, args ...string) ([]byte, error) {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	env = append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1")
	if index != "" {
		env = append(env, "GIT_INDEX_FILE="+index)
	}
	fixed := []string{"--no-pager", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "gc.auto=0", "-c", "user.name=SourceLab Mirror", "-c", "user.email=mirror@sourcelab.invalid", "-c", "commit.gpgSign=false"}
	return command(ctx, "git", dir, 30*time.Second, limit, input, env, append(fixed, args...)...)
}
