package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/Open-VCS/VersionLab/internal/instance"
	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func reconcileConfiguration(ctx context.Context, db *sql.DB, cfg config, stderr io.Writer) (config, error) {
	// Direct test/embedded callers can still construct an in-memory configuration.
	// The CLI always sets a configuration path for the real server.
	if cfg.configurationPath == "" {
		return cfg, nil
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		return cfg, err
	}
	seed, imported, err := instance.LegacyConfigSeed(ctx, orm)
	if err != nil {
		return cfg, err
	}
	if imported {
		// A previously migrated database with a missing config may have had
		// restricted signup or anonymous access. Never silently reset those.
		if _, err := os.Stat(cfg.configurationPath); errors.Is(err, os.ErrNotExist) {
			return cfg, fmt.Errorf("instance configuration %s is missing after migration; restore the TOML file before starting", cfg.configurationPath)
		}
	}
	manager, err := instanceconfig.Open(cfg.configurationPath, instanceconfig.Options{
		Seed:     seed,
		Validate: instanceconfig.ValidateRuntime,
		Warn:     func(warning string) { fmt.Fprintln(stderr, "versionlab: configuration:", warning) },
	})
	if err != nil {
		return cfg, err
	}
	effective := configFromManager(manager, cfg.configurationPath)
	if effective.databaseURL != cfg.databaseURL {
		return cfg, errors.New("database configuration changed during startup; retry before opening the selected database")
	}
	if !imported {
		if err := instance.MarkConfigImported(ctx, orm); err != nil {
			return cfg, err
		}
	}
	return effective, nil
}
