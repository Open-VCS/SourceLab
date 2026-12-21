package repoapi

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Validate the Runner's canonical Windows attachment without extracting files
// or storing a second copy. Re-encoding to a byte comparator enforces exact
// header fields, padding and end markers, not merely a parseable first header.
type archiveComparison struct{ remaining []byte }

func (w *archiveComparison) Write(p []byte) (int, error) {
	if len(p) > len(w.remaining) || !bytes.Equal(w.remaining[:len(p)], p) {
		return 0, errors.New("noncanonical archive bytes")
	}
	w.remaining = w.remaining[len(p):]
	return len(p), nil
}
func validWindowsArtifact(content []byte) bool {
	if len(content) < 1536 || int64(len(content)) > ciOutputLimit("artifact") {
		return false
	}
	src := tar.NewReader(bytes.NewReader(content))
	cmp := &archiveComparison{remaining: content}
	dst := tar.NewWriter(cmp)
	const implicitDir byte = 1
	nodes := map[string]byte{}
	entries, files := 0, 0
	for {
		h, err := src.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || h.Format != tar.FormatUSTAR || h.Size < 0 || h.Size > int64(len(content)) {
			return false
		}
		entries++
		if entries > 2048 {
			return false
		}
		name := h.Name
		if name == "" || len(name) > 240 || !utf8.ValidString(name) || name == "." || name == ".." || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "../") || path.Clean(name) != name || strings.ContainsAny(name, "\\:") || strings.ContainsFunc(name, unicode.IsControl) || strings.Count(name, "/") >= 16 {
			return false
		}
		if prev, ok := nodes[name]; ok && !(prev == implicitDir && h.Typeflag == tar.TypeDir) {
			return false
		}
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if nodes[parent] == tar.TypeReg {
				return false
			}
			if _, ok := nodes[parent]; !ok {
				nodes[parent] = implicitDir
			}
		}
		nodes[name] = h.Typeflag
		mode := int64(0644)
		switch h.Typeflag {
		case tar.TypeReg:
			files++
		case tar.TypeDir:
			if h.Size != 0 {
				return false
			}
			mode = 0755
		default:
			return false
		}
		if dst.WriteHeader(&tar.Header{Name: name, Size: h.Size, Mode: mode, Typeflag: h.Typeflag, Format: tar.FormatUSTAR}) != nil {
			return false
		}
		if n, err := io.Copy(dst, src); err != nil || n != h.Size {
			return false
		}
	}
	return files > 0 && dst.Close() == nil && len(cmp.remaining) == 0
}
