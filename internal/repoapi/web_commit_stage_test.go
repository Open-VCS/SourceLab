package repoapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWebCommitStageBatchBounds(t *testing.T) {
	boundedBytes := make([]string, 150)
	for i := range boundedBytes {
		boundedBytes[i] = fmt.Sprintf("Dir/%03d-%s.txt", i, strings.Repeat("é", 120))
	}
	countPaths := func(n int) []string {
		paths := make([]string, n)
		for i := range paths {
			paths[i] = fmt.Sprintf("Content/file %04d.txt", i)
		}
		return paths
	}
	for _, test := range []struct {
		name  string
		files []string
		calls int
	}{
		{"empty", nil, 0},
		{"literal", []string{"--scan", "move", "a directory/file.txt"}, 1},
		{"257 selected paths", countPaths(257), 1},
		{"count bound", countPaths(1200), 3},
		{"byte bound", boundedBytes, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			var staged []string
			count := 0
			workspace := t.TempDir()
			s := Server{lore: &fakeCLI{run: func(_ context.Context, dir string, offline bool, args []string) (string, error) {
				if !offline || dir != workspace || len(args) <= 3 || !slices.Equal(args[:3], []string{"--json", "stage", "--"}) {
					t.Fatalf("invalid stage invocation: offline=%v workspace=%q args=%v", offline, dir, args)
				}
				count++
				batch := args[3:]
				size := 0
				for _, path := range batch {
					size += len(path) + 1
				}
				if len(batch) > maxWebStagePaths || size > maxWebStagePathBytes {
					t.Fatalf("stage exceeded budget: %d paths, %d bytes", len(batch), size)
				}
				staged = append(staged, batch...)
				return "", nil
			}}}
			if err := s.stageWebCommitPaths(t.Context(), workspace, test.files); err != nil {
				t.Fatal(err)
			}
			if count != test.calls || !slices.Equal(staged, test.files) {
				t.Fatalf("stage made %d calls for %d paths; want %d exact calls", count, len(staged), test.calls)
			}
		})
	}
}

func TestWebCommitFailedStageDoesNotCommit(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertActiveRepository(t, db, seed, "public")
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, storageID), 0o700); err != nil {
		t.Fatal(err)
	}
	calls := 0
	cli := &fakeCLI{run: func(_ context.Context, _ string, _ bool, args []string) (string, error) {
		calls++
		if len(args) < 4 || args[1] != "stage" || args[2] != "--" || calls > 2 {
			t.Fatalf("unexpected native operation after failed stage: %v", args)
		}
		if calls == 2 {
			return "", errors.New("simulated staging failure")
		}
		return "", nil
	}}
	mux := newTestMux(t, db, cli, root)
	path := "/api/v1/repos/" + repoID + "/commit"
	for _, invalid := range []string{"../bad", "invalid\x00name", strings.Repeat("x", maxWebStagePathBytes)} {
		rec := request(t, mux, http.MethodPost, path, seed.OwnerID,
			map[string]any{"message": "invalid selection", "files": []string{"valid.txt", invalid}})
		if rec.Code != http.StatusUnprocessableEntity || calls != 0 {
			t.Fatalf("invalid selection status=%d calls=%d", rec.Code, calls)
		}
	}
	files := make([]string, 2*maxWebStagePaths+1)
	for i := range files {
		files[i] = fmt.Sprintf("selected-%04d.txt", i)
	}
	rec := request(t, mux, http.MethodPost, path, seed.OwnerID,
		map[string]any{"message": "do not commit on failure", "files": files})
	if rec.Code != http.StatusInternalServerError || calls != 2 || !strings.Contains(rec.Body.String(), "stage failed") {
		t.Fatalf("stage failure status=%d calls=%d response=%s", rec.Code, calls, rec.Body)
	}
}
