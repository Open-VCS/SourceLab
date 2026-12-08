package repoapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
)

const mergeMaxBytes = 512 << 20

var errNativeMergeConflict = errors.New("Lore found merge conflicts; resolve them in the native client before opening a new pull request")

func fullMergeHash(value string, length int) bool {
	return len(value) == length && isRevisionHash(value) && strings.Trim(value, "0") != ""
}

func (s *Server) mergeLore(ctx context.Context, dir, token string, offline bool, args ...string) ([]loreEvent, error) {
	flags := []string{"--no-block"}
	if token != "" && !offline {
		flags = append(flags, "--access-token", token)
	}
	return s.runLore(ctx, dir, offline, append(flags, args...)...)
}

func (s *Server) actualMergeBranch(ctx context.Context, dir, token, id string) (string, error) {
	events, err := s.mergeLore(ctx, dir, token, false, "--remote", "branch", "info", id)
	if err != nil {
		return "", err
	}
	for _, event := range events {
		if event.TagName != "branchInfo" {
			continue
		}
		var row struct {
			ID, LatestRemote string
			Archived         bool
		}
		if json.Unmarshal(event.Data, &row) == nil && strings.EqualFold(row.ID, id) && !row.Archived && fullMergeHash(row.LatestRemote, 64) {
			return row.LatestRemote, nil
		}
	}
	return "", errors.New("native branch is missing or unavailable")
}

func (s *Server) hasRemoteMergeHistory(ctx context.Context, dir, token string, pull mergePullRecord) bool {
	tip, err := s.actualMergeBranch(ctx, dir, token, pull.TargetBranchID)
	if err != nil {
		return false
	}
	if strings.EqualFold(tip, pull.MergeRevision) {
		return true
	}
	events, err := s.mergeLore(ctx, dir, token, false, "--remote", "history", "--revision", pull.TargetBranchID+"@"+tip, "--only-branch", "100")
	if err != nil {
		return false
	}
	parent := tip
	for _, ev := range events {
		if ev.TagName != "revisionHistoryEntry" {
			continue
		}
		var row struct {
			Revision string
			Parent   [2]string
		}
		if json.Unmarshal(ev.Data, &row) != nil || !strings.EqualFold(row.Revision, parent) {
			return false
		}
		if strings.EqualFold(row.Revision, pull.MergeRevision) {
			return true
		}
		parent = row.Parent[0]
	}
	return false
}

func (s *Server) preparePullMerge(ctx context.Context, workspace, token string, repo *repository, pull mergePullRecord, isMirror bool) (string, string, error) {
	parent := s.mergeRoot(isMirror)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", "", errors.New("unable to create an isolated merge directory")
	}
	staging, err := os.MkdirTemp(parent, "prepare-")
	if err != nil {
		return "", "", errors.New("unable to create an isolated merge directory")
	}
	defer os.RemoveAll(staging)
	dir := filepath.Join(staging, "clone")
	for _, pin := range []string{pull.BaseRevision, pull.HeadRevision} {
		if isMirror {
			cli, ok := s.lore.(interface {
				BinaryPath() string
				MirrorReadEnvironment(string, string) []string
			})
			if !ok {
				return "", "", errors.New("streaming native mirror approval unavailable")
			}
			if err := mirrorbridge.VerifyRemoteLoreTree(ctx, cli.BinaryPath(), workspace, pin, cli.MirrorReadEnvironment(staging, token)); err != nil {
				return "", "", errors.New("pinned mirror resolution contains an unavailable or unsupported tree")
			}
		} else {
			events, err := s.mergeLore(ctx, workspace, token, false, "--remote", "repository", "dump", "--revision", pin)
			if err != nil {
				return "", "", errors.New("could not validate the pinned trees within the web merge limit")
			}
			if err := mergeableTree(events); err != nil {
				return "", "", err
			}
		}
	}
	// Pin selection is checked again before preparing a commit. The remote
	// branch may have advanced since the readiness read.
	args := []string{"--cache", "clone", "--revision", pull.TargetBranchID + "@" + pull.BaseRevision}
	if isMirror {
		err = s.runMirrorTransfer(ctx, staging, token, append(args, s.remoteURL(repo), dir)...)
	} else {
		_, err = s.mergeLore(ctx, staging, token, false, append(args, "--max-size", fmt.Sprint(2*mergeMaxBytes), s.remoteURL(repo), dir)...)
	}
	if err != nil {
		return "", "", errors.New("native Lore could not clone the target branch")
	}

	if !mergeCloneMatches(dir, repo) {
		return "", "", errors.New("the isolated clone did not match the repository identity")
	}
	before, err := s.mergeLore(ctx, dir, "", true, "branch", "list")
	if err != nil || !hasMergeBranch(before, pull.TargetBranchID, pull.BaseRevision) {
		return "", "", errors.New("the pinned target is no longer the isolated clone's head")
	}
	settings, err := s.readPullSettings(ctx, repo.ID)
	if err != nil {
		return "", "", errors.New("could not read repository merge settings")
	}
	message, err := renderMergeMessage(settings.MergeMessageTemplate, pull)
	if err != nil {
		return "", "", errors.New("could not render the merge message; check the repository template")
	}
	if strings.TrimSpace(message) == "" {
		return "", "", errors.New("the merge message rendered blank; check the repository template")
	}
	args = []string{"--cache", "branch", "merge", "start", "--ignore-links", pull.SourceBranchID, "--message=" + message}
	var events []loreEvent
	if isMirror {
		cli, ok := s.lore.(interface {
			RunMirrorMerge(context.Context, string, string, ...string) (string, error)
		})
		if !ok {
			return "", "", errors.New("streaming native mirror merge unavailable")
		}
		var raw string
		raw, err = cli.RunMirrorMerge(ctx, dir, token, args...)
		events = parseLoreEvents(raw)
	} else {
		events, err = s.mergeLore(ctx, dir, token, false, args...)
	}

	if err != nil {
		return "", "", errors.New("native Lore could not prepare a clean merge")
	}
	candidate, err := verifyMergeCandidate(events, repo, pull)
	if err != nil {
		return "", "", err
	}
	ready := s.preparedMergePath(pull.ID, candidate, isMirror)
	if err := os.Rename(dir, ready); err != nil {
		return "", "", errors.New("unable to retain the verified merge for safe retry")
	}
	return candidate, ready, nil
}

func mergeableTree(events []loreEvent) error {
	var size uint64
	nodes := 0
	for _, event := range events {
		if event.TagName != "repositoryStateDumpNode" {
			continue
		}
		var node struct {
			Size     uint64
			TypeData string
			Flags    uint32
		}
		if json.Unmarshal(event.Data, &node) != nil || node.TypeData == "" {
			return errors.New("native Lore returned an unreadable pinned tree")
		}
		if node.Flags&2 != 0 || strings.HasPrefix(node.TypeData, "link ") {
			return errors.New("web merge does not support branches containing linked repositories")
		}
		if node.Size > mergeMaxBytes-size {
			return errors.New("a pinned tree exceeds the 512 MiB web merge limit")
		}
		size += node.Size
		nodes++
	}
	if nodes == 0 {
		return errors.New("native Lore did not return a verifiable pinned tree")
	}
	return nil
}

func verifyMergeCandidate(events []loreEvent, repo *repository, pull mergePullRecord) (string, error) {
	var candidate struct{ Repository, Branch, Revision, Parent, ParentOther string }
	began, ended, committed := false, false, false
	for _, ev := range events {
		switch ev.TagName {
		case "branchMergeStartBegin":
			var start struct{ Branch, Revision string }
			if began || json.Unmarshal(ev.Data, &start) != nil || !strings.EqualFold(start.Branch, pull.SourceBranchID) ||
				!strings.EqualFold(start.Revision, pull.HeadRevision) {
				return "", errors.New("native Lore did not merge the pinned source revision")
			}
			began = true
		case "branchMergeStartEnd":
			var end struct{ HasConflicts *int }
			if ended || json.Unmarshal(ev.Data, &end) != nil || end.HasConflicts == nil {
				return "", errors.New("native Lore did not report a verifiable merge outcome")
			}
			if *end.HasConflicts != 0 {
				return "", errNativeMergeConflict
			}
			ended = true
		case "revisionCommitRevision":
			if committed || json.Unmarshal(ev.Data, &candidate) != nil {
				return "", errors.New("native Lore produced an ambiguous merge commit")
			}
			committed = true
		}
	}
	if !began || !ended || !committed || repo.LoreRepositoryID == nil ||
		!strings.EqualFold(candidate.Repository, *repo.LoreRepositoryID) || !strings.EqualFold(candidate.Branch, pull.TargetBranchID) ||
		!strings.EqualFold(candidate.Parent, pull.BaseRevision) || !strings.EqualFold(candidate.ParentOther, pull.HeadRevision) ||
		!fullMergeHash(candidate.Revision, 64) {
		return "", errors.New("native Lore did not produce a merge commit with both pinned parents")
	}
	return strings.ToLower(candidate.Revision), nil
}

func mergeCloneMatches(dir string, repo *repository) bool {
	if repo.LoreRepositoryID == nil {
		return false
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dir, ".lore", "id"))
	return err == nil && len(data) == 16 && strings.EqualFold(hex.EncodeToString(data), *repo.LoreRepositoryID)
}

func hasMergeBranch(events []loreEvent, branchID, latest string) bool {
	for _, ev := range events {
		if ev.TagName != "branchListEntry" {
			continue
		}
		var row struct {
			pullBranch
			IsCurrent bool
		}
		if json.Unmarshal(ev.Data, &row) == nil && row.IsCurrent && !row.Archived &&
			strings.EqualFold(row.ID, branchID) && strings.EqualFold(row.Latest, latest) {
			return true
		}
	}
	return false
}

func (s *Server) validPreparedMerge(ctx context.Context, dir string, repo *repository, pull mergePullRecord) bool {
	if !mergeCloneMatches(dir, repo) {
		return false
	}
	events, err := s.mergeLore(ctx, dir, "", true, "branch", "list")
	if err != nil || !hasMergeBranch(events, pull.TargetBranchID, pull.MergeRevision) {
		return false
	}
	events, err = s.mergeLore(ctx, dir, "", true, "revision", "info", pull.MergeRevision)
	if err != nil {
		return false
	}
	for _, ev := range events {
		if ev.TagName != "revisionInfo" {
			continue
		}
		var row struct {
			Repository, Revision string
			Parent               [2]string
		}
		if json.Unmarshal(ev.Data, &row) == nil && strings.EqualFold(row.Repository, *repo.LoreRepositoryID) &&
			strings.EqualFold(row.Revision, pull.MergeRevision) && strings.EqualFold(row.Parent[0], pull.BaseRevision) &&
			strings.EqualFold(row.Parent[1], pull.HeadRevision) {
			return true
		}
	}
	return false
}
