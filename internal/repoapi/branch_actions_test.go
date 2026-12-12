package repoapi

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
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
		`{"name":"large","typeData":"addr hash","size":4294967297}`,
		`{"name":"device/NUL.txt","typeData":"addr hash","size":1}`,
		`{"name":"foo./bar","typeData":"addr hash","size":1}`,
		`{"name":"stuff/port ","typeData":"addr hash","size":1}`,
	} {
		events := parseLoreEvents(fmt.Sprintf(`{"tagName":"repositoryDumpBegin","data":{"revision":"%s"}}
{"tagName":"repositoryStateDumpNode","data":%s}
{"tagName":"repositoryDumpEnd","data":{}}`, revision, node))
		if _, err := branchSnapshotManifest(walkSnapshotTestEvents(events), revision, (*instanceconfig.Manager)(nil).SnapshotDownloads()); err == nil {
			t.Fatalf("snapshot accepted invalid node %s", node)
		}
	}
}

func TestSnapshotRejectsPortableAliases(t *testing.T) {
	revision := strings.Repeat("d", 64)
	for _, paths := range [][2]string{{"Docs/Foo", "docs/foo"}, {"Docs/Foo", "docs/bar"}, {"dir", "dir/child"}, {"café", "cafe\u0301"}} {
		events := parseLoreEvents(fmt.Sprintf(`{"tagName":"repositoryDumpBegin","data":{"revision":"%s"}}
{"tagName":"repositoryStateDumpNode","data":{"name":%q,"typeData":"addr hash","size":1}}
{"tagName":"repositoryStateDumpNode","data":{"name":%q,"typeData":"addr hash","size":1}}
{"tagName":"repositoryDumpEnd","data":{}}`, revision, paths[0], paths[1]))
		if _, err := branchSnapshotManifest(walkSnapshotTestEvents(events), revision, (*instanceconfig.Manager)(nil).SnapshotDownloads()); err == nil {
			t.Fatalf("snapshot accepted aliased nodes %v", paths)
		}
	}
}

func walkSnapshotTestEvents(events []loreEvent) func(func(string, json.RawMessage) error) error {
	return func(visit func(string, json.RawMessage) error) error {
		for _, event := range events {
			if err := visit(event.TagName, event.Data); err != nil {
				return err
			}
		}
		return nil
	}
}

func TestSnapshotManifestOperatorLimits(t *testing.T) {
	revision := strings.Repeat("a", 64)
	defaults := (*instanceconfig.Manager)(nil).SnapshotDownloads()
	tests := []struct {
		name      string
		count     int
		perFile   uint64
		policy    instanceconfig.SnapshotDownloadPolicy
		wantLarge bool
	}{
		{"well below default", 5000, 1, defaults, false},
		{"default path ceiling", defaults.MaxPaths + 1, 1, defaults, true},
		{"default byte ceiling", 1, defaults.MaxBytes + 1, defaults, true},
		{"lowered operator allowance", 3, 2, instanceconfig.SnapshotDownloadPolicy{MaxPaths: 3, MaxBytes: 5}, true},
		{"raised operator allowance", defaults.MaxPaths + 1, 1, instanceconfig.SnapshotDownloadPolicy{MaxPaths: defaults.MaxPaths + 1, MaxBytes: defaults.MaxBytes}, false},
		{"ZIP64-sized operator allowance", 1, defaults.MaxBytes + 1, instanceconfig.SnapshotDownloadPolicy{MaxPaths: 2, MaxBytes: defaults.MaxBytes + 1}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			snapshot, err := branchSnapshotManifest(func(emit func(string, json.RawMessage) error) error {
				if err := emit("repositoryDumpBegin", json.RawMessage(fmt.Sprintf(`{"revision":%q}`, revision))); err != nil {
					return err
				}
				for i := range tc.count {
					if err := emit("repositoryStateDumpNode", json.RawMessage(fmt.Sprintf(`{"name":"%06d.txt","typeData":"addr hash","size":%d}`, i, tc.perFile))); err != nil {
						return err
					}
				}
				return emit("repositoryDumpEnd", json.RawMessage(`{}`))
			}, revision, tc.policy)
			if tc.wantLarge {
				if !errors.Is(err, errBranchSnapshotSize) {
					t.Fatalf("oversized manifest = %v", err)
				}
			} else if err != nil || len(snapshot.files) != tc.count || snapshot.paths != tc.count || snapshot.bytes != uint64(tc.count)*tc.perFile {
				t.Fatalf("unexpected manifest: files=%d paths=%d bytes=%d err=%v", len(snapshot.files), snapshot.paths, snapshot.bytes, err)
			}
		})
	}
}

type cancelSnapshotWrite struct {
	cancel context.CancelFunc
	bytes.Buffer
}

func (w *cancelSnapshotWrite) Write(p []byte) (int, error) {
	w.cancel()
	return w.Buffer.Write(p)
}

func TestCancellationDoesNotFinalizeSnapshot(t *testing.T) {
	dir := t.TempDir()
	payload := make([]byte, 256<<10)
	if _, err := rand.Read(payload); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "asset"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := &cancelSnapshotWrite{cancel: cancel}
	err := zipBranchSnapshot(ctx, w, dir, []snapshotEntry{{"asset", int64(len(payload))}}, 1<<20)
	if !errors.Is(err, context.Canceled) || w.Len() == 0 {
		t.Fatalf("write did not cancel archive preparation: %d bytes, %v", w.Len(), err)
	}
	if _, err := zip.NewReader(bytes.NewReader(w.Bytes()), int64(w.Len())); err == nil {
		t.Fatal("canceled archive unexpectedly has a valid ZIP index")
	}
}
