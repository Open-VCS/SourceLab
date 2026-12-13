package mirrorbridge

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoreCandidateReportsScratchFilesystemBeforeNativeStage(t *testing.T) {
	root := t.TempDir()
	source := Snapshot{
		VCS: "git", Revision: strings.Repeat("a", 40),
		Files: []File{{Path: "README.md", Data: []byte("candidate")}},
	}
	dir := filepath.Join(root, "missing", "checkout")
	_, err := loreCandidate(context.Background(), filepath.Join(root, "unused"), dir, "", source, nil, LoreCandidateEnvironment{}, nil)
	if !errors.Is(err, ErrLoreCandidateFiles) || !errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrLoreCandidateStage) {
		t.Fatalf("verification scratch failure lost filesystem phase: %v", err)
	}
}
