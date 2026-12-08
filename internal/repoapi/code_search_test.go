package repoapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/codesearch"
)

func TestCodeSearchManifestProvesNativePinAndOrdinaryAncestors(t *testing.T) {
	key := codesearch.Key{Native: strings.Repeat("a", 32), Revision: strings.Repeat("b", 64)}
	ev := func(tag, body string) loreEvent { return loreEvent{TagName: tag, Data: json.RawMessage(body)} }
	manifest := []loreEvent{
		ev("repositoryDumpBegin", `{"repository":"`+key.Native+`","revision":"`+key.Revision+`"}`),
		ev("repositoryStateDumpNode", `{"name":"src/","id":1,"typeData":"child 0","flags":0,"mode":0}`),
		ev("repositoryStateDumpNode", `{"name":"src/own.txt","typeData":"addr 1","flags":1,"mode":0,"size":15}`),
		ev("repositoryStateDumpNode", `{"name":"src/link","id":2,"typeData":"link 2","flags":2,"mode":0}`),
		ev("repositoryStateDumpNode", `{"name":"src/link/","id":0,"typeData":"child 1","flags":0,"mode":0}`),
		ev("repositoryStateDumpNode", `{"name":"src/link/hidden.txt","typeData":"addr 3","flags":1,"mode":0,"size":15}`),
		ev("repositoryStateDumpNode", `{"name":"src/link/other.txt","typeData":"addr 4","flags":1,"mode":0,"size":16}`),
		ev("repositoryDumpEnd", `{}`),
		ev("complete", `{"status":0}`),
	}
	nodes, excluded, err := parseCodeSearchManifest(manifest, key)
	if err != nil || len(nodes) != 1 || nodes[0].Name != "src/own.txt" || excluded != 1 {
		t.Fatalf("wrong ordinary tree coverage or leaked excluded descendant count: %+v %d %v", nodes, excluded, err)
	}
	for _, events := range [][]loreEvent{
		manifest[:len(manifest)-1],
		append(append([]loreEvent{}, manifest[:4]...), manifest[2:]...),
		append([]loreEvent{ev("repositoryDumpBegin", `{"repository":"different","revision":"`+key.Revision+`"}`)}, manifest[1:]...),
	} {
		if _, _, err := parseCodeSearchManifest(events, key); err == nil {
			t.Fatal("accepted malformed dump")
		}
	}
}
