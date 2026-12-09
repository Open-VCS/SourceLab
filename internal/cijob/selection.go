package cijob

import (
	"encoding/json"
	"errors"
	"regexp"
)

const maxRunnerTags = 32

var runnerTagName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$")

// ExecutionTarget is distinct from user-defined tags. Advertising a "linux"
// or "docker" tag cannot satisfy an operating system or executor requirement.
type ExecutionTarget struct {
	Executor string
	OS       string
	Arch     string
}

type RunnerCapabilities struct {
	Target      ExecutionTarget
	Tags        []string
	RunUntagged bool
}

type JobRequirements struct {
	Target ExecutionTarget
	Tags   []string
}

// SupportsJob is only the capability selection predicate. It does not grant
// repository access and must be applied after scope and trust checks.
// Only supported executor and platform combinations are eligible.
func SupportsJob(worker RunnerCapabilities, job JobRequirements) bool {
	if !supportedRunnerTarget(worker.Target) || !validRunnerTags(worker.Tags) || !validRunnerTags(job.Tags) {
		return false
	}
	if (job.Target.Executor != "" && job.Target.Executor != worker.Target.Executor) ||
		(job.Target.OS != "" && job.Target.OS != worker.Target.OS) ||
		(job.Target.Arch != "" && job.Target.Arch != worker.Target.Arch) {
		return false
	}
	if len(job.Tags) == 0 {
		return worker.RunUntagged
	}
	available := make(map[string]struct{}, len(worker.Tags))
	for _, tag := range worker.Tags {
		available[tag] = struct{}{}
	}
	for _, required := range job.Tags {
		if _, ok := available[required]; !ok {
			return false
		}
	}
	return true
}

func supportedRunnerTarget(target ExecutionTarget) bool {
	if target.OS != "linux" {
		return false
	}
	switch target.Executor {
	case "docker":
		return target.Arch == "amd64" || target.Arch == "arm64"
	case "kubernetes":
		return target.Arch == "amd64"
	default:
		return false
	}
}

// SupportsExecutorRequirement validates an optional executor filter. An empty
// filter deliberately keeps compatibility with existing runners and history.
func SupportsExecutorRequirement(executor string) bool {
	return executor == "" || supportedRunnerTarget(ExecutionTarget{Executor: executor, OS: "linux", Arch: "amd64"})
}

func validRunnerTags(tags []string) bool {
	if len(tags) > maxRunnerTags {
		return false
	}
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		if _, exists := seen[tag]; exists || !runnerTagName.MatchString(tag) {
			return false
		}
		seen[tag] = struct{}{}
	}
	return true
}

func EncodeRunnerTags(tags []string) (string, error) {
	if !validRunnerTags(tags) {
		return "", errors.New("invalid runner tags")
	}
	if len(tags) == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(tags)
	return string(encoded), err
}

func decodeRunnerTags(encoded string) ([]string, bool) {
	if encoded == "" {
		return nil, true
	}
	var tags []string
	if err := json.Unmarshal([]byte(encoded), &tags); err != nil || !validRunnerTags(tags) {
		return nil, false
	}
	return tags, true
}

func (worker SharedPoolRunner) SupportsRun(run PoolRun) bool {
	advertised, ok := decodeRunnerTags(worker.Tags)
	required, runnable := decodeRunnerTags(run.RequiredTags)
	return ok && runnable && SupportsJob(RunnerCapabilities{
		Target: ExecutionTarget{Executor: worker.Executor, OS: worker.OS, Arch: worker.Arch},
		Tags:   advertised, RunUntagged: worker.RunUntagged,
	}, JobRequirements{
		Target: ExecutionTarget{Executor: run.Executor, OS: run.OS, Arch: run.Arch},
		Tags:   required,
	})
}
