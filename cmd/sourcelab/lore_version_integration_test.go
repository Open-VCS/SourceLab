package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	appconfig "github.com/Open-VCS/SourceLab/config"
)

func requirePinnedLoreTools(t *testing.T, cli, server string) {
	t.Helper()
	requireLoreFixtureVersion(t, cli, "lore", appconfig.LoreVersion())
	requireLoreFixtureVersion(t, server, "loreserver", appconfig.LoreVersion())
}

func requireLoreFixtureVersion(t *testing.T, binary, tool, version string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("%s fixture version command failed: %v", tool, err)
	}
	if !loreFixtureVersionMatches(string(output), tool, version) {
		t.Fatalf("expected official %s %s, got %q", tool, version, strings.TrimSpace(string(output)))
	}
}

// Lore's stable CLI builds may append a build identifier to --version.
// Match the requested tool and release, never a substring of another version.
func loreFixtureVersionMatches(output, tool, version string) bool {
	fields := strings.Fields(output)
	if len(fields) != 2 || fields[0] != tool {
		return false
	}
	stable, build, hasBuild := strings.Cut(fields[1], "+")
	return stable == version && (!hasBuild || (build != "" && !strings.Contains(build, "+")))
}

// The supplied Runner owns its CLI pin. Hosted mixed-version fixtures
// explicitly provide that verified binary rather than reusing the app's CLI.
func runnerLoreFixture(t *testing.T, hostCLI string) string {
	t.Helper()
	if runnerCLI := os.Getenv("SOURCELAB_TEST_RUNNER_LORE"); runnerCLI != "" {
		if !filepath.IsAbs(runnerCLI) {
			t.Fatal("SOURCELAB_TEST_RUNNER_LORE must name an absolute executable")
		}
		return runnerCLI
	}
	return hostCLI
}

func TestLoreFixtureVersionMatches(t *testing.T) {
	for _, test := range []struct {
		output, tool string
		want         bool
	}{
		{"lore 0.16.0+1234\n", "lore", true},
		{"loreserver 0.16.0\r\n", "loreserver", true},
		{"lore 0.16.0", "loreserver", false},
		{"lore 0.15.0+2910", "lore", false},
		{"lore 10.16.0", "lore", false},
		{"lore 0.16.0-rc.1", "lore", false},
		{"lore 0.16.0+", "lore", false},
		{"lore error from 0.16.0", "lore", false},
	} {
		if got := loreFixtureVersionMatches(test.output, test.tool, "0.16.0"); got != test.want {
			t.Errorf("loreFixtureVersionMatches(%q, %q) = %v, want %v", test.output, test.tool, got, test.want)
		}
	}
}
