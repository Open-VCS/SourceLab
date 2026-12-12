package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/mirrorbridge"
)

type fileLockPin struct {
	Branch   string `json:"branch"`
	Revision string `json:"revision"`
	Path     string `json:"path"`
}

type nativeFileLock struct {
	Branch, Path, Owner string
	LockedAt            int64
}

type fileLockView struct {
	Branch     string `json:"branch"`
	Revision   string `json:"revision"`
	Locked     bool   `json:"locked"`
	Owner      string `json:"owner,omitempty"`
	LockedAt   int64  `json:"locked_at,omitempty"`
	HeldByYou  bool   `json:"held_by_you"`
	CanAcquire bool   `json:"can_acquire"`
	CanRelease bool   `json:"can_release"`
}

var fileLockOperations = make(chan struct{}, 4)

func (s *Server) registerFileLocks(mux *http.ServeMux) {
	const route = "/api/v1/repos/{repo_id}/file-lock"
	mux.HandleFunc("GET "+route, s.fileLock)
	mux.HandleFunc("POST "+route, s.fileLock)
}

func (s *Server) fileLock(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, 404, "repository not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	repo, err := s.repositoryForView(ctx, repoID, user)
	if err != nil {
		f := normalizeError(err)
		fail(w, r, f.status, f.message)
		return
	}
	if s.lore == nil || s.remote == "" || repo.LoreRepositoryID == nil || !validLoreRemoteName(repo.LoreRemoteName) {
		fail(w, r, 409, "native file locks are unavailable for this repository")
		return
	}
	var input struct {
		fileLockPin
		Action string `json:"action"`
	}
	mutation := r.Method == http.MethodPost
	if mutation {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) ||
			(input.Action != "acquire" && input.Action != "release") || input.Branch == "" {
			fail(w, r, 422, "provide a file lock action and exact branch")
			return
		}
	} else {
		q := r.URL.Query()
		input.fileLockPin = fileLockPin{q.Get("branch"), q.Get("revision"), q.Get("path")}
	}
	pin := input.fileLockPin
	if !fullMergeHash(pin.Revision, 64) || pin.Branch != "" && !fullMergeHash(pin.Branch, 32) ||
		len(pin.Path) > 1024 || !validRepositoryPath(pin.Path) {
		fail(w, r, 422, "provide a valid path and exact Lore revision")
		return
	}
	write, err := s.hasRepositoryPermission(ctx, repo, user, permPushRepository)
	if err != nil {
		fail(w, r, 503, "could not verify repository permissions")
		return
	}
	write = write && !repo.Archived
	if mutation && !write {
		fail(w, r, 403, "repository write access is required to change file locks")
		return
	}

	select {
	case fileLockOperations <- struct{}{}:
		defer func() { <-fileLockOperations }()
	default:
		fail(w, r, 503, "file locks are busy; retry shortly")
		return
	}

	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(workspace, repo) {
		fail(w, r, 503, "unable to verify the native repository workspace")
		return
	}
	token, err := s.accessToken(ctx, user)
	if err != nil || token == "" {
		fail(w, r, 503, "native file locks require authenticated Lore access")
		return
	}
	if pin.Branch == "" {
		events, err := s.runMirrorLore(ctx, workspace, token, false, "--remote", "repository", "info")
		pin.Branch = readDefaultBranch(events)
		if err != nil || !fullMergeHash(pin.Branch, 32) {
			fail(w, r, 503, "could not verify the default Lore branch")
			return
		}
	}
	if !s.fileLockAtTip(ctx, workspace, token, pin) {
		fail(w, r, 409, "open the current branch tip to view or change its file lock")
		return
	}
	parent := s.mirrorWorkspace
	if parent == "" {
		parent = s.root
	}
	dir, err := os.MkdirTemp(parent, ".native-file-lock-")
	if err != nil {
		fail(w, r, 503, "unable to prepare native file lock")
		return
	}
	defer os.RemoveAll(dir)
	readCLI, ok := s.lore.(interface {
		BinaryPath() string
		MirrorReadEnvironment(string, string) []string
	})
	if !ok || mirrorbridge.VerifyLoreSuggestionFile(ctx, readCLI.BinaryPath(), workspace, pin.Revision, pin.Path,
		math.MaxInt64, readCLI.MirrorReadEnvironment(dir, token)) != nil {
		fail(w, r, 409, "file locks require a verified tracked file in an ordinary native Lore tree")
		return
	}
	current, err := s.queryFileLock(ctx, workspace, token, pin)
	if err != nil {
		fail(w, r, 503, "unable to read the native file lock")
		return
	}
	if mutation {
		if input.Action == "acquire" && current.Owner != "" && current.Owner != user ||
			input.Action == "release" && current.Owner != user {
			fail(w, r, 409, "you can only release your own lock or acquire an unlocked file")
			return
		}
		if input.Action == "release" || current.Owner == "" {
			clone := filepath.Join(dir, "checkout")
			if err := s.runMirrorTransfer(ctx, dir, token, "clone", "--bare", "--revision", pin.Branch+"@"+pin.Revision, s.remoteURL(repo), clone); err != nil || !mergeCloneMatches(clone, repo) {
				fail(w, r, 503, "could not prepare the exact native lock checkout")
				return
			}
			events, err := s.mergeLore(ctx, clone, "", true, "branch", "list")
			if err != nil || !hasMergeBranch(events, pin.Branch, pin.Revision) {
				fail(w, r, 409, "the isolated checkout did not match the selected branch and revision")
				return
			}
			fresh, err := s.repositoryForView(ctx, repo.ID, user)
			if err != nil || fresh.Archived || fresh.LoreRepositoryID == nil || *fresh.LoreRepositoryID != *repo.LoreRepositoryID {
				fail(w, r, 403, "repository permissions or native identity changed")
				return
			}
			if canWrite, err := s.hasRepositoryPermission(ctx, fresh, user, permPushRepository); err != nil || !canWrite {
				fail(w, r, 403, "repository write access is required to change file locks")
				return
			}
			if token, err = s.accessToken(ctx, user); err != nil || token == "" {
				fail(w, r, 503, "native Lore credential unavailable")
				return
			}
			if !s.fileLockAtTip(ctx, workspace, token, pin) {
				fail(w, r, 409, "the branch advanced before the file lock operation")
				return
			}
			// A path lock uses the verified current branch of the isolated
			// checkout. Do not pass --branch to acquire (it can lock more
			// than one path), and never specify --owner or --force.
			_, operationErr := s.runMirrorLore(ctx, clone, token, false, "--remote", "lock", input.Action, "--", pin.Path)
			current, err = s.queryFileLock(ctx, workspace, token, pin)
			if err != nil {
				fail(w, r, 503, "Lore did not confirm the file lock; refresh its status")
				return
			}
			if operationErr != nil || input.Action == "acquire" && current.Owner != user ||
				input.Action == "release" && current.Owner == user {
				fail(w, r, 409, "the native file lock changed or Lore rejected the operation; refresh its status")
				return
			}
		}
	}
	result := fileLockView{Branch: pin.Branch, Revision: pin.Revision, Locked: current.Owner != "",
		HeldByYou: current.Owner == user, LockedAt: current.LockedAt,
		CanAcquire: write && current.Owner == "", CanRelease: write && current.Owner == user}
	if current.Owner != "" {
		result.Owner = "Lore user"
		var username string
		if s.orm.WithContext(ctx).Raw("SELECT username FROM users WHERE id=?", current.Owner).Row().Scan(&username) == nil && username != "" {
			result.Owner = username
		}
	}
	writeJSON(w, 200, result)
}

func (s *Server) fileLockAtTip(ctx context.Context, dir, token string, pin fileLockPin) bool {
	events, err := s.runMirrorLore(ctx, dir, token, false, "--remote", "branch", "info", pin.Branch)
	if err != nil {
		return false
	}
	for _, event := range events {
		if event.TagName != "branchInfo" {
			continue
		}
		var branch struct {
			ID, LatestRemote string
			Archived         bool
		}
		return json.Unmarshal(event.Data, &branch) == nil && !branch.Archived &&
			strings.EqualFold(branch.ID, pin.Branch) && strings.EqualFold(branch.LatestRemote, pin.Revision)
	}
	return false
}

func (s *Server) queryFileLock(ctx context.Context, dir, token string, pin fileLockPin) (nativeFileLock, error) {
	events, err := s.runMirrorLore(ctx, dir, token, false, "--remote", "lock", "query", "--branch="+pin.Branch, "--path="+pin.Path)
	if err != nil {
		return nativeFileLock{}, err
	}
	return parseNativeFileLock(events, pin)
}

func parseNativeFileLock(events []loreEvent, pin fileLockPin) (nativeFileLock, error) {
	bad := errors.New("native Lore did not return one authoritative file lock state")
	var state nativeFileLock
	expected, count := -1, 0
	complete := false
	for _, event := range events {
		switch event.TagName {
		case "complete":
			var eventStatus struct{ Status *int }
			if json.Unmarshal(event.Data, &eventStatus) != nil || eventStatus.Status == nil || *eventStatus.Status != 0 {
				return nativeFileLock{}, bad
			}
			complete = true
		case "lockFileQueryBegin":
			var row struct{ Count *int }
			if complete || expected != -1 || json.Unmarshal(event.Data, &row) != nil || row.Count == nil || *row.Count < 0 || *row.Count > 1 {
				return nativeFileLock{}, bad
			}
			expected = *row.Count
		case "lockFileQuery":
			if complete || expected != 1 || count != 0 || json.Unmarshal(event.Data, &state) != nil || !strings.EqualFold(state.Branch, pin.Branch) ||
				state.Path != pin.Path || state.Owner == "" || len(state.Owner) > 128 || state.LockedAt <= 0 {
				return nativeFileLock{}, bad
			}
			count++
		}
	}
	if !complete || expected != count {
		return nativeFileLock{}, bad
	}
	return state, nil
}
