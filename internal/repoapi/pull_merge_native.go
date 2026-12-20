package repoapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
)

// Branch creation still has its own separate scratch threshold.
const mergeMaxBytes = 512 << 20

var errNativeMergeConflict = errors.New("Lore found merge conflicts; resolve them in the native client before opening a new pull request")

func fullMergeHash(value string, length int) bool {
	return len(value) == length && isRevisionHash(value) && strings.Trim(value, "0") != ""
}

func (s *Server) mergeLore(ctx context.Context, dir, token string, offline bool, args ...string) ([]loreEvent, error) {
	return s.readMergeLore(ctx, dir, token, offline, append([]string{"--no-block"}, args...)...)
}

// readMergeLore uses the calling context and native CLI deadline, allowing a
// read to wait for another command using the managed workspace. Merge actions
// use mergeLore above to keep their existing fail-fast lock semantics.
func (s *Server) readMergeLore(ctx context.Context, dir, token string, offline bool, args ...string) ([]loreEvent, error) {
	if token != "" && !offline {
		args = append([]string{"--access-token", token}, args...)
	}
	return s.runLore(ctx, dir, offline, args...)
}

func (s *Server) actualMergeBranch(ctx context.Context, dir, token, id string) (string, error) {
	return s.mergeBranchTip(ctx, dir, token, id, s.mergeLore)
}

type mergeRemoteReader func(context.Context, string, string, bool, ...string) ([]loreEvent, error)

func (s *Server) mergeBranchTip(ctx context.Context, dir, token, id string, read mergeRemoteReader) (string, error) {
	events, err := read(ctx, dir, token, false, "--remote", "branch", "info", id)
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
	return s.remoteMergeHistory(ctx, dir, token, pull, s.mergeLore)
}

func (s *Server) remoteMergeHistory(ctx context.Context, dir, token string, pull mergePullRecord, read mergeRemoteReader) bool {
	tip, err := s.mergeBranchTip(ctx, dir, token, pull.TargetBranchID, read)
	if err != nil {
		return false
	}
	if strings.EqualFold(tip, pull.MergeRevision) {
		return true
	}
	events, err := read(ctx, dir, token, false, "--remote", "history", "--revision", pull.TargetBranchID+"@"+tip, "--only-branch", "100")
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

func (s *Server) preparePullMerge(ctx context.Context, workspace, user string, repo *repository, pull mergePullRecord, isMirror bool) (string, string, error) {
	return s.preparePullMergeWithIssuer(ctx, workspace, repo, pull, isMirror, "", func(ctx context.Context) (string, func(), error) {
		token, err := s.accessToken(ctx, user)
		return token, func() {}, err
	})
}

type mergeStageRead func(context.Context) (string, func(), error)

func (s *Server) preparePullMergeWithIssuer(ctx context.Context, workspace string, repo *repository, pull mergePullRecord, isMirror bool, jobRoot string, issuer mergeStageRead) (string, string, error) {
	cli, ok := s.lore.(interface {
		BinaryPath() string
		MirrorReadEnvironment(string, string) []string
		RunMirrorMerge(context.Context, string, string, ...string) (string, error)
	})
	if !ok {
		return "", "", errors.New("streaming native Lore merges are unavailable")
	}
	parent := s.mergeRoot(isMirror)
	if jobRoot != "" {
		parent = jobRoot
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", "", errors.New("unable to create an isolated merge directory")
	}
	staging, err := os.MkdirTemp(parent, "prepare-")
	if err != nil {
		return "", "", errors.New("unable to create an isolated merge directory")
	}
	defer os.RemoveAll(staging)
	dir := filepath.Join(staging, "clone")
	var usage []mirrorbridge.LoreMergeTreeUsage
	var scratchEstimate uint64
	for _, pin := range []string{pull.BaseRevision, pull.HeadRevision} {
		token, release, err := issuer(ctx)
		if err != nil {
			return "", "", errors.New("native Lore credential unavailable")
		}
		env := cli.MirrorReadEnvironment(staging, token)
		if isMirror {
			err := mirrorbridge.VerifyRemoteLoreTree(ctx, cli.BinaryPath(), workspace, pin, env)
			release()
			if err != nil {
				return "", "", errors.New("pinned mirror resolution contains an unavailable or unsupported tree")
			}
		} else {
			tree, err := mirrorbridge.InspectRemoteLoreMergeTree(ctx, cli.BinaryPath(), workspace, pin, env)
			release()
			if err != nil {
				return "", "", errors.New("pinned merge revision contains an unavailable or unsupported tree")
			}
			if tree.Entries == 0 {
				return "", "", errors.New("native Lore did not return a verifiable pinned tree")
			}
			usage = append(usage, tree)
		}
	}
	if !isMirror {
		required, err := mergeDiskBudget(usage)
		if err != nil {
			return "", "", err
		}
		scratchEstimate = required
		guarded, stop, err := guardMergeDisk(ctx, staging, required)
		if err != nil {
			return "", "", err
		}
		defer stop()
		ctx = guarded
	}
	// Pin selection is verified against the actual checkout before any
	// merge. Use a fresh scoped credential for each long native phase.
	token, release, err := issuer(ctx)
	if err != nil {
		return "", "", errors.New("native Lore credential unavailable")
	}
	cloneArgs := []string{"--cache", "clone", "--revision", pull.TargetBranchID + "@" + pull.BaseRevision}
	if !isMirror {
		// Lore's compaction threshold is not a filesystem quota; set
		// it from this operation's estimate instead of the default.
		cloneArgs = append(cloneArgs, "--max-size", strconv.FormatUint(scratchEstimate, 10))
	}
	err = s.runMirrorTransfer(ctx, staging, token, append(cloneArgs, s.remoteURL(repo), dir)...)
	release()
	if err != nil {
		if errors.Is(context.Cause(ctx), errMergeDisk) {
			return "", "", errMergeDisk
		}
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
	token, release, err = issuer(ctx)
	if err != nil {
		return "", "", errors.New("native Lore credential unavailable")
	}
	args := []string{"--cache", "branch", "merge", "start", "--ignore-links", pull.SourceBranchID, "--message=" + message}
	raw, err := cli.RunMirrorMerge(ctx, dir, token, args...)
	release()
	if err != nil {
		if errors.Is(context.Cause(ctx), errMergeDisk) {
			return "", "", errMergeDisk
		}
		return "", "", errors.New("native Lore could not prepare a clean merge")
	}
	candidate, err := verifyMergeCandidate(parseLoreEvents(raw), repo, pull)
	if err != nil {
		return "", "", err
	}
	if err := context.Cause(ctx); err != nil {
		return "", "", err
	}
	if !isMirror {
		// The result can combine names that were safe on each input but
		// alias one another in the merged tree. Validate locally before claim.
		if err := mirrorbridge.VerifyLocalLoreMergeTree(ctx, cli.BinaryPath(), dir, candidate, cli.MirrorReadEnvironment(staging, "")); err != nil {
			if errors.Is(context.Cause(ctx), errMergeDisk) {
				return "", "", errMergeDisk
			}
			return "", "", errors.New("the isolated native merge produced an unverifiable or unsupported tree")
		}
		if available, err := mergeAvailableDisk(staging); err != nil || available < mergeDiskReserve {
			return "", "", errMergeDisk
		}
	}
	ready := s.preparedMergePath(pull.ID, candidate, isMirror)
	if jobRoot != "" {
		ready = filepath.Join(jobRoot, "prepared")
	}
	if err := os.Rename(dir, ready); err != nil {
		return "", "", errors.New("unable to retain the verified merge for safe retry")
	}
	return candidate, ready, nil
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

// verifiedBareCheckout prepares a private metadata-only checkout in the
// caller's temporary directory. Verify both the repository and current pin
// without materializing working files or caching the full repository.
func (s *Server) verifiedBareCheckout(ctx context.Context, staging, token string, repo *repository, branch, revision string) (string, bool) {
	dir := filepath.Join(staging, "bare")
	if err := s.runMirrorTransfer(ctx, staging, token, "clone", "--bare", "--max-size", "67108864",
		"--revision", branch+"@"+revision, s.remoteURL(repo), dir); err != nil || !mergeCloneMatches(dir, repo) {
		return "", false
	}
	anchor, err := s.mergeLore(ctx, dir, "", true, "branch", "list")
	return dir, err == nil && hasMergeBranch(anchor, branch, revision)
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
