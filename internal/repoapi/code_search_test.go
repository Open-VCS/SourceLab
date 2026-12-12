package repoapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/codesearch"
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

func TestCodeSearchScopedManifestRequiresItsOwnExactRoot(t *testing.T) {
	key := codesearch.Key{Native: strings.Repeat("a", 32), Revision: strings.Repeat("b", 64), Folder: "src/game"}
	ev := func(tag, body string) loreEvent { return loreEvent{TagName: tag, Data: json.RawMessage(body)} }
	begin := ev("repositoryDumpBegin", `{"repository":"`+key.Native+`","revision":"`+key.Revision+`"}`)
	own := ev("repositoryStateDumpNode", `{"name":"game/","id":1,"typeData":"child 0","flags":0,"mode":0}`)
	file := ev("repositoryStateDumpNode", `{"name":"game/level.txt","typeData":"addr 1","flags":1,"mode":0,"size":15}`)
	end := ev("repositoryDumpEnd", `{}`)
	finish := ev("complete", `{"status":0}`)
	got, _, err := parseCodeSearchManifest([]loreEvent{begin, own, file, end, finish}, key)
	if err != nil || len(got) != 1 || got[0].Name != "src/game/level.txt" {
		t.Fatalf("incorrect full path: %+v %v", got, err)
	}
	for name, manifest := range map[string][]loreEvent{
		"tree root missing":  {begin, file, end, finish},
		"linked scope root":  {begin, ev("repositoryStateDumpNode", `{"name":"game","id":1,"typeData":"link 0","flags":2}`), own, file, end, finish},
		"pseudo scope root":  {begin, ev("repositoryStateDumpNode", `{"name":"game/","id":0,"typeData":"child 0","flags":0}`), file, end, finish},
		"unexpected sibling": {begin, own, ev("repositoryStateDumpNode", `{"name":"game-old/level.txt","typeData":"addr 1","flags":1,"size":15}`), end, finish},
		"native traversal":   {begin, own, ev("repositoryStateDumpNode", `{"name":"game/../sibling.txt","typeData":"addr 1","flags":1,"size":15}`), end, finish},
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := parseCodeSearchManifest(manifest, key); err == nil {
				t.Fatal("accepted a dump that did not prove the ordinary exact subtree")
			}
		})
	}
}

func TestCodeSearchFolderValidation(t *testing.T) {
	for _, value := range []string{"", "Source/Game", "Source/Game/", "中文/源代码"} {
		pin := codeSearchPin{Folder: value}
		if !pin.validFolder() || pin.Folder != strings.TrimSuffix(value, "/") {
			t.Errorf("did not normalize %q", value)
		}
	}
	for _, value := range []string{"/", "/Source", "Source//Game", "Source/../Game", "Source/.", ".lore", ".lore/import", "x\\y", "x\ny", "a/b/c/d/e/f/g/h/i", strings.Repeat("é", 129)} {
		pin := codeSearchPin{Folder: value}
		if pin.validFolder() {
			t.Errorf("accepted %q", value)
		}
	}
}
