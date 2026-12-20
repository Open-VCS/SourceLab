package repoapi

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestPinnedCachePlanCannotEnterOrdinaryParallelQueue(t *testing.T) {
	raw := []byte("version: 3\nstages: [build]\njobs: [{name: Compile, stage: build, cache_key: clang-v1, steps: [[make]]}]\n")
	plan, err := parsePinnedPipeline(raw)
	if err != nil {
		t.Fatal(err)
	}
	run, repo := uuid.NewString(), uuid.NewString()
	native, branch, revision := strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 64)
	if _, err := plan.newDAGRun(run, repo, native, branch, revision); err == nil {
		t.Fatal("version 3 cache plan was admitted as ordinary DAG")
	}
	cache, err := plan.newCacheDAGRun(run, repo, native, branch, revision)
	if err != nil || cache.PlanSHA256 != plan.Digest || cache.NativeID != native || cache.Branch != branch || cache.Revision != revision {
		t.Fatalf("version 3 plan did not preserve the immutable identity: %v", err)
	}
	ordinary, err := parsePinnedPipeline([]byte("version: 2\nstages: [build]\njobs: [{name: Compile, stage: build, steps: [[make]]}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ordinary.newCacheDAGRun(run, repo, native, branch, revision); err == nil {
		t.Fatal("ordinary DAG was admitted to the cache graph")
	}
}
