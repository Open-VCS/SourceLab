package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/backup"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
)

func TestOperationalLogLiveFormatAndRedaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sourcelab.toml")
	manager, err := instanceconfig.Open(path, instanceconfig.Options{
		Getenv:   func(string) (string, bool) { return "", false },
		Validate: instanceconfig.ValidateRuntime,
	})
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	events := newOperationalLog(config{configuration: manager}, &log)
	events.loreReady(false)
	if got := log.String(); got != "sourcelab: Lore ready (plaintext)\n" {
		t.Fatalf("default must remain plain text: %q", got)
	}
	if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{"logging.format": json.RawMessage(`"yaml"`)}); err == nil {
		t.Fatal("accepted unsupported format")
	}
	change := func(format string) {
		t.Helper()
		value, _ := json.Marshal(format)
		if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{"logging.format": value}); err != nil {
			t.Fatal(err)
		}
	}
	change("json")
	const private = "https://alice:private-password@example.test/private/path"
	log.Reset()
	events.databaseBackup(false, false, nil) // Not due must not report a completed backup.
	if log.Len() != 0 {
		t.Fatal("inactive backup emitted an outcome")
	}
	events.databaseBackup(true, true, fmt.Errorf("%s: %w", private, os.ErrPermission))
	events.loreStartFailed(fmt.Errorf("%s: %w", private, context.DeadlineExceeded))
	events.mirrorFailed(private, mirrorbridge.LoreStageDiagnostic{})
	events.mirrorFailed("git_tls_failed", mirrorbridge.LoreStageDiagnostic{})
	events.mirrorFailed("local_publish_candidate_failed", mirrorbridge.LoreStageDiagnostic{})
	events.mirrorFailed("local_publish_candidate_pin_failed", mirrorbridge.LoreStageDiagnostic{})
	events.mirrorFailed("local_publish_candidate_stage_failed", mirrorbridge.LoreStageDiagnostic{})
	events.mirrorFailed("local_publish_candidate_fs_failed", mirrorbridge.LoreStageDiagnostic{})
	events.mirrorFailed("local_publish_candidate_fs_denied", mirrorbridge.LoreStageDiagnostic{})
	events.mirrorFailed("local_publish_candidate_fs_full", mirrorbridge.LoreStageDiagnostic{})
	events.mirrorFailed("local_publish_candidate_lore_stage_failed", mirrorbridge.LoreStageDiagnostic{Code: -1, CaseRename: true})
	events.mirrorFailed("local_publish_candidate_commit_failed", mirrorbridge.LoreStageDiagnostic{})
	events.mirrorFailed("local_publish_candidate_verify_failed", mirrorbridge.LoreStageDiagnostic{})
	events.mirrorFailed("local_publish_push_unconfirmed", mirrorbridge.LoreStageDiagnostic{})
	events.mirrorFailed("local_publish_unverified", mirrorbridge.LoreStageDiagnostic{})
	events.workerUnavailable(false)
	events.stopped(errors.New(private))
	if strings.Contains(log.String(), private) || strings.Contains(log.String(), "private-password") {
		t.Fatal("operational logger emitted untrusted content")
	}
	records := parseOperationalEvents(t, log.String())
	if !strings.Contains(log.String(), `"lore_error_code":-1`) {
		t.Fatal("native stage error code missing")
	}
	for _, expected := range []struct{ event, key, value string }{
		{"backup.finished", "reason", "permission_denied"},
		{"backup.finished", "outcome", "error"},
		{"lore.start_failed", "reason", "timeout"},
		{"mirror.run_failed", "reason", "sync_failed"},
		{"mirror.run_failed", "reason", "git_tls_failed"},
		{"mirror.run_failed", "reason", "local_publish_candidate_failed"},
		{"mirror.run_failed", "reason", "local_publish_candidate_pin_failed"},
		{"mirror.run_failed", "reason", "local_publish_candidate_stage_failed"},
		{"mirror.run_failed", "reason", "local_publish_candidate_fs_failed"},
		{"mirror.run_failed", "reason", "local_publish_candidate_fs_denied"},
		{"mirror.run_failed", "reason", "local_publish_candidate_fs_full"},
		{"mirror.run_failed", "reason", "local_publish_candidate_commit_failed"},
		{"mirror.run_failed", "reason", "local_publish_candidate_lore_stage_failed"},
		{"mirror.run_failed", "lore_stage_reason", "case_rename"},
		{"mirror.run_failed", "reason", "local_publish_candidate_verify_failed"},
		{"mirror.run_failed", "reason", "local_publish_push_unconfirmed"},
		{"mirror.run_failed", "reason", "local_publish_unverified"},
		{"worker.state_unavailable", "component", "webhook"},
		{"service.stopped", "outcome", "failed"},
	} {
		if !findOperationalEvent(records, expected.event, expected.key, expected.value) {
			t.Errorf("missing %s %s=%s", expected.event, expected.key, expected.value)
		}
	}
	for _, record := range records {
		for _, name := range []string{"time", "level", "msg", "event"} {
			if value, ok := record[name].(string); !ok || value == "" {
				t.Fatalf("missing slog field %s", name)
			}
		}
	}
	change("text")
	log.Reset()
	events.databaseBackup(false, true, nil)
	if log.String() != "sourcelab: scheduled database backup verified\n" {
		t.Fatal("live format change did not restore text")
	}
}

func TestOperationalLoggingWithOfficialLoreAndScheduledBackup(t *testing.T) {
	cli, native := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if cli == "" || native == "" {
		t.Skip("set SOURCELAB_TEST_LORE and SOURCELAB_TEST_LORESERVER to official binaries")
	}
	root := t.TempDir()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	baseURL := "http://" + l.Addr().String()
	path := filepath.Join(root, "sourcelab.toml")
	t.Setenv("SOURCELAB_CONFIG_FILE", path)
	t.Setenv("SOURCELAB_LOG_FORMAT", "")
	t.Setenv("SOURCELAB_CONTAINER_DEFAULTS", "")
	fixture := fmt.Sprintf(`[server]
bind_address = %q
public_url = %q
[database]
url = %q
[lore]
cli_binary = %q
server_binary = %q
bind_host = "127.0.0.1"
data_root = %q
port = %d
health_port = %d
[repositories]
root = %q
[security]
signing_key_directory = %q
[logging]
format = "json"
[backups]
enabled = false
[database_backups]
enabled = true
daily_utc = "00:00"
`, l.Addr().String(), baseURL, "sqlite://"+filepath.Join(root, "disposable.db"), cli, native, filepath.Join(root, "native"),
		freePort(t), freePort(t), filepath.Join(root, "repo"), root)
	if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadPersistentConfig()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var log lockedBuffer
	done := make(chan struct{})
	var serveErr error
	go func() {
		defer close(done)
		serveErr = serve(ctx, cfg, serveOptions{listener: l, stdout: io.Discard, stderr: &log})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Error("server failed to stop")
		}
	})
	client := &http.Client{Timeout: 3 * time.Second}
	for deadline := time.Now().Add(30 * time.Second); ; {
		snapshot := log.String()
		if strings.Contains(snapshot, `"event":"backup.finished"`) && strings.Contains(snapshot, `"outcome":"verified"`) {
			break
		}
		select {
		case <-done:
			t.Fatalf("serve exited before the backup: %v\n%s", serveErr, log.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("backup did not finish:\n%s", log.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	reply, err := client.Get(baseURL + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	_ = reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		t.Fatalf("actual readiness returned %d", reply.StatusCode)
	}
	cancel()
	select {
	case <-done:
		if serveErr != nil {
			t.Fatal(serveErr)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("serve did not shut down")
	}
	events := parseOperationalEvents(t, log.String())
	for _, expected := range []struct{ event, key, value string }{
		{"lore.ready", "transport", "plaintext"},
		{"backup.finished", "outcome", "verified"},
		{"backup.finished", "kind", "independent_database"},
		{"service.stopped", "outcome", "clean"},
	} {
		if !findOperationalEvent(events, expected.event, expected.key, expected.value) {
			t.Errorf("actual server missing %s %s=%s", expected.event, expected.key, expected.value)
		}
	}
	if !strings.Contains(log.String(), "lore: ") {
		t.Fatal("official child output was not separately forwarded")
	}
	for _, event := range events {
		encoded, _ := json.Marshal(event)
		if strings.Contains(string(encoded), root) || strings.Contains(string(encoded), baseURL) {
			t.Fatal("path or URL leaked into structured event")
		}
	}
	dir := filepath.Join(root, databaseBackupFolder)
	archives, err := filepath.Glob(filepath.Join(dir, "*.tar.gz"))
	if err != nil || len(archives) != 1 {
		t.Fatalf("verified event without exactly one archive: %d, %v", len(archives), err)
	}
	if manifest, err := backup.Verify(t.Context(), archives[0]); err != nil || manifest.Scope != backup.ScopeDatabase {
		t.Fatalf("logged backup not independently verified: %v", err)
	}
}

func parseOperationalEvents(t *testing.T, output string) []map[string]any {
	t.Helper()
	var events []map[string]any
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("invalid JSON log line: %v", err)
		}
		events = append(events, event)
	}
	return events
}

func findOperationalEvent(events []map[string]any, event, key, value string) bool {
	for _, record := range events {
		if record["event"] == event && record[key] == value {
			return true
		}
	}
	return false
}
