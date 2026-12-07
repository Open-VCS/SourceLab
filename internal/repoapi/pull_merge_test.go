package repoapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWebMergeChecksNativeEvidenceAndRejectsLinks(t *testing.T) {
	id := strings.Repeat("a", 32)
	pull := mergePullRecord{
		SourceBranchID: strings.Repeat("b", 32), TargetBranchID: strings.Repeat("c", 32),
		BaseRevision: strings.Repeat("d", 64), HeadRevision: strings.Repeat("e", 64),
	}
	candidate := strings.Repeat("f", 64)
	event := func(tag string, data map[string]any) loreEvent {
		t.Helper()
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		return loreEvent{TagName: tag, Data: raw}
	}
	start := event("branchMergeStartBegin", map[string]any{"branch": pull.SourceBranchID, "revision": pull.HeadRevision})
	end := event("branchMergeStartEnd", map[string]any{"hasConflicts": 0})
	commit := func(parent string) loreEvent {
		return event("revisionCommitRevision", map[string]any{
			"repository": id, "branch": pull.TargetBranchID, "revision": candidate, "parent": pull.BaseRevision, "parentOther": parent,
		})
	}
	verified, err := verifyMergeCandidate([]loreEvent{start, end, commit(pull.HeadRevision)}, &repository{LoreRepositoryID: &id}, pull)
	if err != nil || verified != candidate {
		t.Fatalf("valid candidate=%q (%v)", verified, err)
	}
	for _, trace := range [][]loreEvent{
		{start, end, commit(strings.Repeat("1", 64))},
		{start, event("branchMergeStartEnd", map[string]any{"hasConflicts": 1}), commit(pull.HeadRevision)},
		{start, end, commit(pull.HeadRevision), commit(pull.HeadRevision)},
		{start, commit(pull.HeadRevision)},
	} {
		if _, err := verifyMergeCandidate(trace, &repository{LoreRepositoryID: &id}, pull); err == nil {
			t.Fatal("accepted insufficient or conflicting native evidence")
		}
	}
	for _, node := range []map[string]any{
		{"typeData": "link repo", "size": 0, "flags": 0},
		{"typeData": "child 10", "size": 0, "flags": 2},
		{"typeData": "addr file", "size": mergeMaxBytes + 1, "flags": 1},
	} {
		if err := mergeableTree([]loreEvent{event("repositoryStateDumpNode", node)}); err == nil {
			t.Fatalf("accepted unsupported tree %v", node)
		}
	}
}
