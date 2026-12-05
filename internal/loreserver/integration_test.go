package loreserver

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests require the real official binary, for example:
//
//	SOURCELAB_TEST_LORESERVER=/tmp/loreserver-v0.15.0/loreserver \
//	SOURCELAB_TEST_LORE=/tmp/lore-v0.15.0/lore \
//	go test ./internal/loreserver -run TestOfficial -v
func officialBinary(t *testing.T) string {
	t.Helper()
	binary := os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" {
		t.Skip("set SOURCELAB_TEST_LORESERVER to the official v0.15.0 loreserver")
	}
	return binary
}

func testConfig(t *testing.T) Config {
	t.Helper()
	return Config{
		Binary:                 officialBinary(t),
		DataRoot:               t.TempDir(),
		BindHost:               "127.0.0.1",
		PublicPort:             freeTCPPort(t),
		HealthPort:             freeTCPPort(t),
		ExpectedVersion:        DefaultExpectedVersion,
		ConnectionCloseTimeout: 5 * time.Second,
		RuntimeShutdownTimeout: 25 * time.Second,
		StartTimeout:           30 * time.Second,
		StopGrace:              40 * time.Second,
		RefreshInterval:        100 * time.Millisecond,
		LogWriter:              io.Discard,
		LogPrefix:              "loreserver-test: ",
	}
}

func TestOfficialLoreserverLifecycle(t *testing.T) {
	s, err := New(testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := s.Start(ctx); err != nil {
		t.Fatalf("start: %v\n%s", err, strings.Join(s.Logs(40), "\n"))
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), s.ShutdownTimeout())
		defer stopCancel()
		_ = s.Stop(stopCtx)
	})

	if err := s.Ready(ctx); err != nil {
		t.Fatalf("ready: %v\n%s", err, strings.Join(s.Logs(40), "\n"))
	}
	status := s.Status()
	if status.State != StateReady || status.Version != DefaultExpectedVersion || status.PID <= 0 {
		t.Fatalf("status = %+v", status)
	}
	if s.ShutdownTimeout() <= 30*time.Second {
		t.Fatalf("shutdown timeout = %s, want >30s", s.ShutdownTimeout())
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer stopCancel()
	if err := s.Stop(stopCtx); err != nil {
		t.Fatalf("stop: %v\n%s", err, strings.Join(s.Logs(40), "\n"))
	}
	if status := s.Status(); status.State != StateStopped || status.PID != 0 {
		t.Fatalf("stopped status = %+v", status)
	}
}

func TestOfficialLoreserverAuthenticatedProbeFailureFailsClosed(t *testing.T) {
	cfg := testConfig(t)
	cfg.RuntimeShutdownTimeout = time.Second
	cfg.ConnectionCloseTimeout = time.Second
	cfg.StopGrace = 5 * time.Second
	cfg.StartTimeout = 2 * time.Second
	cfg.ReadinessProbe = ReadinessProbeFunc(func(ctx context.Context, target ReadinessTarget) error {
		return fmt.Errorf("simulated denied native-client probe")
	})
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	err = s.Start(ctx)
	if err == nil || !strings.Contains(err.Error(), "authenticated readiness") {
		t.Fatalf("start error = %v, want authenticated readiness failure", err)
	}
	if status := s.Status(); status.State != StateFailed {
		t.Fatalf("state = %s, want failed", status.State)
	}
	if s.Err() == nil {
		t.Fatal("startup failure must be retained")
	}
}

func TestOfficialLoreserverUnexpectedExitFailsClosed(t *testing.T) {
	s, err := New(testConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := s.Start(ctx); err != nil {
		t.Fatalf("start: %v\n%s", err, strings.Join(s.Logs(40), "\n"))
	}
	t.Cleanup(func() { _ = s.Stop(context.Background()) })
	status := s.Status()

	process, err := os.FindProcess(status.PID)
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("child exit was not observed")
	}
	if err := s.Ready(ctx); err == nil {
		t.Fatal("ready must fail after an unexpected exit")
	}
	if s.Err() == nil {
		t.Fatal("unexpected exit must be reported")
	}
	if status := s.Status(); status.State != StateFailed {
		t.Fatalf("state = %s, want failed", status.State)
	}
}

func TestOfficialLoreNativeClientRoundTrip(t *testing.T) {
	binary := officialBinary(t)
	lore := os.Getenv("SOURCELAB_TEST_LORE")
	if lore == "" {
		t.Skip("set SOURCELAB_TEST_LORE to the official v0.15.0 CLI")
	}
	cfg := testConfig(t)
	cfg.Binary = binary
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := s.Start(ctx); err != nil {
		t.Fatalf("start: %v\n%s", err, strings.Join(s.Logs(40), "\n"))
	}
	t.Cleanup(func() { _ = s.Stop(context.Background()) })

	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	remote := fmt.Sprintf("lore://%s/%s", s.GRPCAddress(), "native-round-trip")

	runLore(t, lore, root, work, "repository", "create", remote)
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("native client\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runLore(t, lore, root, work, "--repository", work, "stage", "--scan", ".")
	runLore(t, lore, root, work, "--repository", work, "commit", "initial")
	runLore(t, lore, root, work, "--repository", work, "push")

	clone := filepath.Join(root, "clone")
	runLore(t, lore, root, root, "clone", remote, clone)
	content, err := os.ReadFile(filepath.Join(clone, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "native client\n" {
		t.Fatalf("cloned content = %q", content)
	}
}

func runLore(t *testing.T, binary, home, dir string, args ...string) {
	t.Helper()
	command := exec.Command(binary, args...)
	command.Dir = dir
	command.Env = append(os.Environ(),
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("lore %s: %v\n%s", strings.Join(args, " "), err, output)
	}
}

func freeTCPPort(t *testing.T) uint16 {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return uint16(listener.Addr().(*net.TCPAddr).Port)
}

type testLogWriter struct{ t *testing.T }

func (w testLogWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}
