// Package config exposes repository-level release pins shared by the
// application and build tooling.
package config

import (
	_ "embed"
	"strings"
)

// loreVersion holds the official Lore release pinned in config/lore.version.
//
//go:embed lore.version
var loreVersion string

// LoreVersion reports the official Lore version VersionLab is built against.
func LoreVersion() string {
	return strings.TrimSpace(loreVersion)
}
