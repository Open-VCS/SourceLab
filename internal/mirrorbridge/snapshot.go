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
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-VCS/VersionLab/internal/brandmigration"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const maxMetadata = 4 << 20

type File struct {
	Path       string
	Executable bool
	Data       []byte
	// DiskPath is a job-private immutable scratch file. Size is its verified
	// byte count. Inline Data remains useful for tests and small LFS pointers.
	DiskPath string
	Size     int64
}
type Snapshot struct {
	VCS      string
	Revision string
	Files    []File
	// Verified content-address metadata from stock Lore materialization.
	// Never included in the cross-VCS snapshot digest.
	loreBlobs map[string]loreBlob
	// Native directories, including empty leaves Git cannot represent.
	loreDirs []string
}
type Result struct {
	Revision string
	Digest   string
	Changed  bool
}

func (f File) ByteSize() int64 {
	if f.DiskPath != "" {
		return f.Size
	}
	return int64(len(f.Data))
}

func (f File) Open() (io.ReadCloser, error) {
	if f.DiskPath == "" {
		return io.NopCloser(bytes.NewReader(f.Data)), nil
	}
	if !filepath.IsAbs(f.DiskPath) || f.Size < 0 || f.Data != nil {
		return nil, errors.New("invalid mirror scratch file")
	}
	meta, err := os.Lstat(f.DiskPath)
	if err != nil || !meta.Mode().IsRegular() || meta.Size() != f.Size {
		return nil, errors.New("mirror scratch file changed")
	}
	in, err := os.Open(f.DiskPath)
	if err != nil {
		return nil, errors.New("mirror scratch file unavailable")
	}
	stat, err := in.Stat()
	if err != nil || !os.SameFile(meta, stat) || stat.Size() != f.Size {
		_ = in.Close()
		return nil, errors.New("mirror scratch file changed")
	}
	return in, nil
}

type cancelReader struct {
	ctx context.Context
	r   io.Reader
}

func (r cancelReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}

// CopyFile streams one exact-length payload and checks for extra bytes.
func CopyFile(ctx context.Context, dst io.Writer, f File) error {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	reader := cancelReader{ctx, in}
	if _, err := io.CopyN(dst, reader, f.ByteSize()); err != nil {
		return err
	}
	var extra [1]byte
	if n, err := reader.Read(extra[:]); n != 0 || err != io.EOF {
		return errors.New("mirror scratch file size changed")
	}
	return nil
}

func (s Snapshot) Digest() (string, error) { return s.DigestContext(context.Background()) }

func (s Snapshot) DigestContext(ctx context.Context) (string, error) {
	files, err := s.validated()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	io.WriteString(h, brandmigration.MirrorTreeContext)
	for _, f := range files {
		_ = binary.Write(h, binary.BigEndian, uint64(len(f.Path)))
		io.WriteString(h, f.Path)
		if f.Executable {
			h.Write([]byte{1})
		} else {
			h.Write([]byte{0})
		}
		_ = binary.Write(h, binary.BigEndian, uint64(f.ByteSize()))
		if err := CopyFile(ctx, h, f); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (s Snapshot) validated() ([]File, error) {
	for _, f := range s.Files {
		if f.DiskPath == "" && lfsPointer(f.Data) {
			return nil, errors.New("Git LFS pointer needs object hydration before mirroring")
		}
		if f.DiskPath != "" && (!filepath.IsAbs(f.DiskPath) || f.Data != nil || f.Size < 0) {
			return nil, errors.New("invalid mirror scratch file")
		}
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
	return "Mirror " + s.VCS + " snapshot\n\nVersionLab-Mirror-Source: " + s.VCS + ":" + s.Revision, nil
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
	return commandWithDiagnostic(ctx, binary, dir, timeout, limit, input, nil, env, args...)
}

func commandWithDiagnostic(ctx context.Context, binary, dir string, timeout time.Duration, limit int, input io.Reader, stderr io.Writer, env []string, args ...string) ([]byte, error) {
	if timeout > 0 {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		return commandWithDiagnostic(ctx, binary, dir, 0, limit, input, stderr, env, args...)
	}
	proc := exec.CommandContext(ctx, binary, args...)
	proc.Dir = dir
	proc.Stdin = input
	proc.Stderr = stderr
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
	fixed := []string{"--no-pager", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false", "-c", "gc.auto=0", "-c", "user.name=VersionLab Mirror", "-c", "user.email=mirror@versionlab.invalid", "-c", "commit.gpgSign=false"}
	return command(ctx, "git", dir, 0, limit, input, env, append(fixed, args...)...)
}
