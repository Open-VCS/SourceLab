package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	appconfig "github.com/Open-VCS/VersionLab/config"
)

// Reuse the isolated stock-Lore service used by the mixed load drill, but
// measure each navigation request in isolation with a larger sample count.
func TestStockLoreSourceNavigationBenchmark(t *testing.T) {
	if os.Getenv("VERSIONLAB_TEST_NAVIGATION") != "1" {
		t.Skip("opt in with scripts/test-source-navigation.sh")
	}
	cli, daemon := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	for _, binary := range []string{cli, daemon} {
		if !filepath.IsAbs(binary) {
			t.Fatal("supply absolute stock Lore binary paths")
		}
		out, err := exec.CommandContext(t.Context(), binary, "--version").CombinedOutput()
		if err != nil || !strings.Contains(string(out), " "+appconfig.LoreVersion()) {
			t.Fatal("use the stock Lore version pinned by VersionLab")
		}
		t.Logf("%s", strings.TrimSpace(string(out)))
	}
	d := startSourceLoadServer(t, cli, daemon)
	local, home := t.TempDir(), t.TempDir()
	mustNative := func(dir, token string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
		defer cancel()
		out, err := sourceLoadLore(ctx, cli, dir, home, d.ca, token, args...)
		if err != nil {
			t.Fatalf("fixture native %s: %v\n%s", args[0], err, out)
		}
		return out
	}
	token := d.owner.createManagedToken(t, "disposable-navigation-benchmark")
	const samples = 25
	for caseIndex, entries := range []int{32, 256, 1024} {
		t.Run(fmt.Sprintf("entries-%d", entries), func(t *testing.T) {
			slug := fmt.Sprintf("navigation-%d", entries)
			repo := d.create(t, slug)
			remote := d.loreURL + "/" + repo.Native
			if caseIndex == 0 {
				mustNative(local, token, "auth", "login", remote, "--token-type", "lore", "--auth-url", d.webURL, "--no-browser")
			}
			work := filepath.Join(local, slug)
			mustNative(local, "", "clone", remote, work)
			const readme = "# Navigation benchmark\n"
			if err := os.Mkdir(filepath.Join(work, "Content"), 0o700); err != nil {
				t.Fatal(err)
			}
			mirrorWrite(t, filepath.Join(work, "README.md"), []byte(readme))
			for i := range entries {
				path := filepath.Join("Content", fmt.Sprintf("Asset%04d.txt", i))
				mirrorWrite(t, filepath.Join(work, path), []byte(fmt.Sprintf("%s file %04d\n", slug, i)))
			}
			mustNative(work, "", "stage", "--scan", "Content")
			mustNative(work, "", "stage", "README.md")
			mustNative(work, "", "commit", "Synthetic navigation fixture")
			mustNative(work, "", "push")
			pin := mirrorField(t, mustNative(work, "", "--remote", "branch", "info", "main"), "branchInfo", "latestRemote")
			if len(pin) != 64 {
				t.Fatalf("invalid native revision: %q", pin)
			}
			api := "/api/v1/repos/" + repo.ID
			pinQuery := url.Values{"revision": {pin}}
			type listedTree struct {
				Entries          []struct{ Path, Kind string }
				Revision         string
				VerifiedRevision string `json:"verified_revision"`
			}
			verifyTree := func(body []byte, want map[string]string) error {
				var r listedTree
				if json.Unmarshal(body, &r) != nil || r.Revision != pin || r.VerifiedRevision != pin || len(r.Entries) != len(want) {
					return fmt.Errorf("tree did not return %d entries at the verified native revision", len(want))
				}
				seen := make(map[string]bool, len(want))
				for _, entry := range r.Entries {
					kind, expected := want[entry.Path]
					if !expected || kind != entry.Kind || seen[entry.Path] {
						return fmt.Errorf("unexpected or duplicate tree entry %q (%s)", entry.Path, entry.Kind)
					}
					seen[entry.Path] = true
				}
				return nil
			}
			wantContent := make(map[string]string, entries)
			for i := range entries {
				wantContent[fmt.Sprintf("Content/Asset%04d.txt", i)] = "file"
			}
			ops := []struct {
				name, path string
				check      func([]byte) error
			}{
				{"by-path", "/api/v1/repos/by-path/loadowner/" + slug, func(body []byte) error {
					var r struct{ ID, Slug string }
					if json.Unmarshal(body, &r) != nil || r.ID != repo.ID || r.Slug != slug {
						return fmt.Errorf("by-path did not resolve the fixture repository")
					}
					return nil
				}},
				{"root-tree", api + "/tree?" + pinQuery.Encode(), func(body []byte) error {
					return verifyTree(body, map[string]string{"README.md": "file", "Content": "dir"})
				}},
				{"readme", api + "/readme?" + pinQuery.Encode(), func(body []byte) error {
					var r struct{ Content, Path, Revision string }
					if json.Unmarshal(body, &r) != nil || r.Revision != pin || r.Path != "README.md" || r.Content != readme {
						return fmt.Errorf("README did not match the exact native revision")
					}
					return nil
				}},
				{"content-tree", api + "/tree?" + url.Values{"path": {"Content"}, "revision": {pin}}.Encode(), func(body []byte) error {
					return verifyTree(body, wantContent)
				}},
			}
			timings := make([][]time.Duration, len(ops))
			first := make([]time.Duration, len(ops))
			for round := 0; round <= samples; round++ {
				for i, op := range ops {
					ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
					start := time.Now()
					code, body, err := sourceLoadHTTP(ctx, d.owner, http.MethodGet, op.path, nil, 2<<20)
					elapsed := time.Since(start)
					cancel()
					if err != nil || code != http.StatusOK {
						t.Fatalf("%s round %d: HTTP %d: %v", op.name, round, code, err)
					}
					if err := op.check(body); err != nil {
						t.Fatalf("%s round %d: %v", op.name, round, err)
					}
					if round == 0 {
						first[i] = elapsed
					} else {
						timings[i] = append(timings[i], elapsed)
					}
				}
			}
			for i, op := range ops {
				latency := timings[i]
				slices.Sort(latency)
				t.Logf("entries=%d operation=%s first_us=%d repeat_n=%d p50_us=%d p95_us=%d",
					entries, op.name, first[i].Microseconds(), len(latency),
					latency[(50*len(latency)+99)/100-1].Microseconds(),
					latency[(95*len(latency)+99)/100-1].Microseconds())
			}
		})
		if t.Failed() {
			break
		}
	}
}
