package main

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestConfigurationAuditRetentionAcrossRestart(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	configPath := filepath.Join(root, "versionlab.toml")
	dbURL := "sqlite://" + filepath.Join(root, "versionlab.db")
	now := time.Now().UTC().Truncate(time.Second).Add(500 * time.Millisecond)
	load := func() *instanceconfig.Manager {
		cfg, err := instanceconfig.Open(configPath, instanceconfig.Options{Getenv: func(string) (string, bool) { return "", false }})
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	db, err := store.OpenGORM(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, sqlDB); err != nil {
		t.Fatal(err)
	}
	cutoff := now.Truncate(time.Second).AddDate(0, 0, -1)
	rows := []store.AdminConfigurationAudit{
		{Outcome: "saved", OccurredAt: cutoff.Add(-time.Second).Format(time.RFC3339Nano)},
		{Outcome: "saved", OccurredAt: cutoff.Format(time.RFC3339Nano)},
		{Outcome: "saved", OccurredAt: cutoff.Add(time.Nanosecond).Format(time.RFC3339Nano)},
		{Outcome: "pending", OccurredAt: cutoff.Add(-time.Hour).Format(time.RFC3339Nano)},
		{Outcome: "unconfirmed", OccurredAt: cutoff.Add(-time.Hour).Format(time.RFC3339Nano)},
	}
	for i := range rows {
		rows[i].ActorID, rows[i].Source, rows[i].SettingKeys = "test-admin", "configuration_api", "instance.name"
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	cfg := load()
	if err := pruneConfigurationAudit(ctx, db, cfg, now); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	if err := db.Model(&store.AdminConfigurationAudit{}).Order("id").Pluck("id", &ids).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids, []int64{1, 2, 3, 4, 5}) {
		t.Fatalf("default did not retain all IDs: %v", ids)
	}
	changes := map[string]json.RawMessage{instanceconfig.ConfigurationAuditRetentionDaysKey: json.RawMessage("1")}
	if _, err := cfg.Update(cfg.Snapshot().Revision, changes); err != nil {
		t.Fatal(err)
	}
	if err := pruneConfigurationAudit(ctx, db, cfg, now); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&store.AdminConfigurationAudit{}).Order("id").Pluck("id", &ids).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ids, []int64{2, 3, 4, 5}) {
		t.Fatalf("cutoff must not delete entries during the boundary second: %v", ids)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = store.OpenGORM(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err = db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	cfg = load()
	if got := cfg.Value(instanceconfig.ConfigurationAuditRetentionDaysKey); got != int64(1) {
		t.Fatalf("policy not loaded after restart: %v", got)
	}
	older := store.AdminConfigurationAudit{ActorID: "test-admin", Source: "configuration_api", SettingKeys: "instance.name", Outcome: "saved", OccurredAt: cutoff.AddDate(0, 0, -2).Format(time.RFC3339Nano)}
	if err := db.Create(&older).Error; err != nil {
		t.Fatal(err)
	}
	stop := startConfigurationAuditCleanup(ctx, db, cfg, io.Discard)
	defer stop()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var count int64
		if err := db.Model(&store.AdminConfigurationAudit{}).Where("id = ?", older.ID).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker did not expire persisted history on restart")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.ConfigurationAuditRetentionDaysKey: json.RawMessage("0")}); err != nil {
		t.Fatal(err)
	}
	if err := pruneConfigurationAudit(ctx, db, cfg, now.AddDate(0, 0, 3)); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&store.AdminConfigurationAudit{}).Order("id").Pluck("id", &ids).Error; err != nil {
		t.Fatal(err)
	}
	if len(ids) < 2 || !reflect.DeepEqual(ids[len(ids)-2:], []int64{4, 5}) {
		t.Fatalf("uncertain writes did not survive: %v", ids)
	}
}

func TestConfigurationAuditRetentionEnvironmentDisableAndBatchLimit(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	cfg, err := instanceconfig.Open(path, instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	key := instanceconfig.ConfigurationAuditRetentionDaysKey
	if _, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{key: json.RawMessage("1")}); err != nil {
		t.Fatal(err)
	}
	disabled, err := instanceconfig.Open(path, instanceconfig.Options{Getenv: func(name string) (string, bool) {
		return "0", name == "VERSIONLAB_CONFIGURATION_AUDIT_RETENTION_DAYS"
	}})
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenGORM(ctx, "sqlite://"+filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := store.Migrate(ctx, sqlDB); err != nil {
		t.Fatal(err)
	}
	rows := make([]store.AdminConfigurationAudit, configurationAuditBatchSize+1)
	for i := range rows {
		rows[i] = store.AdminConfigurationAudit{ActorID: "test-admin", Source: "configuration_api", SettingKeys: "instance.name", Outcome: "saved", OccurredAt: "2020-01-01T00:00:00Z"}
	}
	if err := db.CreateInBatches(&rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	check := func(manager *instanceconfig.Manager, want int64) {
		t.Helper()
		if err := pruneConfigurationAudit(ctx, db, manager, time.Now()); err != nil {
			t.Fatal(err)
		}
		var count int64
		if err := db.Model(&store.AdminConfigurationAudit{}).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != want {
			t.Fatalf("got %d rows after retention, want %d", count, want)
		}
	}
	check(disabled, configurationAuditBatchSize+1)
	check(cfg, 1)
	check(cfg, 0)
}
