package workflowpolicy

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type actionReference struct {
	Uses string `yaml:"uses"`
}

type workflow struct {
	Jobs map[string]struct {
		actionReference `yaml:",inline"`
		Steps           []actionReference `yaml:"steps"`
	} `yaml:"jobs"`
}

func immutableReference(value string) bool {
	if strings.HasPrefix(value, "./") {
		return true // uses source from this checkout
	}
	source, pin, ok := strings.Cut(value, "@")
	if !ok || source == "" {
		return false
	}
	length := 40
	if strings.HasPrefix(source, "docker://") {
		if !strings.HasPrefix(pin, "sha256:") {
			return false
		}
		pin = strings.TrimPrefix(pin, "sha256:")
		length = 64
	}
	if len(pin) != length || pin == strings.Repeat("0", length) {
		return false
	}
	_, err := hex.DecodeString(pin)
	return err == nil
}

// Third-party code run by Actions must be immutable and reviewable in a pin
// update. Local actions and local reusable workflows are part of the checkout.
func TestGitHubWorkflowDependenciesArePinned(t *testing.T) {
	dir := filepath.Join("..", "..", ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	workflows, references := 0, 0
	for _, entry := range entries {
		file := entry.Name()
		ext := filepath.Ext(file)
		if entry.IsDir() || ext != ".yml" && ext != ".yaml" {
			continue
		}
		workflows++
		t.Run(file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil {
				t.Fatal(err)
			}
			var plan workflow
			if err := yaml.Unmarshal(data, &plan); err != nil {
				t.Fatal(err)
			}
			if len(plan.Jobs) == 0 {
				t.Fatal("workflow has no jobs")
			}
			for job, body := range plan.Jobs {
				if body.Uses != "" {
					references++
				}
				if body.Uses != "" && !immutableReference(body.Uses) {
					t.Errorf("%s: pin reusable workflow %q to its full commit SHA", job, body.Uses)
				}
				for i, step := range body.Steps {
					if step.Uses != "" {
						references++
					}
					if step.Uses != "" && !immutableReference(step.Uses) {
						t.Errorf("%s step %d: pin %q to its full commit SHA or OCI SHA-256 digest", job, i+1, step.Uses)
					}
				}
			}
		})
	}
	if workflows == 0 || references == 0 {
		t.Fatal("no GitHub workflow dependencies checked")
	}
}

func TestImmutableReference(t *testing.T) {
	for _, tc := range []struct {
		ref string
		ok  bool
	}{
		{"actions/checkout@" + strings.Repeat("a", 40), true},
		{"vendor/repo/.github/workflows/release.yml@" + strings.Repeat("b", 40), true},
		{"./.github/workflows/release.yml", true},
		{"docker://alpine@sha256:" + strings.Repeat("a", 64), true},
		{"actions/checkout@v5", false},
		{"vendor/workflow@main", false},
		{"actions/checkout@aab1", false},
		{"actions/checkout@" + strings.Repeat("0", 40), false},
		{"docker://alpine:latest", false},
		{"docker://alpine@" + strings.Repeat("a", 40), false},
	} {
		if got := immutableReference(tc.ref); got != tc.ok {
			t.Errorf("%q: got %t, want %t", tc.ref, got, tc.ok)
		}
	}
}
