package cijob

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestPipelineCacheTrustQuotaAndExpiry(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "cache.sqlite")), &gorm.Config{TranslateError: true})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	if err := db.AutoMigrate(&PipelineCacheEntry{}, &RepositoryConcurrency{}); err != nil {
		t.Fatal(err)
	}
	scope := PipelineCacheScope{RepositoryID: uuid.NewString(), BranchID: strings.Repeat("a", 32), Key: strings.Repeat("b", 64), Protected: true}
	allowed := func(*gorm.DB) error { return nil }
	blocked := errors.New("current lease was revoked")
	now := int64(2000000)
	put := func(scope PipelineCacheScope, content string, now int64, authorize func(*gorm.DB) error) error {
		data := []byte(content)
		sum := sha256.Sum256(data)
		return SavePipelineCache(t.Context(), db, scope, data, hex.EncodeToString(sum[:]), now, authorize)
	}
	if err := put(scope, "forbidden", now, func(*gorm.DB) error { return blocked }); !errors.Is(err, blocked) {
		t.Fatalf("write did not revalidate lease: %v", err)
	}
	if err := put(scope, "original", now, allowed); err != nil {
		t.Fatal(err)
	}
	if err := put(scope, "different", now+1, allowed); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPipelineCache(t.Context(), db, scope, now+1)
	if err != nil || string(got.Data) != "original" || got.ExpiresAt != now+pipelineCacheSeconds {
		t.Fatalf("expected first writer and original expiry: %v", err)
	}

	for _, alternate := range []PipelineCacheScope{
		{RepositoryID: scope.RepositoryID, BranchID: scope.BranchID, Key: scope.Key},
		{RepositoryID: scope.RepositoryID, BranchID: strings.Repeat("c", 32), Key: scope.Key, Protected: true},
		{RepositoryID: uuid.NewString(), BranchID: scope.BranchID, Key: scope.Key, Protected: true},
	} {
		if _, err := LoadPipelineCache(t.Context(), db, alternate, now); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("namespace was not isolated: %v", err)
		}
	}

	for i := 0; i < pipelineCachePerRepo-1; i++ {
		other := scope
		other.Protected = false
		other.Key = fmt.Sprintf("%064x", i)
		if err := put(other, "fill", now, allowed); err != nil {
			t.Fatal(err)
		}
	}
	other := scope
	other.Key = strings.Repeat("e", 64)
	if err := put(other, "overflow", now, allowed); !errors.Is(err, ErrPipelineCacheFull) {
		t.Fatalf("per-repository count was not enforced across trust scopes: %v", err)
	}
	expired := now + pipelineCacheSeconds
	if _, err := LoadPipelineCache(t.Context(), db, scope, expired); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expired data returned: %v", err)
	}
	if count, err := ReapPipelineCache(t.Context(), db, expired); err != nil || count != pipelineCachePerRepo {
		t.Fatalf("expiration cleanup = %d, %v", count, err)
	}
	if err := put(scope, "new", expired, allowed); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&PipelineCacheEntry{}).Where("repository_id=?", scope.RepositoryID).Update("data", []byte("bad storage")).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPipelineCache(t.Context(), db, scope, expired); !errors.Is(err, ErrPipelineCacheInvalid) {
		t.Fatalf("corrupt storage returned: %v", err)
	}
}

func TestCacheAuthorityFollowsExactNamedDAGAttempt(t *testing.T) {
	db, _, baseline := dagFixture(t)
	compileDigest := strings.Repeat("e", 64)
	run, err := NewDAGRun(uuid.NewString(), baseline.RepositoryID, baseline.NativeID, baseline.Branch, baseline.Revision,
		baseline.PlanSHA256, []DAGJobSpec{{Name: "compile", CacheKeyDigest: compileDigest}, {Name: "test", Stage: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	claim, err := ClaimDAGJob(t.Context(), db, run.RepositoryID, run.ID, "worker-a", 10, 15)
	if err != nil || claim.CacheKeyDigest != compileDigest {
		t.Fatalf("job did not bind a cache to its exact attempt: %v", err)
	}
	query := func() DAGRun {
		t.Helper()
		var current DAGRun
		if err := db.Where("id=?", run.ID).Take(&current).Error; err != nil {
			t.Fatal(err)
		}
		return current
	}
	current := query()
	if !current.CurrentCacheLease("compile", "worker-a", claim.Lease, compileDigest, 14) ||
		current.CurrentCacheLease("compile", "worker-a", claim.Lease, compileDigest, 15) ||
		current.CurrentCacheLease("compile", "worker-b", claim.Lease, compileDigest, 14) ||
		current.CurrentCacheLease("compile", "worker-a", claim.Lease, strings.Repeat("c", 64), 14) ||
		current.CurrentCacheLease("test", "worker-a", claim.Lease, compileDigest, 14) {
		t.Fatal("cache authority did not match the lease, exact key, worker and expiry")
	}
	view, err := current.JobStates(14)
	if err != nil || len(view) != 2 || !view[0].CacheEnabled || view[0].CacheKeyDigest != "" || view[1].CacheEnabled {
		t.Fatal("read-only job view exposed cache identity or labelled the wrong job")
	}
	if err := CancelDAGRun(t.Context(), db, run.RepositoryID, run.ID); err != nil {
		t.Fatal(err)
	}
	if query().CurrentCacheLease("compile", "worker-a", claim.Lease, compileDigest, 14) {
		t.Fatal("cancelled job retained cache authority")
	}
}
