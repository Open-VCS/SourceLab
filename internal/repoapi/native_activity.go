package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/workfeed"
	"gorm.io/gorm"
)

var errNativeHeads = errors.New("unable to verify remote Lore branch heads")

// NativeActivityReader creates an opt-in, read-only adapter for workfeed.
// Never uses local heads as a fallback or allows a public stranger to
// establish a shared reconciliation baseline.
func NativeActivityReader(db *gorm.DB, cli LoreCLI, opts Options) workfeed.RemoteHeadReader {
	if db == nil || cli == nil || opts.Tokens == nil || strings.TrimSpace(opts.RemoteBaseURL) == "" {
		return nil
	}
	s := &Server{orm: db, lore: cli, root: opts.Root, remote: opts.RemoteBaseURL, tokens: opts.Tokens, managedWorkspaceRemote: opts.ManagedWorkspaceRemote}
	return func(ctx context.Context, callerID, repoID string) ([]workfeed.RemoteHead, error) {
		if callerID == "" || !isUUID(repoID) {
			return nil, errNativeHeads
		}
		repo, err := s.repositoryForView(ctx, repoID, callerID)
		if err != nil || repo.ProvisioningState != "active" {
			return nil, errNativeHeads
		}
		participant, err := s.canView(ctx, repo, callerID)
		if err != nil || !participant {
			return nil, errNativeHeads
		}
		workspace, err := s.repositoryWorkspace(ctx, repo)
		if err != nil {
			return nil, errNativeHeads
		}
		token, err := s.accessToken(ctx, callerID)
		if err != nil || strings.TrimSpace(token) == "" {
			return nil, errNativeHeads
		}
		events, err := s.runLore(ctx, workspace, false, "--access-token", token, "--remote", "branch", "list")
		if err != nil {
			return nil, errNativeHeads
		}
		return confirmedRemoteHeads(events)
	}
}

// A baseline needs a complete remote listing, not merely a process that
// printed some branches and exited. Archive and zero hashes are legitimate
// entries but are not active committed branch heads.
func confirmedRemoteHeads(events []loreEvent) ([]workfeed.RemoteHead, error) {
	return confirmedRemoteBranches(events, false)
}

// The observer uses the inventory only to discover branch IDs. A listing's
// stale latest/archived metadata must not decide which IDs have fresh tips.
func confirmedRemoteBranches(events []loreEvent, includeInactive bool) ([]workfeed.RemoteHead, error) {
	return confirmedRemoteBranchesLimited(events, includeInactive, workfeed.MaxRemoteHeads)
}

func confirmedRemoteBranchesLimited(events []loreEvent, includeInactive bool, limit int) ([]workfeed.RemoteHead, error) {
	var start, finish, complete bool
	var count int
	seen := make(map[string]bool)
	heads := make([]workfeed.RemoteHead, 0)
	for _, event := range events {
		switch event.TagName {
		case "branchListBegin", "branchListEntry", "branchListEnd":
			var data struct {
				pullBranch
				Location string
				Count    *int
			}
			if complete || json.Unmarshal(event.Data, &data) != nil || data.Location != "remote" {
				return nil, errNativeHeads
			}
			switch event.TagName {
			case "branchListBegin":
				if start {
					return nil, errNativeHeads
				}
				start = true
			case "branchListEntry":
				if !start || finish || count >= limit || len(data.ID) != 32 || !isRevisionHash(data.ID) || seen[data.ID] ||
					len(data.Latest) != 64 || !isRevisionHash(data.Latest) {
					return nil, errNativeHeads
				}
				count++
				seen[data.ID] = true
				if includeInactive || (!data.Archived && strings.Trim(data.Latest, "0") != "") {
					heads = append(heads, workfeed.RemoteHead{BranchID: data.ID, BranchLabel: data.label(), Revision: data.Latest})
				}
			case "branchListEnd":
				if !start || finish || data.Count == nil || *data.Count != count {
					return nil, errNativeHeads
				}
				finish = true
			}
		case "complete":
			var data struct{ Status *int }
			if complete || !finish || json.Unmarshal(event.Data, &data) != nil || data.Status == nil || *data.Status != 0 {
				return nil, errNativeHeads
			}
			complete = true
		}
	}
	if !complete {
		return nil, errNativeHeads
	}
	return heads, nil
}
