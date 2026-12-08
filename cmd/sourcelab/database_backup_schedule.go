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

const databaseBackupFolder = "database-backups"
const databaseBackupStatusSuffix = ".database-backup-status.json"

func independentDatabaseBackup(cfg config) (backup.Schedule, bool, error) {
	values := cfg.configuration.Values()
	root := values["database_backups.storage_root"].(string)
	isDefault := root == ""
	if isDefault {
		var err error
		root, err = filepath.Abs(filepath.Join(filepath.Dir(cfg.configurationPath), databaseBackupFolder))
		if err != nil {
			return backup.Schedule{}, false, errors.New("cannot resolve the automatic database backup directory")
		}
	}
	schedule := backup.Schedule{
		ArchivePrefix: "sourcelab-sql",
		Policy: backup.Policy{
			Enabled:     values["database_backups.enabled"].(bool),
			Frequency:   values["database_backups.frequency"].(string),
			Weekday:     values["database_backups.weekday"].(string),
			MonthDay:    int(values["database_backups.month_day"].(int64)),
			FullKeep:    int(values["database_backups.full_keep"].(int64)),
			Mode:        backup.ModeFull,
			Scope:       backup.ScopeDatabase,
			DailyUTC:    values["database_backups.daily_utc"].(string),
			StorageRoot: root,
			Destination: values["database_backups.destination"].(string),
		},
		StateFile: cfg.configurationPath + databaseBackupStatusSuffix,
		CreateOptions: backup.CreateOptions{
			// Roots are used to reject storage overlaps; the scheduler strips
			// them before constructing a database-scoped archive.
			Roots:             backupRoots(cfg),
			PackageRoot:       cfg.packageRoot,
			CompressionFormat: backup.CompressionFormat(values["database_backups.full_compression"].(string)),
			CompressionLevel:  backup.CompressionLevel(values["database_backups.full_compression_level"].(string)),
			DatabaseURL:       cfg.databaseURL,
			SourceLabVersion:  version,
			LoreVersion:       appconfig.LoreVersion(),
		},
	}
	if isDefault {
		schedule.PrepareDestination = func() error { return prepareDatabaseBackupDirectory(root) }
	}
	return schedule, isDefault, nil
}

// Only SourceLab's own default directory is created. Custom mounts must
// already exist and satisfy backup.Schedule's normal validation.
func prepareDatabaseBackupDirectory(path string) error {
	parent := filepath.Dir(path)
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil || resolved != parent {
		return errors.New("automatic database backup parent must exist without symlink aliases")
	}
	if err := os.Mkdir(path, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return errors.New("cannot create the automatic database backup directory")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("automatic database backup directory must be a private directory (0700)")
	}
	return nil
}

func tryIndependentDatabaseBackup(ctx context.Context, cfg config, now time.Time) (bool, error) {
	schedule, _, err := independentDatabaseBackup(cfg)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return schedule.Try(ctx, now, backup.ScopeDatabase)
}

func startIndependentDatabaseBackups(ctx context.Context, cfg config, stderr io.Writer) func() {
	if cfg.configuration == nil || cfg.configurationPath == "" {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for ctx.Err() == nil {
			op, stop := context.WithTimeout(ctx, 4*time.Hour)
			ran, err := tryIndependentDatabaseBackup(op, cfg, time.Now())
			stop()
			if err != nil && ctx.Err() == nil {
				fmt.Fprintln(stderr, "sourcelab: automatic database backup:", store.RedactDatabaseError(cfg.databaseURL, err))
			} else if ran && err == nil {
				fmt.Fprintln(stderr, "sourcelab: automatic database backup verified")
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

func independentDatabaseBackupStatus(manager *instanceconfig.Manager) func(context.Context) (backup.ScheduleStatus, error) {
	if manager == nil {
		return nil
	}
	return func(_ context.Context) (backup.ScheduleStatus, error) {
		schedule, isDefault, err := independentDatabaseBackup(configFromManager(manager, manager.Path()))
		if err != nil {
			return backup.ScheduleStatus{}, err
		}
		status, err := schedule.Status(time.Now())
		if err == nil && status.Enabled && isDefault {
			info, pathErr := os.Lstat(schedule.Policy.StorageRoot)
			if pathErr != nil && !errors.Is(pathErr, os.ErrNotExist) || pathErr == nil &&
				(!info.IsDir() || info.Mode().Perm()&0o077 != 0) {
				status.Message = "The automatic database backup directory must be a private directory (0700)."
			}
		}
		return status, err
	}
}
