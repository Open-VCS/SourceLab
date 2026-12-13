package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type loopbackB2Runner struct {
	tool     string
	endpoint string
	ca       string
}

func (r loopbackB2Runner) LookPath(name string) (string, error) {
	if name == "restic" {
		return r.tool, nil
	}
	return execRunner{}.LookPath(name)
}

func (r loopbackB2Runner) Run(ctx context.Context, name string, args, env []string, in io.Reader, out, errout io.Writer) error {
	if name != "restic" {
		return execRunner{}.Run(ctx, name, args, env, in, out, errout)
	}
	args = slices.Clone(args)
	repo := slices.Index(args, "--repo")
	if repo == -1 || repo+1 >= len(args) || args[repo+1] != testB2Repository {
		return fmt.Errorf("expected exact production B2 repository, got %q", args)
	}
	// The app must use the official B2 destination. Override only DNS/TLS
	// routing at the test boundary; all SDK behavior is from real restic.
	args[repo+1] = "s3:" + r.endpoint + "/private-test/sourcelab"
	args = append([]string{"--cacert", r.ca}, args...)
	return (execRunner{isolated: true}).Run(ctx, r.tool, args, env, in, out, errout)
}

func TestResticB2IncrementalS3RoundTrip(t *testing.T) {
	endpoint := os.Getenv("SOURCELAB_TEST_RESTIC_B2_ENDPOINT")
	if endpoint == "" {
		t.Skip("requires a disposable HTTPS object store; run scripts/test-restic-b2.sh")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() != "127.0.0.1" || parsed.User != nil ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		t.Fatal("restic integration only permits a local HTTPS endpoint")
	}

	s := b2Fixture(t)
	s.Policy.Scope = ScopeFull
	runner := loopbackB2Runner{os.Getenv("SOURCELAB_TEST_RESTIC"), endpoint, os.Getenv("SOURCELAB_TEST_RESTIC_B2_CA")}
	s.CreateOptions.Runner = runner
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	actualData := []struct{ path, value string }{
		{filepath.Join(s.CreateOptions.Roots[0].Path, "workspace.txt"), "workspace content\n"},
		{filepath.Join(s.CreateOptions.Roots[1].Path, "store.txt"), "Lore native store content\n"},
	}
	for _, item := range actualData {
		if err := os.WriteFile(item.path, []byte(item.value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, args, env, err := s.incrementalSettings(testB2Repository)
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Run(ctx, "restic", append(args, "init"), env, nil, os.Stdout, os.Stderr); err != nil {
		t.Fatal(err)
	}
	if err := s.Preflight(ctx, ScopeFull); err != nil {
		t.Fatal(err)
	}
	if ran, err := s.Try(ctx, testSlot, ScopeFull); !ran || err != nil {
		t.Fatalf("scheduled backup: ran=%v err=%v", ran, err)
	}
	status, err := s.Status(testSlot)
	if err != nil || status.Result != "verified" || !validSnapshotID(status.Archive) {
		t.Fatalf("expected verified remote snapshot: %+v %v", status, err)
	}
	dest := t.TempDir()
	if err := runner.Run(ctx, "restic", append(args, "restore", status.Archive, "--target", dest, "--verify"), env, nil, os.Stdout, os.Stderr); err != nil {
		t.Fatal(err)
	}
	extracted := func(path string) string { return filepath.Join(dest, strings.TrimPrefix(path, "/")) }
	for _, item := range actualData {
		got, err := os.ReadFile(extracted(item.path))
		if err != nil || string(got) != item.value {
			t.Fatalf("failed to restore %q: %v", item.path, err)
		}
	}
	stage := extracted(s.StateFile + ".restic-stage")
	meta, err := os.ReadFile(filepath.Join(stage, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest incrementalSnapshot
	if err := json.Unmarshal(meta, &manifest); err != nil || manifest.Scope != ScopeFull {
		t.Fatalf("could not read restored manifest: %+v %v", manifest, err)
	}
	assertBackupDB(t, filepath.Join(stage, manifest.DatabaseFile), "first")

	// A different signing key cannot open existing objects. The helper
	// disallows unauthenticated access and doesn't report URLs/secret values.
	if err := os.WriteFile(s.Policy.ResticB2KeyFile, []byte(strings.Replace(testB2Key, "sample-private-key", "wrong-private-key", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Preflight(ctx, ScopeFull); err == nil || !strings.Contains(err.Error(), "initialized restic repository") {
		t.Fatalf("invalid signing key should fail preflight, got %v", err)
	}
}
