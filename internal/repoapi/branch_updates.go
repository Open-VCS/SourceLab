package repoapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	branchUpdateWait       = 10 * time.Second
	branchUpdateReadLimit  = 5 * time.Second
	branchUpdateLifetime   = 30 * time.Second
	maxBranchUpdates       = 1024
	maxBranchUpdateWaiters = 128
	maxBranchUpdatePerUser = 4
)

type branchUpdateKey struct{ native, branch string }

type branchUpdate struct {
	cursor  string
	at      time.Time
	changed chan struct{}
	waiters int
}

// This is a process-local wake hint, never an authority on a branch tip. It
// retains no repository content, native credentials, or untrusted revision.
type branchUpdates struct {
	mu       sync.Mutex
	branches map[branchUpdateKey]*branchUpdate
	actors   map[string]int
	total    int
	reads    chan struct{}
}

func newBranchUpdates() *branchUpdates {
	return &branchUpdates{branches: make(map[branchUpdateKey]*branchUpdate),
		actors: make(map[string]int), reads: make(chan struct{}, 8)}
}

func (b *branchUpdates) entry(key branchUpdateKey, now time.Time) *branchUpdate {
	if e := b.branches[key]; e != nil {
		return e
	}
	if len(b.branches) >= maxBranchUpdates {
		for k, e := range b.branches {
			if e.waiters == 0 && now.Sub(e.at) >= branchUpdateLifetime {
				delete(b.branches, k)
			}
		}
	}
	if len(b.branches) >= maxBranchUpdates {
		return nil // The regular catalog poll still catches the change.
	}
	e := &branchUpdate{changed: make(chan struct{})}
	b.branches[key] = e
	return e
}

func (b *branchUpdates) note(key branchUpdateKey, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e := b.entry(key, now); e != nil {
		e.cursor, e.at = uuid.NewString(), now
		close(e.changed)
		e.changed = make(chan struct{})
	}
}

// subscribe atomically samples the latest hint and installs a waiter. A push
// racing an initial page snapshot therefore does not require another event.
func (b *branchUpdates) subscribe(key branchUpdateKey, actor string, now time.Time) (func(string) (string, <-chan struct{}), func(), bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.total >= maxBranchUpdateWaiters || b.actors[actor] >= maxBranchUpdatePerUser {
		return nil, nil, false
	}
	e := b.entry(key, now)
	if e == nil {
		return nil, nil, false
	}
	e.waiters++
	b.total++
	b.actors[actor]++
	sample := func(seen string) (string, <-chan struct{}) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if e.cursor != seen && time.Since(e.at) < branchUpdateLifetime {
			return e.cursor, e.changed
		}
		return "", e.changed
	}
	release := func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		e.waiters--
		b.total--
		b.actors[actor]--
		if b.actors[actor] == 0 {
			delete(b.actors, actor)
		}
		if e.waiters == 0 && time.Since(e.at) >= branchUpdateLifetime {
			delete(b.branches, key)
		}
	}
	return sample, release, true
}

func (s *Server) nativeBranchUpdatesAvailable() bool {
	return s.branchUpdates != nil && (s.nativePushAvailable == nil || s.nativePushAvailable())
}

// NoteNativeBranchPush is wired only to the local official-server bridge. The
// supplied IDs name the resource; even a wake from that bridge is not proof of
// the current revision or a web user's access.
func (s *Server) NoteNativeBranchPush(ctx context.Context, nativeID, branchID string) {
	if ctx.Err() != nil || !fullMergeHash(nativeID, 32) || !fullMergeHash(branchID, 32) {
		return
	}
	key := branchUpdateKey{strings.ToLower(nativeID), strings.ToLower(branchID)}
	if s.publicCode != nil {
		s.publicCode.warm(key, func(ctx context.Context) { s.warmPublicCodeBranch(ctx, key) })
	}
	if s.nativeBranchUpdatesAvailable() {
		s.branchUpdates.note(key, time.Now())
	}
}

func (s *Server) waitBranchUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	_, repo, ok := s.workbenchRepoAs(w, r, user)
	if !ok {
		return
	}
	key := branchUpdateKey{branch: strings.ToLower(r.PathValue("branch_id"))}
	seen := r.URL.Query().Get("cursor")
	if !fullMergeHash(key.branch, 32) || (seen != "" && !isUUID(seen)) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid branch or update cursor")
		return
	}
	updates := s.branchUpdates
	if !s.nativeBranchUpdatesAvailable() || repo.Archived || repo.LoreRepositoryID == nil ||
		!fullMergeHash(*repo.LoreRepositoryID, 32) || repo.ProvisioningState != "active" {
		w.WriteHeader(http.StatusGone)
		return
	}
	key.native = strings.ToLower(*repo.LoreRepositoryID)
	ctx, cancel := context.WithTimeout(r.Context(), branchUpdateWait)
	defer cancel()
	sample, release, admitted := updates.subscribe(key, user, time.Now())
	if !admitted {
		w.Header().Set("Retry-After", "15")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	defer release()
	cursor, changed := sample(seen)
	if cursor == "" {
		select {
		case <-changed:
			cursor, _ = sample(seen)
		case <-ctx.Done():
		}
	}
	if cursor != "" && ctx.Err() == nil {
		branch, verified := s.verifyNativeBranchUpdate(ctx, r, user, key)
		if verified && ctx.Err() == nil && s.nativeBranchUpdatesAvailable() && s.currentNativeBranchUpdateRepo(ctx, r, user, key) != nil {
			writeJSON(w, http.StatusOK, map[string]any{"cursor": cursor, "branch": branch})
			return
		}
	}
	// A caller who cannot read the native branch must observe the same result
	// as an idle poll, not an early wake disclosing activity by timing.
	<-ctx.Done()
	if r.Context().Err() == nil {
		if !s.nativeBranchUpdatesAvailable() {
			w.WriteHeader(http.StatusGone)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// Recheck the browser session, ACL and native binding before and after the
// native reads. A stale subscription cannot follow an archive/remap/session.
func (s *Server) currentNativeBranchUpdateRepo(ctx context.Context, r *http.Request, user string, key branchUpdateKey) *repository {
	actor, err := s.userID(r.WithContext(ctx))
	if err != nil || actor != user {
		return nil
	}
	repo, err := s.repositoryForView(ctx, r.PathValue("repo_id"), user)
	if err != nil || repo.LoreRepositoryID == nil || !strings.EqualFold(*repo.LoreRepositoryID, key.native) ||
		repo.Archived || repo.ProvisioningState != "active" {
		return nil
	}
	return repo
}

func (s *Server) verifyNativeBranchUpdate(ctx context.Context, r *http.Request, user string, key branchUpdateKey) (workbenchBranch, bool) {
	var empty workbenchBranch
	repo := s.currentNativeBranchUpdateRepo(ctx, r, user, key)
	if repo == nil {
		return empty, false
	}
	ctx, cancel := context.WithTimeout(ctx, branchUpdateReadLimit)
	defer cancel()
	// The browser session and watcher remain private. Its public Code result
	// comes from the same shared pointer as ordinary Code requests; one push
	// must not launch a native branch listing and lookup per signed-in tab.
	if s.publicCode != nil && repo.isPublic() {
		scope, eligible, err := s.publicCodeScope(ctx, repo.ID, user)
		if err != nil || !eligible || scope.Native != key.native {
			return empty, false
		}
		branch, err := s.publicCodeBranch(ctx, scope, key.branch)
		return branch, err == nil && branch.Revision != ""
	}
	// Only an actor-specific native read consumes a per-watcher native slot.
	// A shared public pin is already coalesced, under separate process limits.
	if s.branchUpdates == nil {
		return empty, false
	}
	select {
	case s.branchUpdates.reads <- struct{}{}:
		defer func() { <-s.branchUpdates.reads }()
	default:
		return empty, false
	}
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		return empty, false
	}
	token, err := s.accessToken(ctx, user)
	if err != nil || token == "" {
		return empty, false
	}
	// A targeted lookup is required for freshness, but is not a substitute for
	// the caller's current native branch listing / visibility filter.
	visible, err := s.runLore(ctx, dir, false, "--access-token", token, "--remote", "branch", "list")
	if err != nil {
		return empty, false
	}
	for _, row := range parseWorkbenchBranches(visible) {
		if strings.EqualFold(row.ID, key.branch) {
			head, err := s.runLore(ctx, dir, false, "--access-token", token, "--remote", "branch", "info", key.branch)
			if err != nil {
				return empty, false
			}
			return branchFromInfo(head, key.branch)
		}
	}
	return empty, false
}
