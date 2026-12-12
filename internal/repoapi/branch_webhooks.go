package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Open-VCS/VersionLab/internal/repositoryhook"
	"gorm.io/gorm"
)

type branchReadTokens interface {
	LoreBranchReadToken(context.Context, string, string, string) (string, func(), error)
}

func (s *Server) configureBranchHooks() {
	scoped, ok := s.tokens.(branchReadTokens)
	if s.hooks == nil || !ok || s.lore == nil || strings.TrimSpace(s.remote) == "" {
		return
	}
	cli, ok := s.lore.(interface {
		RunWithAccessToken(context.Context, string, string, ...string) (string, error)
	})
	if !ok {
		return
	}
	s.hooks.ConfigureBranches(s.authorizeBranchObservation, func(ctx context.Context, sub repositoryhook.BranchSubscription) ([]repositoryhook.Tip, error) {
		repo, err := s.findRepository(ctx, sub.RepositoryID)
		if err != nil || repo == nil || repo.LoreRepositoryID == nil || *repo.LoreRepositoryID != sub.NativeID {
			return nil, errNativeHeads
		}
		dir, err := s.repositoryWorkspace(ctx, repo)
		if err != nil || !mergeCloneMatches(dir, repo) {
			return nil, errNativeHeads
		}
		token, done, err := scoped.LoreBranchReadToken(ctx, sub.ActorID, sub.RepositoryID, sub.NativeID)
		if err != nil {
			return nil, errNativeHeads
		}
		defer done()
		raw, err := cli.RunWithAccessToken(ctx, dir, token, "--json", "--no-block", "--no-gc", "--remote", "branch", "list")
		if err != nil {
			return nil, errNativeHeads
		}
		heads, err := confirmedRemoteBranches(parseLoreEvents(raw), true)
		if err != nil {
			return nil, err
		}
		// On v0.15.0 the remote list may still report an older revision after an
		// accepted push. Only the exact branch-info latestRemote is evidence.
		if len(heads) > 32 {
			return nil, errNativeHeads
		}
		out := make([]repositoryhook.Tip, 0, len(heads))
		for _, head := range heads {
			id := strings.ToLower(head.BranchID)
			raw, err := cli.RunWithAccessToken(ctx, dir, token, "--json", "--no-block", "--no-gc", "--remote", "branch", "info", id)
			if err != nil {
				return nil, errNativeHeads
			}
			tip, err := confirmedBranchTip(parseLoreEvents(raw), id)
			if err != nil {
				return nil, err
			}
			if tip.Revision != "" {
				out = append(out, tip)
			}
		}
		return out, nil
	})
}

func (s *Server) authorizeBranchObservation(ctx context.Context, orm *gorm.DB, sub repositoryhook.BranchSubscription) (bool, error) {
	scoped := &Server{orm: orm}
	repo, err := scoped.findRepository(ctx, sub.RepositoryID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if repo == nil || repo.Archived || repo.ProvisioningState != "active" || repo.LoreRepositoryID == nil || *repo.LoreRepositoryID != sub.NativeID {
		return false, nil
	}
	var active int64
	if err := orm.WithContext(ctx).Table("users").Where("id = ? AND suspended = FALSE", sub.ActorID).Count(&active).Error; err != nil || active != 1 {
		return false, err
	}
	return scoped.canAdmin(ctx, repo, sub.ActorID)
}

func (s *Server) setBranchHook(tx *gorm.DB, hook repositoryhook.Endpoint, repo *repository, actor string, events []string) error {
	native := ""
	if repo.LoreRepositoryID != nil {
		native = *repo.LoreRepositoryID
	}
	return s.hooks.SetBranchSubscription(tx, hook, actor, native, events)
}

func confirmedBranchTip(events []loreEvent, id string) (repositoryhook.Tip, error) {
	var row struct {
		ID           string
		LatestRemote string
		Archived     bool
	}
	seen, complete := false, false
	for _, e := range events {
		switch e.TagName {
		case "branchInfo":
			if complete || seen || json.Unmarshal(e.Data, &row) != nil || row.ID != id || len(row.LatestRemote) != 64 || !isRevisionHash(row.LatestRemote) {
				return repositoryhook.Tip{}, errNativeHeads
			}
			seen = true
		case "complete":
			var result struct{ Status *int }
			if complete || !seen || json.Unmarshal(e.Data, &result) != nil || result.Status == nil || *result.Status != 0 {
				return repositoryhook.Tip{}, errNativeHeads
			}
			complete = true
		}
	}
	if !complete {
		return repositoryhook.Tip{}, errNativeHeads
	}
	if row.Archived || strings.Trim(row.LatestRemote, "0") == "" {
		return repositoryhook.Tip{}, nil
	}
	return repositoryhook.Tip{ID: id, Revision: strings.ToLower(row.LatestRemote)}, nil
}
