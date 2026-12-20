package repoapi

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestValidatedNativePipelinePlanBuildsPinnedDAG(t *testing.T) {
	raw := []byte("version: 2\nstages: [build, test]\njobs:\n  - {name: Compile, stage: build, steps: [[echo, do-not-save-command]]}\n  - {name: Validate, stage: test, needs: [Compile], steps: [[verify]]}\n")
	p, err := parsePinnedPipeline(raw)
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.newDAGRun(uuid.NewString(), uuid.NewString(), strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if run.PlanSHA256 != hex.EncodeToString(sum[:]) || !strings.Contains(run.JobsJSON, `"name":"Validate","stage":1,"stage_name":"test","needs":["Compile"]`) || strings.Contains(run.JobsJSON, "do-not-save-command") {
		t.Fatalf("plan digest or metadata lost: %+v", run)
	}
	old, err := parsePinnedPipeline([]byte("version: 1\nsteps: [[echo, legacy]]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.newDAGRun(uuid.NewString(), uuid.NewString(), strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 64)); err == nil {
		t.Fatal("legacy pipeline admitted as isolated named jobs")
	}
}
