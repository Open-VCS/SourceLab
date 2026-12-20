package repoapi

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestSharedPoolSelectsEligibleTaggedWorkAndFencesOldConsent(t *testing.T) {
	sqlDB := newTestDB(t)
	seed := seedBase(t, sqlDB)
	db, err := store.OpenGORMFromDB(sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := sqlDB.Exec(q, args...); e != nil {
			t.Fatal(e)
		}
	}
	exec("ALTER TABLE users ADD COLUMN is_admin BOOLEAN NOT NULL DEFAULT FALSE")
	exec("UPDATE users SET is_admin=TRUE WHERE id=?", seed.OwnerID)
	if err := db.AutoMigrate(&cijob.PoolRun{}, &cijob.PoolShareGrant{}, &cijob.SharedPoolRunner{}, &cijob.RepositoryConcurrency{}); err != nil {
		t.Fatal(err)
	}
	s := &Server{orm: db, lore: &fakeCLI{}, remote: "lores://local.test",
		tokens: TokenProviderFunc(func(context.Context, string) (string, error) { return "", errors.New("auth predicate cannot mint") })}
	now := time.Now().Unix()
	newRun := func(tags string, created int64) cijob.PoolRun {
		t.Helper()
		repo, _ := insertActiveRepository(t, sqlDB, seed, "private")
		native := strings.ReplaceAll(uuid.NewString(), "-", "")
		exec("UPDATE repositories SET lore_repository_id=? WHERE id=?", native, repo)
		r := cijob.PoolRun{ID: uuid.NewString(), RepositoryID: repo, NativeID: native,
			Branch: strings.Repeat("a", 32), Revision: strings.Repeat("b", 64), ActorID: seed.OwnerID,
			RequiredTags: tags, State: "queued", SerialApprovalPolicy: ciSerialApprovalPolicy, Created: created}
		if e := db.Create(&r).Error; e != nil {
			t.Fatal(e)
		}
		return r
	}
	kubernetes := newRun(`["unreal"]`, 0)
	if err := db.Model(&cijob.PoolRun{}).Where("id=?", kubernetes.ID).Update("executor", "kubernetes").Error; err != nil {
		t.Fatal(err)
	}
	private := newRun(`["unreal"]`, 1)
	wrongTag := newRun(`["docs"]`, 2)
	right := newRun(`["unreal","arm64"]`, 3)
	wrongPlatform := newRun(`["unreal"]`, 4)
	if err := db.Model(&cijob.PoolRun{}).Where("id=?", wrongPlatform.ID).Update("arch", "amd64").Error; err != nil {
		t.Fatal(err)
	}
	grants := make(map[string]string)
	for _, r := range []cijob.PoolRun{kubernetes, wrongTag, right, wrongPlatform} {
		g := cijob.PoolShareGrant{ID: uuid.NewString(), RepositoryID: r.RepositoryID, Scope: ciSharedInstance, NativeID: r.NativeID}
		if e := db.Create(&g).Error; e != nil {
			t.Fatal(e)
		}
		grants[r.ID] = g.ID
	}
	w := cijob.SharedPoolRunner{ID: uuid.NewString(), ActorID: seed.OwnerID, Scope: ciSharedInstance,
		Executor: "docker", OS: "linux", Arch: "arm64", Tags: `["unreal","arm64","extra"]`, ExpiresAt: now + 600}
	if err := db.Create(&w).Error; err != nil {
		t.Fatal(err)
	}
	claim := func(worker cijob.SharedPoolRunner) cijob.PoolRun {
		t.Helper()
		var got cijob.PoolRun
		if e := db.Transaction(func(tx *gorm.DB) error {
			var e error
			got, e = s.claimSharedRun(t.Context(), tx, worker, now, 0)
			return e
		}); e != nil {
			t.Fatal(e)
		}
		return got
	}
	assigned := claim(w)
	if assigned.ID != right.ID || assigned.GrantID != grants[right.ID] || assigned.Lease == "" {
		t.Fatalf("wrong assigned attempt %v", assigned)
	}
	if next := claim(w); next.ID != "" {
		t.Fatalf("one worker claimed two jobs: %v", next.ID)
	}
	if got, found, err := s.FindRunnerCheckout(t.Context(), assigned.Lease); err != nil || !found ||
		got.RepositoryID != right.RepositoryID || got.ActorID != seed.OwnerID {
		t.Fatalf("wrong checkout grant: %v %v %v", got, found, err)
	}
	exec("DELETE FROM ci_pool_share_grants WHERE id=?", assigned.GrantID)
	exec("INSERT INTO ci_pool_share_grants (id,repository_id,scope,scope_id,native_id,generation) VALUES (?,?,?,?,?,0)",
		uuid.NewString(), right.RepositoryID, ciSharedInstance, "", right.NativeID)
	if _, found, err := s.FindRunnerCheckout(t.Context(), assigned.Lease); err != nil || found {
		t.Fatalf("old consent revived: %v %v", found, err)
	}
	kWorker := w
	kWorker.ID, kWorker.Executor, kWorker.Arch = uuid.NewString(), "kubernetes", "amd64"
	if err := db.Create(&kWorker).Error; err != nil {
		t.Fatal(err)
	}
	if got := claim(kWorker); got.ID != kubernetes.ID || got.GrantID != grants[kubernetes.ID] || got.Lease == "" {
		t.Fatal("Kubernetes worker did not claim the explicitly matched, consented job")
	}
	// Ineligible queued rows remain intact; a different scope can opt into
	// the exact private repository independently.
	var state string
	if err := sqlDB.QueryRow("SELECT state FROM ci_pool_runs WHERE id=?", private.ID).Scan(&state); err != nil || state != "queued" {
		t.Fatalf("unopted private repo changed: %q %v", state, err)
	}
}
