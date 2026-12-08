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

func TestRemoteLoreReadRenewsEnvironmentBetweenNativeCommands(t *testing.T) {
	scratch := t.TempDir()
	pin := strings.Repeat("a", 64)
	addr := "addr " + strings.Repeat("b", 64)
	fixture := fmt.Sprintf(`#!/bin/sh
case "$LORE_ACCESS_TOKEN" in
	token-1)
		case " $* " in *" repository dump "*) ;; *) exit 1 ;; esac
		cat <<'DUMP'
{"tagName":"repositoryDumpBegin","data":{"revision":%q}}
{"tagName":"repositoryStateDumpNode","data":{"name":"one","typeData":%q,"size":1}}
{"tagName":"repositoryStateDumpNode","data":{"name":"two","typeData":%q,"size":1}}
{"tagName":"repositoryDumpEnd","data":{}}
{"tagName":"complete","data":{"status":0}}
DUMP
		;;
	token-2|token-3)
		case "$LORE_ACCESS_TOKEN:$*" in
			token-2:*--path=one*|token-3:*--path=two*) ;;
			*) exit 1 ;;
		esac
		while [ "$#" -gt 0 ] && [ "$1" != "--output" ]; do shift; done
		[ "$#" -eq 2 ] || exit 1
		printf x >"$2"
		printf '%%s\n' '{"tagName":"complete","data":{"status":0}}'
		;;
	*) exit 1 ;;
esac
`, pin, addr, addr)
	cli := filepath.Join(scratch, "fixture-cli")
	if err := os.WriteFile(cli, []byte(fixture), 0o700); err != nil {
		t.Fatal(err)
	}
	calls := 0
	snap, err := ReadRemoteLoreSnapshotWithEnvironment(t.Context(), cli, scratch, pin, scratch, func(context.Context) ([]string, error) {
		calls++
		return []string{fmt.Sprintf("LORE_ACCESS_TOKEN=token-%d", calls)}, nil
	})
	if err != nil || len(snap.Files) != 2 || calls != 3 {
		t.Fatalf("renewed snapshot used %d environments, got %d files, err=%v", calls, len(snap.Files), err)
	}
}
