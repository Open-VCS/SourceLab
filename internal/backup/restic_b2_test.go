package backup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testB2Repository = "s3:https://s3.us-west-002.backblazeb2.com/private-test/sourcelab"
const testB2Key = `{"key_id":"sample-access-id","application_key":"sample-private-key"}`
const testB2Snapshot = "3333333333333333333333333333333333333333333333333333333333333333"

func TestValidateResticB2Repository(t *testing.T) {
	for _, candidate := range []string{"", testB2Repository, "s3:https://s3.eu-central-003.backblazeb2.com/test00"} {
		if err := ValidateResticB2Repository(candidate); err != nil {
			t.Errorf("rejects %q: %v", candidate, err)
		}
	}
	for _, candidate := range []string{
		"/backups", "rclone:server:bucket", "s3:http://s3.us-west-002.backblazeb2.com/private-test",
		"s3:https://s3.us-west-002.backblazeb2.com.bad.example/private-test",
		"s3:https://s3.us-west-002.backblazeb2.com:444/private-test",
		"s3:https://s3.us-west-002.backblazeb2.com@bad.example/private-test",
		testB2Repository + "/..", testB2Repository + "/%2Fother", testB2Repository + "?proxy=1", testB2Repository + "\n",
	} {
		if err := ValidateResticB2Repository(candidate); err == nil {
			t.Errorf("accepted %q", candidate)
		}
	}
}

func b2Fixture(t *testing.T) Schedule {
	t.Helper()
	s := scheduleFixture(t)
	s.Policy.Mode = ModeIncremental
	s.Policy.StorageRoot = filepath.Join(filepath.Dir(s.StateFile), "does-not-exist")
	s.Policy.ResticB2Repository = testB2Repository
	s.Policy.ResticB2KeyFile = filepath.Join(filepath.Dir(s.StateFile), "key.json")
	s.Policy.ResticPasswordFile = filepath.Join(filepath.Dir(s.StateFile), "password")
	for _, file := range []struct{ path, data string }{
		{s.Policy.ResticB2KeyFile, testB2Key},
		{s.Policy.ResticPasswordFile, "snapshot-password\n"},
	} {
		if err := os.WriteFile(file.path, []byte(file.data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestResticB2KeyFileMustBePrivateAndOutsideSources(t *testing.T) {
	s := b2Fixture(t)
	ctx := context.Background()
	runner := &b2Probe{t: t}
	s.CreateOptions.Runner = runner
	if err := os.Chmod(s.Policy.ResticB2KeyFile, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Preflight(ctx, ScopeDatabase); err == nil || !strings.Contains(err.Error(), "owner-only") {
		t.Fatalf("incorrect key mode: %v", err)
	}
	if err := os.Chmod(s.Policy.ResticB2KeyFile, 0o600); err != nil {
		t.Fatal(err)
	}
	inSource := filepath.Join(s.CreateOptions.Roots[0].Path, "credential.json")
	if err := os.Rename(s.Policy.ResticB2KeyFile, inSource); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(inSource, s.Policy.ResticB2KeyFile); err != nil {
		t.Fatal(err)
	}
	if err := s.Preflight(ctx, ScopeDatabase); err == nil || !strings.Contains(err.Error(), "outside backup source") {
		t.Fatalf("credential inside an archived source: %v", err)
	}
	s.Policy.Mode = ModeFull
	if err := s.Preflight(ctx, ScopeDatabase); err == nil || !strings.Contains(err.Error(), "requires incremental") {
		t.Fatalf("B2 tar not rejected: %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("invalid configuration reached restic: %v", runner.calls)
	}
}

type b2Probe struct {
	t              *testing.T
	calls          []string
	brokenReadback bool
}

func (p *b2Probe) LookPath(name string) (string, error) { return name, nil }

func (p *b2Probe) Run(_ context.Context, name string, args, env []string, _ io.Reader, out, errout io.Writer) error {
	p.t.Helper()
	wantArgs := []string{"--no-cache", "--repo", testB2Repository, "-o", "s3.region=us-west-002", "-o", "s3.bucket-lookup=path"}
	if name != "restic" || len(args) <= len(wantArgs) || !slices.Equal(args[:len(wantArgs)], wantArgs) {
		p.t.Fatalf("incorrect child process: %q %q", name, args)
	}
	if !slices.Contains(env, "AWS_ACCESS_KEY_ID=sample-access-id") || !slices.Contains(env, "AWS_SECRET_ACCESS_KEY=sample-private-key") || errout != io.Discard {
		p.t.Fatal("credentials or stderr were not isolated to the restic command")
	}
	cmd := args[len(wantArgs)]
	p.calls = append(p.calls, cmd)
	switch cmd {
	case "cat":
		return nil
	case "backup":
		_, err := fmt.Fprintf(out, "{\"message_type\":\"summary\",\"snapshot_id\":%q}\n", testB2Snapshot)
		return err
	case "dump":
		if p.brokenReadback {
			return errors.New("read-back interrupted")
		}
		return nil
	default:
		p.t.Fatalf("unexpected restic operation: %q", cmd)
		return nil
	}
}

func TestResticB2SubprocessEnvironmentIsExplicit(t *testing.T) {
	s := b2Fixture(t)
	t.Setenv("AWS_SESSION_TOKEN", "unrelated-token")
	t.Setenv("DB_PASSWORD", "unrelated-database-password")
	t.Setenv("HTTPS_PROXY", "https://unrelated-proxy.invalid")
	// Use a fake PATH entry for the prerequisite check, then execute env itself
	// through the production runner to inspect its actual child environment.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "restic"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	runner, _, env, err := s.incrementalSettings(testB2Repository)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runner.Run(context.Background(), "env", nil, env, nil, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"AWS_SESSION_TOKEN=", "DB_PASSWORD=", "HTTPS_PROXY=", "PATH="} {
		if strings.Contains(out.String(), key) {
			t.Fatalf("child inherited %s", key)
		}
	}
	if !strings.Contains(out.String(), "AWS_ACCESS_KEY_ID=sample-access-id\n") {
		t.Fatal("child did not receive the explicit backup key")
	}
}

func TestScheduledB2IncrementalBackupDoesNotRequireLocalBackupMount(t *testing.T) {
	ctx := context.Background()
	for _, scope := range []Scope{ScopeDatabase, ScopeFull} {
		t.Run(string(scope), func(t *testing.T) {
			s := b2Fixture(t)
			s.Policy.Scope = scope
			runner := &b2Probe{t: t}
			s.CreateOptions.Runner = runner
			if err := s.Preflight(ctx, scope); err != nil {
				t.Fatal(err)
			}
			if ran, err := s.Try(ctx, testSlot, scope); !ran || err != nil {
				t.Fatalf("attempt = %v: %v", ran, err)
			}
			verified, err := s.Status(testSlot)
			if err != nil || verified.Result != "verified" || verified.Archive != testB2Snapshot {
				t.Fatalf("invalid verified state: %+v, %v", verified, err)
			}
			runner.brokenReadback = true
			next := testSlot.AddDate(0, 0, 1)
			if ran, err := s.Try(ctx, next, scope); !ran || err == nil {
				t.Fatalf("unreadable remote backup considered successful: %v %v", ran, err)
			}
			state, err := s.Status(next)
			if err != nil || state.Result != "failed" || state.LastSuccessAt == nil ||
				!state.LastSuccessAt.Equal(*verified.LastSuccessAt) || state.Archive != verified.Archive {
				t.Fatalf("failed read-back lost previous verified snapshot: %+v, %v", state, err)
			}
			if !slices.Equal(runner.calls, []string{"cat", "backup", "dump", "backup", "dump"}) {
				t.Fatalf("unexpected restic operations: %v", runner.calls)
			}
		})
	}
}
