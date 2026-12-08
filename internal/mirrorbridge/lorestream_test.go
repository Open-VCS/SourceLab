package mirrorbridge

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Older in-process tests keep the entire fixture parent alive throughout
// the round trip. Production callers pass explicit job-owned quota scratch.
func LoreSnapshot(ctx context.Context, binary, dir, revision string) (Snapshot, error) {
	return LoreSnapshotTo(ctx, binary, dir, revision, filepath.Dir(dir))
}

func lore(ctx context.Context, binary, dir string, args ...string) ([]event, error) {
	var events []event
	err := walkLoreCLI(ctx, binary, dir, nil, true, func(e event) error {
		events = append(events, e)
		return nil
	}, args...)
	return events, err
}

// A large tree emits several MiB of machine events. The parser must consume
// the stream without imposing the old aggregate bytes or node-count limit.
func TestLoreManifestStreamsAboveFormerMetadataAndFileLimits(t *testing.T) {
	scratch := t.TempDir()
	pin := strings.Repeat("a", 64)
	events, err := os.Create(filepath.Join(scratch, "dump.json"))
	if err != nil {
		t.Fatal(err)
	}
	jsonOut := json.NewEncoder(events)
	emit := func(tag string, data any) {
		t.Helper()
		if err := jsonOut.Encode(map[string]any{"tagName": tag, "data": data}); err != nil {
			t.Fatal(err)
		}
	}
	emit("repositoryDumpBegin", map[string]string{"revision": pin})
	var prefix string
	for i := 1; i <= 4; i++ {
		prefix += strings.Repeat(string(rune('a'+i)), 237) + "/"
		emit("repositoryStateDumpNode", loreNode{Name: prefix, TypeData: "child fixture"})
	}
	const files = 4200
	for i := range files {
		emit("repositoryStateDumpNode", loreNode{
			Name: prefix + fmt.Sprintf("file-%04d", i), TypeData: "addr " + strings.Repeat("b", 64), Size: 20,
		})
	}
	emit("repositoryDumpEnd", struct{}{})
	emit("complete", map[string]int{"status": 0})
	if err := events.Close(); err != nil {
		t.Fatal(err)
	}
	meta, err := os.Stat(events.Name())
	if err != nil || meta.Size() <= 4<<20 {
		t.Fatal("fixture did not cross prior stdout ceiling", err)
	}
	// Use only a private synthetic event stream for this parser test. The
	// separate authenticated fixture tests real stock Lore data transfer.
	cli := filepath.Join(scratch, "fixture-cli")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\nexec cat dump.json\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := loreManifest(context.Background(), cli, scratch, pin, nil, true)
	if err != nil || len(got) != files {
		t.Fatalf("large tree not read: %d files: %v", len(got), err)
	}
}

func TestLoreManifestAcceptsCallerBitsAndDeprecatedNamesButNotLinks(t *testing.T) {
	for _, tc := range []struct {
		name     string
		flags    uint32
		mode     uint32
		typeData string
		want     bool
	}{
		{"caller flags on a regular file", 5, 0o644, "addr native", true},
		{"link is not a file", 2, 0, "link other", false},
		{"staged bits are not persisted file metadata", 0x11, 0, "addr native", false},
		{"mode outside caller mask", 1, 0x2000, "addr native", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scratch := t.TempDir()
			pin := strings.Repeat("a", 64)
			node, err := json.Marshal(loreNode{Name: "file", TypeData: tc.typeData, Mode: tc.mode, Flags: tc.flags})
			if err != nil {
				t.Fatal(err)
			}
			script := fmt.Sprintf(`#!/bin/sh
cat <<'DUMP'
{"tagName":"repositoryDumpBegin","data":{"revision":%q}}
{"tagName":"repositoryStateDumpNode","data":%s}
{"tagName":"repositoryDumpEnd","data":{}}
{"tagName":"complete","data":{"status":0}}
DUMP
`, pin, node)
			bin := filepath.Join(scratch, "fixture-cli")
			if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			nodes, err := loreManifest(t.Context(), bin, scratch, pin, nil, true)
			if tc.want != (err == nil && len(nodes) == 1) {
				t.Fatalf("unsupported or unexpected native metadata: %v", err)
			}
		})
	}
}
