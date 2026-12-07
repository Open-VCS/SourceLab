package repoapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestBranchDivergenceWalksBothParents(t *testing.T) {
	base, left, right, head := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	zero := strings.Repeat("0", 64)
	graph := map[string]branchParents{base: {zero, zero}, left: {base, zero}, right: {base, zero}, head: {base, right}}
	fetch := func(pin string, limit int) ([]loreEvent, error) {
		var result []loreEvent
		for len(result) < limit && pin != zero {
			parents, ok := graph[pin]
			if !ok {
				return nil, errors.New("unresolved")
			}
			row, _ := json.Marshal(map[string]any{"revision": pin, "parent": parents})
			result = append(result, loreEvent{TagName: "revisionHistoryEntry", Data: row})
			pin = parents[0]
		}
		return result, nil
	}
	got, err := countBranchDivergence(left, head, fetch)
	if err != nil || got != (branchCounts{Ahead: 2, Behind: 1}) {
		t.Fatalf("divergence = %+v %v", got, err)
	}
	delete(graph, right)
	if _, err := countBranchDivergence(left, head, fetch); !errors.Is(err, errBranchHistory) {
		t.Fatalf("incomplete second-parent history must not return guessed counts: %v", err)
	}
}

func TestInvalidSnapshotManifestsFailClosed(t *testing.T) {
	revision := strings.Repeat("a", 64)
	for _, node := range []string{
		`{"name":"../x","typeData":"addr hash","size":1}`,
		`{"name":".lore/id","typeData":"addr hash","size":1}`,
		`{"name":"link","typeData":"addr hash","size":1,"mode":40960}`,
		`{"name":"large","typeData":"addr hash","size":67108865}`,
		`{"name":"device/NUL.txt","typeData":"addr hash","size":1}`,
		`{"name":"foo./bar","typeData":"addr hash","size":1}`,
		`{"name":"stuff/port ","typeData":"addr hash","size":1}`,
	} {
		events := parseLoreEvents(fmt.Sprintf(`{"tagName":"repositoryDumpBegin","data":{"revision":"%s"}}
{"tagName":"repositoryStateDumpNode","data":%s}
{"tagName":"repositoryDumpEnd","data":{}}`, revision, node))
		if _, err := branchSnapshotManifest(events, revision); err == nil {
			t.Fatalf("snapshot accepted invalid node %s", node)
		}
	}
}

func TestSnapshotRejectsPortableAliases(t *testing.T) {
	revision := strings.Repeat("d", 64)
	for _, paths := range [][2]string{{"Docs/Foo", "docs/foo"}, {"café", "cafe\u0301"}} {
		events := parseLoreEvents(fmt.Sprintf(`{"tagName":"repositoryDumpBegin","data":{"revision":"%s"}}
{"tagName":"repositoryStateDumpNode","data":{"name":%q,"typeData":"addr hash","size":1}}
{"tagName":"repositoryStateDumpNode","data":{"name":%q,"typeData":"addr hash","size":1}}
{"tagName":"repositoryDumpEnd","data":{}}`, revision, paths[0], paths[1]))
		if _, err := branchSnapshotManifest(events, revision); err == nil {
			t.Fatalf("snapshot accepted aliased nodes %v", paths)
		}
	}
}
