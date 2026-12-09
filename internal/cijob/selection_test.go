package cijob

import (
	"strconv"
	"testing"
)

func TestRunnerCapabilitySelection(t *testing.T) {
	linux := ExecutionTarget{Executor: "docker", OS: "linux", Arch: "arm64"}
	worker := RunnerCapabilities{Target: linux, Tags: []string{"UE5", "streaming", "windows", "kubernetes"}}
	for _, tc := range []struct {
		name string
		want JobRequirements
		ok   bool
	}{
		{"all tags required", JobRequirements{Tags: []string{"streaming", "UE5"}}, true},
		{"one missing tag", JobRequirements{Tags: []string{"UE5", "gpu"}}, false},
		{"case sensitive", JobRequirements{Tags: []string{"ue5"}}, false},
		{"untagged opt-in", JobRequirements{}, false},
		{"architecture mismatch", JobRequirements{Target: ExecutionTarget{Arch: "amd64"}, Tags: []string{"UE5"}}, false},
		{"platform matches", JobRequirements{Target: linux, Tags: []string{"UE5"}}, true},
		{"tag cannot spoof operating system", JobRequirements{Target: ExecutionTarget{OS: "windows"}, Tags: []string{"windows"}}, false},
		{"tag cannot spoof executor", JobRequirements{Target: ExecutionTarget{Executor: "kubernetes"}, Tags: []string{"kubernetes"}}, false},
		{"duplicates fail closed", JobRequirements{Tags: []string{"UE5", "UE5"}}, false},
		{"invalid tag", JobRequirements{Tags: []string{"UE5\n"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := SupportsJob(worker, tc.want); got != tc.ok {
				t.Fatalf("selection = %t, want %t", got, tc.ok)
			}
		})
	}
	worker.RunUntagged = true
	if !SupportsJob(worker, JobRequirements{}) {
		t.Fatal("untagged opt-in ignored")
	}
	worker.Target.Executor = "kubernetes"
	if SupportsJob(worker, JobRequirements{}) {
		t.Fatal("unverified Kubernetes arm64 accepted")
	}
	worker.Target.Arch = "amd64"
	if !SupportsJob(worker, JobRequirements{Target: ExecutionTarget{Executor: "kubernetes"}}) {
		t.Fatal("Kubernetes amd64 rejected")
	}
	if SupportsJob(worker, JobRequirements{Target: ExecutionTarget{Executor: "docker"}}) ||
		SupportsJob(worker, JobRequirements{Target: ExecutionTarget{Arch: "arm64"}}) {
		t.Fatal("Kubernetes worker matched a different executor or architecture")
	}
	worker.Target = linux
	for i := range maxRunnerTags + 1 {
		worker.Tags = append(worker.Tags, "tag"+strconv.Itoa(i))
	}
	if SupportsJob(worker, JobRequirements{}) {
		t.Fatal("unbounded tag list accepted")
	}
}
