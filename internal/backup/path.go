package backup

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// SanitizeArchivePath validates a slash-separated archive path and returns its
// canonical form. It rejects absolute paths, traversal, Windows separators and
// volume names, and non-canonical spellings so one archive entry can never
// resolve to two different filesystem paths.
func SanitizeArchivePath(name string) (string, error) {
	if name == "" {
		return "", errors.New("empty archive path")
	}
	if strings.ContainsRune(name, 0) {
		return "", errors.New("archive path contains NUL")
	}
	if strings.ContainsRune(name, '\\') {
		return "", fmt.Errorf("archive path %q contains a backslash", name)
	}
	if strings.HasPrefix(name, "/") || filepath.IsAbs(name) {
		return "", fmt.Errorf("archive path %q is absolute", name)
	}
	if filepath.VolumeName(name) != "" {
		return "", fmt.Errorf("archive path %q has a volume name", name)
	}
	trimmed := strings.TrimSuffix(name, "/")
	clean := path.Clean(trimmed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("archive path %q escapes the archive root", name)
	}
	if clean != trimmed {
		return "", fmt.Errorf("archive path %q is not canonical (%q)", name, clean)
	}
	return clean, nil
}

// safeJoin resolves an archive entry below base and verifies the result cannot
// leave base. It is defence in depth on top of SanitizeArchivePath.
func safeJoin(base, name string) (string, error) {
	clean, err := SanitizeArchivePath(name)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(base, filepath.FromSlash(clean))
	rel, err := filepath.Rel(base, dest)
	if err != nil {
		return "", fmt.Errorf("resolve archive path %q: %w", name, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("archive path %q escapes extraction root", name)
	}
	return dest, nil
}

// ensureNoSymlinkParents rejects extraction through an existing symlinked
// parent. A malicious archive could otherwise create one symlink entry and use
// it to write subsequent regular files outside the restore root.
func ensureNoSymlinkParents(base, name string) error {
	clean, err := SanitizeArchivePath(name)
	if err != nil {
		return err
	}
	parts := strings.Split(clean, "/")
	current := base
	for _, part := range parts[:len(parts)-1] {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to restore %q through symlinked directory %q", name, current)
		}
		if !info.IsDir() {
			return fmt.Errorf("refusing to restore %q through non-directory %q", name, current)
		}
	}
	return nil
}

// validateSymlinkTarget requires a relative target that stays inside the same
// archive root. Restore never creates links pointing outside the restored tree.
func validateSymlinkTarget(entryName, target string) error {
	if target == "" {
		return errors.New("symlink target is empty")
	}
	if strings.ContainsRune(target, 0) {
		return errors.New("symlink target contains NUL")
	}
	if strings.ContainsRune(target, '\\') {
		return fmt.Errorf("symlink target %q contains a backslash", target)
	}
	if strings.HasPrefix(target, "/") || filepath.IsAbs(target) {
		return fmt.Errorf("symlink target %q is absolute", target)
	}
	clean, err := SanitizeArchivePath(entryName)
	if err != nil {
		return err
	}
	// Resolve the link relative to its own directory. path.Clean collapses
	// ".." so an escaping target is visible here. Links must also stay inside
	// the same top-level archive root as the entry that owns them, which keeps
	// a repository link from pointing into the database or Lore data tree.
	resolved := path.Clean(path.Join(path.Dir(clean), target))
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return fmt.Errorf("symlink target %q escapes the archive root", target)
	}
	entryRoot := clean
	if i := strings.IndexByte(entryRoot, '/'); i >= 0 {
		entryRoot = entryRoot[:i]
	}
	resolvedRoot := resolved
	if i := strings.IndexByte(resolvedRoot, '/'); i >= 0 {
		resolvedRoot = resolvedRoot[:i]
	}
	if resolvedRoot != entryRoot {
		return fmt.Errorf("symlink target %q escapes its storage root", target)
	}
	return nil
}
