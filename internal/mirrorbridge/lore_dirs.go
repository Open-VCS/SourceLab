package mirrorbridge

import (
	"errors"
	"path"
)

var ErrLoreDirectoryConflict = errors.New("incoming file conflicts with an existing empty Lore directory")

// validateLoreDirectories checks explicit parent relationships as well as
// lexical, case, normalization, and file-versus-directory aliases. Git's
// stricter implicit-directory rules do not apply to native empty folders.
func validateLoreDirectories(files, dirs []string) error {
	known := make(map[string]bool, len(dirs))
	parents := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		if known[dir] {
			return errors.New("duplicate native directory")
		}
		known[dir] = true
	}
	for _, names := range [][]string{dirs, files} {
		for _, name := range names {
			if parent := path.Dir(name); parent != "." {
				if !known[parent] {
					return errors.New("missing native parent directory")
				}
				parents[parent] = true
			}
		}
	}
	// Parent directories are validated through their children. Empty leaves
	// must be supplied explicitly to the path validator to check aliases too.
	all := append([]string(nil), files...)
	for _, dir := range dirs {
		if !parents[dir] {
			all = append(all, dir)
		}
	}
	return validatePaths(all)
}

func loreEmptyLeaves(files []File, dirs []string) []string {
	parents := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		parents[path.Dir(dir)] = true
	}
	for _, file := range files {
		parents[path.Dir(file.Path)] = true
	}
	var leaves []string
	for _, dir := range dirs {
		if !parents[dir] {
			leaves = append(leaves, dir)
		}
	}
	return leaves
}

func validatePreservedDirectories(files []File, dirs []string) error {
	paths := make([]string, 0, len(files)+len(dirs))
	active := map[string]bool{}
	for _, f := range files {
		paths = append(paths, f.Path)
		for parent := path.Dir(f.Path); parent != "."; parent = path.Dir(parent) {
			active[parent] = true
		}
	}
	for _, dir := range dirs {
		// A former empty directory can acquire files without a conflict.
		if !active[dir] {
			paths = append(paths, dir)
		}
	}
	if err := validatePaths(paths); err != nil {
		return ErrLoreDirectoryConflict
	}
	return nil
}
