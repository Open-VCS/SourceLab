package repoapi

import (
	"context"
	"errors"
	"slices"
	"time"
)

const (
	repositoryUsageInterval = 30 * time.Second
	repositoryUsageRefresh  = 12 * time.Hour
	repositoryUsageRetry    = 10 * time.Minute
)

type usageScopedCLI interface {
	RunLimitedWithAccessToken(context.Context, string, string, int, ...string) (string, error)
}

func (s *Server) canRunRepositoryUsageWorker() bool {
	_, hasCLI := s.lore.(usageScopedCLI)
	_, hasTokens := s.tokens.(branchReadTokens)
	return s.orm != nil && s.remote != "" && hasCLI && hasTokens
}

func (s *Server) recordRepositoryUsage(ctx context.Context, repo *repository, report repositoryUsageResponse, branch string, observed time.Time) error {
	// The scan's start time, not when the dump finished, orders concurrent
	// scans. A slow old observation cannot overwrite a more recent one.
	query := s.orm.WithContext(ctx).Table("repositories").
		Where("id = ? AND storage_id = ? AND provisioning_state = 'active' AND usage_observed_at < ?",
			repo.ID, repo.StorageID, observed.UnixMilli())
	if repo.LoreRepositoryID == nil {
		query = query.Where("lore_repository_id IS NULL")
	} else {
		query = query.Where("lore_repository_id = ?", *repo.LoreRepositoryID)
	}
	return query.Updates(map[string]any{
		"usage_logical_bytes": report.Bytes, "usage_observed_at": observed.UnixMilli(),
		"usage_branch_id": branch, "usage_revision": report.Revision,
	}).Error
}

// Wait for a tick before the first scan, then select only one due repository
// per tick. The data path is read-only, doesn't clone/materialize workspaces,
// and shares the existing in-flight cap with interactive repository Usage.
func (s *Server) runRepositoryUsageWorker(ctx context.Context) {
	ticker := time.NewTicker(repositoryUsageInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if ctx.Err() != nil {
				return
			}
			s.observeOneRepositoryUsage(ctx, now)
		}
	}
}

func (s *Server) observeOneRepositoryUsage(ctx context.Context, observed time.Time) {
	select {
	case repositoryUsageSlots <- struct{}{}:
		defer func() { <-repositoryUsageSlots }()
	default:
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var candidate struct {
		ID               string
		OwnerID          string
		UsageAttemptedAt int64
	}
	read := s.orm.WithContext(ctx).Table("repositories").
		Select("id, owner_id, usage_attempted_at").
		Where("provisioning_state = 'active' AND lore_repository_id IS NOT NULL").
		Where("usage_attempted_at < ? AND usage_observed_at < ?",
			observed.Add(-repositoryUsageRetry).UnixMilli(), observed.Add(-repositoryUsageRefresh).UnixMilli()).
		Order("usage_attempted_at ASC, id ASC").Limit(1).Find(&candidate)
	if read.Error != nil || read.RowsAffected == 0 {
		return
	}
	// Compare-and-swap before issuing any native calls, including on multi-
	// process instances. Failed attempts are delayed, not counted as 0 bytes.
	claimed := s.orm.WithContext(ctx).Table("repositories").
		Where("id = ? AND owner_id = ? AND provisioning_state = 'active' AND usage_attempted_at = ?",
			candidate.ID, candidate.OwnerID, candidate.UsageAttemptedAt).
		Where("usage_observed_at < ?", observed.Add(-repositoryUsageRefresh).UnixMilli()).
		Update("usage_attempted_at", observed.UnixMilli())
	if claimed.Error != nil || claimed.RowsAffected != 1 {
		return
	}
	repo, err := s.findRepository(ctx, candidate.ID)
	if err != nil || repo == nil || repo.OwnerID != candidate.OwnerID || repo.ProvisioningState != "active" || repo.LoreRepositoryID == nil {
		return
	}
	var active int64
	if err := s.orm.WithContext(ctx).Table("users").Where("id = ? AND suspended = FALSE", candidate.OwnerID).Count(&active).Error; err != nil || active != 1 {
		return
	}
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return
	}
	scoped := s.tokens.(branchReadTokens)
	token, release, err := scoped.LoreBranchReadToken(ctx, candidate.OwnerID, repo.ID, *repo.LoreRepositoryID)
	if err != nil || token == "" || release == nil {
		return
	}
	defer release()
	cli := s.lore.(usageScopedCLI)
	run := func(ctx context.Context, workspace, _ string, offline bool, args ...string) ([]loreEvent, error) {
		if workspace != dir || offline {
			return nil, errors.New("repository usage requires the checked native workspace")
		}
		raw, err := cli.RunLimitedWithAccessToken(ctx, workspace, token, maxCompareOutputBytes,
			append([]string{"--json", "--no-block", "--no-gc"}, args...)...)
		if err != nil {
			return nil, err
		}
		events := parseLoreEvents(raw)
		if slices.Equal(args, []string{"--remote", "repository", "info"}) &&
			verifiedArchiveDefault(events, *repo.LoreRepositoryID) == "" {
			return nil, errors.New("could not verify native repository identity")
		}
		return events, nil
	}
	report, branch, err := s.measureRepositoryUsage(ctx, repo, candidate.OwnerID, run)
	if err == nil {
		_ = s.recordRepositoryUsage(ctx, repo, report, branch, observed)
	}
}
