package mirrorconfig

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const catalogueDirectory = "mirror-manifests"

func catalogueFilename(s string) bool {
	return len(s) <= 255 && len(s) > len(".toml") && !strings.HasPrefix(s, ".") &&
		strings.HasSuffix(s, ".toml") && pathSegment.MatchString(s)
}

// ValidateSelection also accepts legacy absolute paths selected by the host.
func ValidateSelection(selection string) error {
	if selection != "" && !catalogueFilename(selection) && !absolutePath(selection) {
		return errors.New("use a .toml filename, an absolute path on the host, or blank")
	}
	return nil
}

func ValidateWebSelection(configPath, selection string) error {
	if selection == "" {
		return nil
	}
	if !catalogueFilename(selection) {
		return errors.New("enter just the .toml filename from the mirror-manifests folder next to the instance configuration")
	}
	_, err := LoadSelection(configPath, selection)
	return err
}

// LoadSelection confines web-selectable catalogues to a dedicated operator
// directory. Absolute server-side settings keep their existing semantics.
func LoadSelection(configPath, selection string) (*Config, error) {
	if filepath.IsAbs(selection) {
		return Load(selection)
	}
	if !catalogueFilename(selection) {
		return nil, fmt.Errorf("%w: expected a .toml filename", ErrManifest)
	}
	parent, err := filepath.Abs(filepath.Dir(configPath))
	if err != nil {
		return nil, ErrManifest
	}
	cfgRoot, err := os.OpenRoot(parent)
	if err != nil {
		return nil, fmt.Errorf("%w: instance configuration directory is unavailable", ErrManifest)
	}
	defer cfgRoot.Close()
	info, err := cfgRoot.Lstat(catalogueDirectory)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%w: mirror-manifests must be a real directory next to the instance configuration", ErrManifest)
	}
	catalogues, err := cfgRoot.OpenRoot(catalogueDirectory)
	if err != nil {
		return nil, fmt.Errorf("%w: mirror-manifests is unavailable", ErrManifest)
	}
	defer catalogues.Close()
	current, err := catalogues.Stat(".")
	if err != nil || !os.SameFile(info, current) {
		return nil, fmt.Errorf("%w: mirror-manifests changed while opening it", ErrManifest)
	}
	data, err := readRegularWith(selection, maxManifest, catalogues.Lstat, catalogues.Open)
	if err != nil {
		return nil, fmt.Errorf("%w: file must exist in mirror-manifests, be regular, and be at most 256 KiB", ErrManifest)
	}
	return decode(data, filepath.Join(parent, catalogueDirectory, selection))
}
