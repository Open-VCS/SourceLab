package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func TestStartScheduledBackupsWithoutConfiguration(t *testing.T) {
	var out bytes.Buffer
	stop := startScheduledBackups(context.Background(), config{}, &out)
	stop()
	if out.Len() != 0 {
		t.Fatalf("configuration-free startup tried to schedule a backup: %q", out.String())
	}
}

func TestScheduledBackupCLIFailsClosedWhileServiceLockHeld(t *testing.T) {
	dir := t.TempDir()
	cfg := config{configurationPath: filepath.Join(dir, "versionlab.toml")}
	manager, err := instanceconfig.Open(cfg.configurationPath, instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	cfg.configuration = manager
	var out bytes.Buffer
	if err := cmdScheduledBackup(context.Background(), cfg, []string{"due"}, &out); err != nil || strings.TrimSpace(out.String()) != "not-due" {
		t.Fatalf("disabled schedule due: %q %v", out.String(), err)
	}
	if err := cmdScheduledBackup(context.Background(), cfg, []string{"run"}, &out); err == nil {
		t.Fatal("offline acknowledgement was not required")
	}
	unlock, err := lockServingBackup(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := cmdScheduledBackup(context.Background(), cfg, []string{"run", "--offline"}, &out); err == nil || !strings.Contains(err.Error(), "running") {
		t.Fatalf("offline backup was not fenced from running service: %v", err)
	}
	if _, err := os.Stat(cfg.configurationPath + ".backup-status.json"); !os.IsNotExist(err) {
		t.Fatal("rejected CLI attempts wrote a journal")
	}
}

func TestFullBackupRetentionReadsPersistedConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	env := func(string) (string, bool) { return "", false }
	cfg := config{configurationPath: path}
	open := func(getenv func(string) (string, bool)) {
		t.Helper()
		m, err := instanceconfig.Open(path, instanceconfig.Options{Getenv: getenv})
		if err != nil {
			t.Fatal(err)
		}
		cfg.configuration = m
	}
	open(env)
	if got := scheduledBackup(cfg).Policy.FullKeep; got != 0 {
		t.Fatalf("default must not rotate existing archives, got %d", got)
	}
	const key = "backups.full_keep"
	update := func(value string) error {
		_, err := cfg.configuration.Update(cfg.configuration.Snapshot().Revision, map[string]json.RawMessage{key: json.RawMessage(value)})
		return err
	}
	if err := update("-1"); err == nil {
		t.Fatal("negative retention accepted")
	}
	if err := update("7"); err != nil {
		t.Fatal(err)
	}
	if got := scheduledBackup(cfg).Policy.FullKeep; got != 7 {
		t.Fatalf("retention did not apply without restart: %d", got)
	}
	open(func(key string) (string, bool) { return "3", key == "VERSIONLAB_BACKUPS_FULL_KEEP" })
	if got := scheduledBackup(cfg).Policy.FullKeep; got != 3 {
		t.Fatalf("environment override did not win: %d", got)
	}
	open(env)
	if got := scheduledBackup(cfg).Policy.FullKeep; got != 7 {
		t.Fatalf("saved retention did not survive reopen: %d", got)
	}
}
