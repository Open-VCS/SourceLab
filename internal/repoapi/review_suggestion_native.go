package repoapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Open-VCS/VersionLab/internal/mirrorbridge"
)

func reviewFileBytes(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, suggestionFileLimit+suggestionTextLimit+1))
	if err != nil || len(data) > suggestionFileLimit+suggestionTextLimit {
		return nil, errors.New("suggestion file is unavailable or too large")
	}
	return data, nil
}

func suggestionDigest(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func (s *Server) suggestionBranchTip(ctx context.Context, workspace, token, branch string) (string, error) {
	events, err := s.runMirrorLore(ctx, workspace, token, false, "--remote", "branch", "info", branch)
	if err != nil {
		return "", err
	}
	for _, event := range events {
		if event.TagName != "branchInfo" {
			continue
		}
		var native struct {
			ID, LatestRemote string
			Archived         bool
		}
		if json.Unmarshal(event.Data, &native) == nil && native.ID == branch && !native.Archived && fullMergeHash(native.LatestRemote, 64) {
			return native.LatestRemote, nil
		}
	}
	return "", errors.New("native source branch is unavailable")
}

func (s *Server) verifySuggestionFile(ctx context.Context, workspace, scratch, token string, row suggestionThread) error {
	cli, ok := s.lore.(interface {
		BinaryPath() string
		MirrorReadEnvironment(string, string) []string
	})
	if !ok || !validRepositoryPath(row.Path) {
		return errors.New("native review suggestions are unavailable")
	}
	return mirrorbridge.VerifyLoreSuggestionFile(ctx, cli.BinaryPath(), workspace, row.Head, row.Path,
		suggestionFileLimit, cli.MirrorReadEnvironment(scratch, token))
}

func (s *Server) fileAtSuggestionPin(ctx context.Context, dir, token, scratch, revision, name string, offline bool) ([]byte, error) {
	output := filepath.Join(scratch, "suggestion-content")
	_, err := s.runMirrorLore(ctx, dir, token, offline, "file", "write", "--revision", revision, "--path="+name, "--output", output)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(output)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return reviewFileBytes(file)
}

func (s *Server) makeSuggestionCandidate(ctx context.Context, repo *repository, pin mergePullRecord, row suggestionThread, workspace, token, scratch string) (string, string, error) {
	if err := s.verifySuggestionFile(ctx, workspace, scratch, token, row); err != nil {
		return "", "", err
	}
	dir := filepath.Join(scratch, "checkout")
	if err := s.runMirrorTransfer(ctx, scratch, token, "--cache", "clone", "--revision", pin.SourceBranchID+"@"+row.Head,
		"--root-file="+row.Path, s.remoteURL(repo), dir); err != nil {
		return "", "", err
	}
	if !mergeCloneMatches(dir, repo) {
		return "", "", errors.New("native suggestion checkout did not match repository")
	}
	events, err := s.mergeLore(ctx, dir, "", true, "branch", "list")
	if err != nil || !hasMergeBranch(events, pin.SourceBranchID, row.Head) {
		return "", "", errors.New("native suggestion checkout did not match source pin")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", "", err
	}
	defer root.Close()
	for parent := filepath.Dir(row.Path); parent != "."; parent = filepath.Dir(parent) {
		if info, err := root.Lstat(parent); err != nil || !info.IsDir() {
			return "", "", errors.New("invalid suggestion parent path")
		}
	}
	info, err := root.Lstat(row.Path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > suggestionFileLimit {
		return "", "", errors.New("invalid suggestion file")
	}
	file, err := root.Open(row.Path)
	if err != nil {
		return "", "", err
	}
	old, err := reviewFileBytes(file)
	err = errors.Join(err, file.Close())
	if err != nil || suggestionDigest(old) != row.OriginalSHA {
		return "", "", errors.New("native suggestion file differs from the reviewed bytes")
	}
	replacement, err := replaceSuggestion(old, row.StartLine, row.EndLine, row.Replacement)
	if err != nil {
		return "", "", err
	}
	file, err = root.OpenFile(row.Path, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return "", "", err
	}
	_, err = file.Write(replacement)
	if errors.Join(err, file.Close()) != nil {
		return "", "", errors.New("could not write the isolated replacement")
	}
	if _, err := s.mergeLore(ctx, dir, "", true, "stage", "--", row.Path); err != nil {
		return "", "", err
	}
	events, err = s.mergeLore(ctx, dir, "", true, "commit", "Apply VersionLab review suggestion "+row.ID)
	if err != nil {
		return "", "", err
	}
	var candidate string
	for _, e := range events {
		if e.TagName != "revisionCommitRevision" {
			continue
		}
		var commit struct{ Repository, Revision, Branch, Parent, ParentOther string }
		if json.Unmarshal(e.Data, &commit) != nil || candidate != "" || !fullMergeHash(commit.Revision, 64) ||
			commit.Repository != *repo.LoreRepositoryID || commit.Branch != pin.SourceBranchID ||
			commit.Parent != row.Head || commit.ParentOther != strings.Repeat("0", 64) {
			return "", "", errors.New("native suggestion commit did not match its exact parent")
		}
		candidate = commit.Revision
	}
	if candidate == "" || !s.verifySuggestionCandidate(ctx, dir, candidate, row) {
		return "", "", errors.New("native suggestion commit did not change exactly one existing file")
	}
	content, err := s.fileAtSuggestionPin(ctx, dir, "", scratch, candidate, row.Path, true)
	if err != nil || !bytes.Equal(content, replacement) {
		return "", "", errors.New("committed suggestion bytes differ from the replacement")
	}
	return candidate, dir, nil
}

func (s *Server) verifySuggestionCandidate(ctx context.Context, dir, rev string, row suggestionThread) bool {
	events, err := s.mergeLore(ctx, dir, "", true, "revision", "diff", row.Head, "--target", rev)
	if err != nil {
		return false
	}
	n := 0
	for _, e := range events {
		if e.TagName != "revisionDiffFile" {
			continue
		}
		var change struct {
			Path, FromPath, Action, OldAddress, NewAddress string
			OldIsFile, NewIsFile                           int
		}
		if json.Unmarshal(e.Data, &change) != nil || change.Path != row.Path || change.FromPath != "" ||
			change.Action != "keep" || change.OldIsFile != 1 || change.NewIsFile != 1 ||
			change.OldAddress == "" || change.NewAddress == "" || change.OldAddress == change.NewAddress {
			return false
		}
		n++
	}
	return n == 1
}
