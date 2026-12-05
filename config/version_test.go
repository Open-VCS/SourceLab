package config

import (
	"strings"
	"testing"
)

func TestLoreVersionIsSingleValue(t *testing.T) {
	version := LoreVersion()
	if version == "" {
		t.Fatal("config/lore.version must pin an official Lore version")
	}
	if strings.ContainsAny(version, " \t\r\n") {
		t.Fatalf("config/lore.version must contain a single version, got %q", version)
	}
}
