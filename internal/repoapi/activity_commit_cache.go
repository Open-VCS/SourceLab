package repoapi

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Open-VCS/SourceLab/internal/lore"
)

const (
	activityEntryCap     = 8
	activityResultTTL    = 12 * time.Second
	activityEntryIdle    = 15 * time.Minute
	activityRepoGap      = 2 * time.Second
	activityBatchTimeout = 16 * time.Second // Existing scoped Lore read token expires after 20.
	activityScanTimeout  = 55 * time.Second
	activityMaxBatches   = 24 // Includes both exact inventories and graph traversal.
)

var activityScanSlots = make(chan struct{}, 2)

type commitActivityKey struct{ repository, native, actor string }

type activityContributor struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Count int64  `json:"count"`
}

type commitActivityView struct {
	State        string                `json:"state"`
	CheckedAt    *string               `json:"checked_at"`
	BranchCount  *int                  `json:"branch_count"`
	Contributors []activityContributor `json:"contributors"`
}

type commitActivityResult struct {
	view  commitActivityView
	daily map[string]int64
}

func activityResult(state string) commitActivityResult {
	return commitActivityResult{view: commitActivityView{State: state, Contributors: []activityContributor{}}}
}

type commitActivityEntry struct {
	lastUsed, lastFinished, expires time.Time
	calendar                        string
	running                         bool
	memo                            map[string]activityRevision // last fully observed immutable graph
	result                          commitActivityResult        // published once with immutable contents
}

type commitActivityCache struct {
	mu        sync.Mutex
	entries   map[commitActivityKey]*commitActivityEntry
	now       func() time.Time
	lifecycle context.Context
	cancel    context.CancelFunc
	active    int
	drained   chan struct{}
}

func newCommitActivityCache(lifecycle context.Context) *commitActivityCache {
	if lifecycle == nil {
		lifecycle = context.Background()
	}
	lifecycle, cancel := context.WithCancel(lifecycle)
	return &commitActivityCache{entries: make(map[commitActivityKey]*commitActivityEntry), now: time.Now, lifecycle: lifecycle, cancel: cancel}
}

// Seal admission and cancel active batches before the caller tears down Lore
// or SQL. The caller passes the remaining shutdown budget for draining.
func (cache *commitActivityCache) shutdown(ctx context.Context) error {
	cache.mu.Lock()
	cache.cancel()
	if cache.active == 0 {
		cache.mu.Unlock()
		return nil
	}
	if cache.drained == nil {
		cache.drained = make(chan struct{})
	}
	drained := cache.drained
	cache.mu.Unlock()
	select {
	case <-drained:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type commitActivityProgress struct {
	initial, final        activityInventory
	memo, seed, revisions map[string]activityRevision
}

func (progress *commitActivityProgress) measures() [5]int {
	return [5]int{
		len(progress.initial.ids), progress.initial.next, len(progress.memo),
		len(progress.final.ids), progress.final.next,
	}
}

// One admitted scan keeps ownership across scoped tokens. Polling the HTTP
// endpoint observes its state; polling never drives or extends the scan.
func runCommitActivityBatches(ctx context.Context, progress *commitActivityProgress,
	build func(context.Context, *commitActivityProgress) commitActivityResult) commitActivityResult {
	for range activityMaxBatches {
		if ctx.Err() != nil {
			return failedCommitActivity(ctx.Err())
		}
		batch, cancel := context.WithTimeout(ctx, activityBatchTimeout)
		before := progress.measures()
		result := build(batch, progress)
		cancel()
		if ctx.Err() != nil {
			return failedCommitActivity(ctx.Err())
		}
		if result.view.State != "collecting" {
			return result
		}
		if progress.measures() == before {
			return activityResult("incomplete")
		}
	}
	return activityResult("incomplete")
}

func (cache *commitActivityCache) observe(key commitActivityKey, window time.Time,
	build func(context.Context, *commitActivityProgress, time.Time) commitActivityResult) commitActivityResult {
	if cache == nil || cache.lifecycle.Err() != nil {
		return activityResult("unavailable")
	}
	now := cache.now().UTC()
	calendar := window.UTC().Format(time.DateOnly)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.lifecycle.Err() != nil {
		return activityResult("unavailable")
	}
	entry := cache.entries[key]
	if entry != nil {
		entry.lastUsed = now
		if entry.running {
			return activityResult("collecting")
		}
		if now.Before(entry.expires) && entry.calendar == calendar {
			return entry.result
		}
	}
	for peer, prior := range cache.entries {
		if peer.repository == key.repository && (prior.running || now.Before(prior.lastFinished.Add(activityRepoGap))) {
			return activityResult("collecting")
		}
	}
	select {
	case activityScanSlots <- struct{}{}:
	default:
		return activityResult("collecting")
	}
	if entry == nil {
		var oldestKey commitActivityKey
		var oldest *commitActivityEntry
		for peer, prior := range cache.entries {
			if prior.running {
				continue
			}
			if now.Sub(prior.lastUsed) > activityEntryIdle {
				delete(cache.entries, peer)
				continue
			}
			if oldest == nil || prior.lastUsed.Before(oldest.lastUsed) {
				oldestKey, oldest = peer, prior
			}
		}
		if len(cache.entries) >= activityEntryCap {
			if oldest == nil {
				<-activityScanSlots
				return activityResult("collecting")
			}
			delete(cache.entries, oldestKey)
		}
		entry = &commitActivityEntry{memo: make(map[string]activityRevision), lastUsed: now}
		cache.entries[key] = entry
	}
	entry.running = true
	cache.active++
	go func() {
		scan, cancel := context.WithTimeout(cache.lifecycle, activityScanTimeout)
		progress := commitActivityProgress{memo: make(map[string]activityRevision), seed: entry.memo}
		result := runCommitActivityBatches(scan, &progress, func(ctx context.Context, progress *commitActivityProgress) commitActivityResult {
			return build(ctx, progress, window)
		})
		cancel()
		<-activityScanSlots
		if result.view.CheckedAt == nil {
			checked := cache.now().UTC().Format(time.RFC3339Nano)
			result.view.CheckedAt = &checked
		}
		cache.mu.Lock()
		defer cache.mu.Unlock()
		entry.result = result
		entry.calendar = calendar
		entry.lastFinished = cache.now()
		entry.expires = entry.lastFinished.Add(activityResultTTL)
		if result.view.State == "observed" && progress.revisions != nil {
			entry.memo = progress.revisions
		}
		entry.running = false
		cache.active--
		if cache.active == 0 && cache.drained != nil {
			close(cache.drained)
		}
	}()
	return activityResult("collecting")
}

func (s *Server) currentActivityRepository(ctx context.Context, key commitActivityKey) (*repository, error) {
	var active bool
	if err := s.orm.WithContext(ctx).Raw("SELECT EXISTS(SELECT 1 FROM users WHERE id=? AND suspended=FALSE)", key.actor).Row().Scan(&active); err != nil || !active {
		return nil, errLoreUnavailable
	}
	repo, err := s.repositoryForView(ctx, key.repository, key.actor)
	if err != nil || repo.ProvisioningState != "active" || repo.LoreRepositoryID == nil || !strings.EqualFold(*repo.LoreRepositoryID, key.native) {
		return nil, errLoreUnavailable
	}
	allowed, err := s.canAdmin(ctx, repo, key.actor)
	if err != nil || !allowed {
		return nil, errLoreUnavailable
	}
	return repo, nil
}

func (s *Server) calculateCommitActivity(ctx context.Context, key commitActivityKey,
	progress *commitActivityProgress, now time.Time) commitActivityResult {
	read, release, err := s.activityNativeReader(ctx, key)
	if err != nil {
		return activityResult("unavailable")
	}
	defer release()
	if err := progress.advanceGraph(ctx, read, key.native); err != nil {
		return failedCommitActivity(err)
	}
	if _, err := s.currentActivityRepository(ctx, key); err != nil {
		return activityResult("unavailable")
	}
	inWindow := activityWindow(now, progress.revisions)
	verified, err := s.verifiedActivityActors(ctx, key.repository, slices.Sorted(maps.Keys(inWindow)))
	if err != nil {
		return activityResult("unavailable")
	}
	result := activityResult("observed")
	result.daily = make(map[string]int64, repositoryActivityDays)
	byContributor := make(map[[2]string]int64)
	for id, revision := range inWindow {
		result.daily[time.UnixMilli(revision.millis).UTC().Format(time.DateOnly)]++
		bucket := [2]string{"unknown", "Unknown author"}
		if label := verified[id]; label != "" {
			bucket = [2]string{"verified", label}
		} else if revision.recordedAuthor != "" {
			bucket = [2]string{"recorded", revision.recordedAuthor}
		}
		byContributor[bucket]++
	}
	for group, count := range byContributor {
		result.view.Contributors = append(result.view.Contributors, activityContributor{Kind: group[0], Label: group[1], Count: count})
	}
	slices.SortFunc(result.view.Contributors, func(a, b activityContributor) int {
		switch {
		case a.Count > b.Count:
			return -1
		case a.Count < b.Count:
			return 1
		}
		if n := strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)); n != 0 {
			return n
		}
		if n := strings.Compare(a.Label, b.Label); n != 0 {
			return n
		}
		return strings.Compare(a.Kind, b.Kind)
	})
	if _, err := s.currentActivityRepository(ctx, key); err != nil {
		return activityResult("unavailable")
	}
	checked := time.Now().UTC().Format(time.RFC3339Nano)
	count := len(progress.initial.tips)
	result.view.CheckedAt = &checked
	result.view.BranchCount = &count
	return result
}

func (progress *commitActivityProgress) advanceGraph(ctx context.Context, read activityHistoryRead, native string) error {
	if err := progress.initial.readBatch(ctx, read); err != nil {
		return err
	}
	tips := progress.initial.tips
	if progress.revisions == nil {
		revisions, err := walkReportedActivity(ctx, read, native, tips, progress.memo, progress.seed, activityHistoryCalls)
		if err != nil {
			return err
		}
		progress.revisions = revisions
	}

	// Re-observe the exact known heads before publishing. The upstream
	// branch catalogue is eventually consistent, so even a stable sample
	// covers its reported live branches, not every branch unknowable to it.
	if err := progress.final.readBatch(ctx, read); err != nil {
		return err
	}
	if !maps.Equal(tips, progress.final.tips) {
		return errActivityIncomplete
	}
	return nil
}

func activityWindow(now time.Time, revisions map[string]activityRevision) map[string]activityRevision {
	from := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-repositoryActivityDays)
	to := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1)
	inWindow := make(map[string]activityRevision)
	for id, revision := range revisions {
		stamp := time.UnixMilli(revision.millis)
		if !stamp.Before(from) && stamp.Before(to) {
			inWindow[id] = revision
		}
	}
	return inWindow
}

func failedCommitActivity(err error) commitActivityResult {
	if errors.Is(err, errActivityMoreWork) {
		return activityResult("collecting")
	}
	if errors.Is(err, errActivityIncomplete) || errors.Is(err, errNativeHeads) || errors.Is(err, lore.ErrOutputLimit) || errors.Is(err, context.DeadlineExceeded) {
		return activityResult("incomplete")
	}
	return activityResult("unavailable")
}

func (s *Server) verifiedActivityActors(ctx context.Context, repository string, ids []string) (map[string]string, error) {
	res := make(map[string]string)
	for subset := range slices.Chunk(ids, 128) {
		var rows []struct{ Revision, Username string }
		if err := s.orm.WithContext(ctx).Table("work_lore_revisions rev").
			Select("rev.revision, actor.username").Joins("JOIN users actor ON actor.id=rev.actor_id AND actor.suspended=FALSE").
			Where("rev.repository_id=? AND rev.origin='web' AND rev.revision IN ?", repository, subset).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			res[row.Revision] = row.Username
		}
	}
	return res, nil
}
