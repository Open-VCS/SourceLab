package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	appconfig "github.com/Open-VCS/SourceLab/config"
	"github.com/Open-VCS/SourceLab/internal/backup"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func scheduledBackup(cfg config) backup.Schedule {
	values := cfg.configuration.Values()
	return backup.Schedule{
		Policy: backup.Policy{
			Enabled:            values["backups.enabled"].(bool),
			Mode:               backup.Mode(values["backups.mode"].(string)),
			FullKeep:           int(values["backups.full_keep"].(int64)),
			ResticPasswordFile: values["backups.restic_password_file"].(string),
			ResticB2Repository: values["backups.restic_b2_repository"].(string),
			ResticB2KeyFile:    values["backups.restic_b2_key_file"].(string),
			Scope:              backup.Scope(values["backups.scope"].(string)),
			Frequency:          values["backups.frequency"].(string),
			Weekday:            values["backups.weekday"].(string),
			MonthDay:           int(values["backups.month_day"].(int64)),
			DailyUTC:           values["backups.daily_utc"].(string),
			StorageRoot:        values["backups.storage_root"].(string),
			Destination:        values["backups.destination"].(string),
		},
		StateFile: cfg.configurationPath + ".backup-status.json",
		CreateOptions: backup.CreateOptions{
			CompressionFormat: backup.CompressionFormat(values["backups.full_compression"].(string)),
			CompressionLevel:  backup.CompressionLevel(values["backups.full_compression_level"].(string)),
			Roots:             backupRoots(cfg),
			PackageRoot:       cfg.packageRoot,
			PackageS3:         cfg.packageS3,
			DatabaseURL:       cfg.databaseURL,
			SourceLabVersion:  version,
			LoreVersion:       appconfig.LoreVersion(),
		},
	}
}

func startScheduledBackups(ctx context.Context, cfg config, stderr io.Writer) func() {
	if cfg.configuration == nil {
		return func() {}
	}
	events := newOperationalLog(cfg, stderr)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			op, cancel := context.WithTimeout(ctx, 4*time.Hour)
			schedule := scheduledBackup(cfg)
			ran, err := schedule.Try(op, time.Now(), backup.ScopeDatabase)
			cancel()
			if ctx.Err() == nil {
				events.databaseBackup(false, ran, err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}

// The identical config file mount (with its sibling lock) must be used by
// serve and the stopped-container runner. Do not unlink the lock file.
func lockServingBackup(cfg config) (func(), error) {
	if cfg.configurationPath == "" {
		return func() {}, nil
	}
	if err := os.MkdirAll(filepath.Dir(cfg.configurationPath), 0o700); err != nil {
		return nil, err
	}
	return backup.LockShared(cfg.configurationPath + ".backup-service.lock")
}

func cmdScheduledBackup(ctx context.Context, cfg config, args []string, stdout io.Writer) error {
	s := scheduledBackup(cfg)
	if len(args) == 1 && args[0] == "due" {
		due, err := s.Due(time.Now(), backup.ScopeFull)
		if err != nil {
			return err
		}
		if due {
			if err := s.Preflight(ctx, backup.ScopeFull); err != nil {
				return store.RedactDatabaseError(cfg.databaseURL, err)
			}
			fmt.Fprintln(stdout, "due")
		} else {
			fmt.Fprintln(stdout, "not-due")
		}
		return nil
	}
	if len(args) == 1 && args[0] == "status" {
		status, err := s.Status(time.Now())
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "scheduled backup: %s (%s)\n", status.Result, status.Runner)
		return nil
	}
	if len(args) != 2 || args[0] != "run" || args[1] != "--offline" {
		return fmt.Errorf("%w: scheduled-backup due | status | run --offline", errUsage)
	}
	if usesAWSLoreStorage(cfg) {
		return errAWSLoreFullBackup
	}
	unlock, err := backup.Lock(cfg.configurationPath + ".backup-service.lock")
	if errors.Is(err, backup.ErrBusy) {
		return errors.New("cannot run a full backup while SourceLab is running; stop the service and wait for Lore to exit")
	}
	if err != nil {
		return err
	}
	defer unlock()
	ran, err := s.Try(ctx, time.Now(), backup.ScopeFull)
	if err != nil {
		return store.RedactDatabaseError(cfg.databaseURL, err)
	}
	if ran {
		fmt.Fprintln(stdout, "verified")
	} else {
		fmt.Fprintln(stdout, "not-due")
	}
	return nil
}

func backupStatus(manager *instanceconfig.Manager) func(context.Context) (backup.ScheduleStatus, error) {
	if manager == nil {
		return nil
	}
	return func(_ context.Context) (backup.ScheduleStatus, error) {
		cfg := configFromManager(manager, manager.Path())
		return scheduledBackup(cfg).Status(time.Now())
	}
}
