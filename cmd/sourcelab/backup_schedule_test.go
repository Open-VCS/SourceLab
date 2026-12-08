package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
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
	cfg := config{configurationPath: filepath.Join(dir, "sourcelab.toml")}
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
