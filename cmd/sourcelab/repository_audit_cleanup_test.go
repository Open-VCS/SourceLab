package main

import (
	"encoding/json"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestRepositoryAuditRetentionIsOptInBoundedAndPausesInReadOnly(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "sourcelab.toml")
	emptyEnv := func(string) (string, bool) { return "", false }
	open := func(env func(string) (string, bool)) *instanceconfig.Manager {
		t.Helper()
		cfg, err := instanceconfig.Open(path, instanceconfig.Options{Getenv: env})
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	cfg := open(emptyEnv)
	db, err := store.OpenGORM(ctx, "sqlite://"+filepath.Join(t.TempDir(), "repo-audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := store.Migrate(ctx, sqlDB); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second).Add(400 * time.Nanosecond)
	cutoff := now.AddDate(0, 0, -1)
	const layout = "2006-01-02T15:04:05.000000000Z"
	actor, repo1, repo2 := uuid.NewString(), uuid.NewString(), uuid.NewString()
	old := make([]store.RepositoryAuditEvent, configurationAuditBatchSize+1)
	for i := range old {
		repo := repo1
		if i%2 == 0 {
			repo = repo2
		}
		old[i] = store.RepositoryAuditEvent{ID: uuid.NewString(), RepositoryID: repo, ActorID: actor, Action: "update_pull_settings", OccurredAt: cutoff.Add(-time.Nanosecond).Format(layout)}
	}
	at := store.RepositoryAuditEvent{ID: uuid.NewString(), RepositoryID: repo1, ActorID: actor, Action: "update_pull_settings", OccurredAt: cutoff.Format(layout)}
	after := store.RepositoryAuditEvent{ID: uuid.NewString(), RepositoryID: repo2, ActorID: actor, Action: "update_pull_settings", OccurredAt: cutoff.Add(time.Nanosecond).Format(layout)}
	if err := db.CreateInBatches(append(old, at, after), 100).Error; err != nil {
		t.Fatal(err)
	}
	configEvent := store.AdminConfigurationAudit{ActorID: actor, Source: "configuration_api", SettingKeys: "instance.name", Outcome: "saved", OccurredAt: cutoff.AddDate(0, 0, -3).Format(time.RFC3339Nano)}
	if err := db.Create(&configEvent).Error; err != nil {
		t.Fatal(err)
	}
	pass := func(manager *instanceconfig.Manager, want int64) {
		t.Helper()
		if err := pruneRepositoryAudit(ctx, db, manager, now); err != nil {
			t.Fatal(err)
		}
		var count int64
		if err := db.Model(&store.RepositoryAuditEvent{}).Count(&count).Error; err != nil || count != want {
			t.Fatalf("remaining events %d, want %d: %v", count, want, err)
		}
	}
	all := int64(len(old) + 2)
	pass(cfg, all)
	set := func(value string) {
		t.Helper()
		if _, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RepositoryAuditRetentionDaysKey: json.RawMessage(value)}); err != nil {
			t.Fatal(err)
		}
	}
	set("1")
	pass(open(func(key string) (string, bool) { return "0", key == "SOURCELAB_REPOSITORY_AUDIT_RETENTION_DAYS" }), all)
	pass(open(func(key string) (string, bool) { return "true", key == "SOURCELAB_READ_ONLY" }), all)
	pass(open(emptyEnv), 3) // Reopened TOML retains the setting over restart.
	pass(cfg, 2)
	pass(cfg, 2)
	var protected int64
	if err := db.Model(&store.RepositoryAuditEvent{}).Where("id IN ?", []string{at.ID, after.ID}).Count(&protected).Error; err != nil || protected != 2 {
		t.Fatalf("boundary events did not survive: %d %v", protected, err)
	}
	if err := db.First(&store.AdminConfigurationAudit{}, configEvent.ID).Error; err != nil {
		t.Fatalf("repository worker affected configuration history: %v", err)
	}
	set("0")
	stillOld := old[0]
	if err := db.Create(&stillOld).Error; err != nil {
		t.Fatal(err)
	}
	pass(cfg, 3)
	// An enabled policy also runs once at service start, not only when called
	// directly or after the first interval.
	recent := store.RepositoryAuditEvent{ID: uuid.NewString(), RepositoryID: repo2, ActorID: actor, Action: "update_pull_settings", OccurredAt: now.Format(layout)}
	if err := db.Create(&recent).Error; err != nil {
		t.Fatal(err)
	}
	set("1")
	stop := startRepositoryAuditCleanup(ctx, db, cfg, io.Discard)
	defer stop()
	deadline := time.Now().Add(4 * time.Second)
	for {
		var count int64
		if err := db.Model(&store.RepositoryAuditEvent{}).Where("id = ?", stillOld.ID).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("startup cleanup did not expire repository audit history")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := db.First(&store.RepositoryAuditEvent{}, "id = ?", recent.ID).Error; err != nil {
		t.Fatalf("startup cleanup lost a recent audit event: %v", err)
	}
}
