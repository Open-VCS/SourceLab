package repoapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	branchHistoryLimit = 1024
	branchHistoryBatch = 128
	branchHistoryCalls = 16
)

var branchAnalysisSlots = make(chan struct{}, 4)
var errBranchHistory = errors.New("unable to verify bounded Lore branch history")

type branchCounts struct {
	Behind int `json:"behind"`
	Ahead  int `json:"ahead"`
}

type branchActionDetails struct {
	Protected *bool         `json:"protected"`
	Counts    *branchCounts `json:"counts"`
}

type branchParents [2]string

type branchHistoryReader func(pin string, limit int) ([]loreEvent, error)

// Branch history follows a single line, but every entry identifies both
// parents. Chase missing edges too; comparing revision numbers or just the
// first-parent walks miscounts revisions on branches which contain merges.
func countBranchDivergence(base, head string, read branchHistoryReader) (branchCounts, error) {
	base, head = strings.ToLower(base), strings.ToLower(head)
	if base == head {
		return branchCounts{}, nil
	}
	graph := make(map[string]branchParents)
	mask := make(map[string]uint8)
	calls := 0
	for side, tip := range []string{base, head} {
		bit := uint8(1 << side)
		pending := []string{tip}
		for len(pending) > 0 {
			pin := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			if strings.Trim(pin, "0") == "" || mask[pin]&bit != 0 {
				continue
			}
			if _, seen := graph[pin]; !seen {
				limit := min(branchHistoryBatch, branchHistoryLimit-len(graph))
				if limit == 0 || calls >= branchHistoryCalls {
					return branchCounts{}, errBranchHistory
				}
				calls++
				events, err := read(pin, limit)
				if err != nil || !addBranchHistory(graph, pin, events, limit) {
					return branchCounts{}, errBranchHistory
				}
			}
			parents := graph[pin]
			mask[pin] |= bit
			pending = append(pending, parents[0], parents[1])
		}
	}
	var out branchCounts
	for _, flags := range mask {
		switch flags {
		case 1:
			out.Behind++
		case 2:
			out.Ahead++
		}
	}
	return out, nil
}

func addBranchHistory(graph map[string]branchParents, tip string, events []loreEvent, limit int) bool {
	rows := 0
	expected := tip
	for _, event := range events {
		if event.TagName != "revisionHistoryEntry" {
			continue
		}
		var row struct {
			Revision string        `json:"revision"`
			Parent   branchParents `json:"parent"`
		}
		if json.Unmarshal(event.Data, &row) != nil || rows >= limit ||
			!fullMergeHash(row.Revision, 64) || !strings.EqualFold(row.Revision, expected) {
			return false
		}
		for i := range row.Parent {
			if len(row.Parent[i]) != 64 || !isRevisionHash(row.Parent[i]) {
				return false
			}
			row.Parent[i] = strings.ToLower(row.Parent[i])
		}
		if prior, ok := graph[expected]; ok && prior != row.Parent {
			return false
		}
		graph[expected] = row.Parent
		expected = row.Parent[0]
		rows++
	}
	return rows > 0
}

func (s *Server) branchActionInfo(w http.ResponseWriter, r *http.Request) {
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	id, rev := r.PathValue("branch_id"), r.URL.Query().Get("revision")
	baseID, base := r.URL.Query().Get("base_branch"), r.URL.Query().Get("base")
	if !fullMergeHash(id, 32) || !fullMergeHash(rev, 64) ||
		((base != "" || baseID != "") && !(fullMergeHash(baseID, 32) && fullMergeHash(base, 64))) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid Lore branch or comparison pin")
		return
	}
	dir, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "repository storage is unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	out := branchActionDetails{}
	if s.remote != "" {
		out.Protected = s.branchProtection(ctx, dir, user, id)
	}
	if base != "" {
		select {
		case branchAnalysisSlots <- struct{}{}:
			defer func() { <-branchAnalysisSlots }()
			fetch := func(pin string, limit int) ([]loreEvent, error) {
				switch {
				case strings.EqualFold(base, pin):
					pin = baseID + "@" + pin
				case strings.EqualFold(rev, pin):
					pin = id + "@" + pin
				}
				args := []string{"history", "--oneline", "--revision", pin, strconv.Itoa(limit)}
				if s.remote != "" {
					args = append([]string{"--remote"}, args...)
				}
				return s.runLoreLimited(ctx, dir, user, s.remote == "", args...)
			}
			if counts, err := countBranchDivergence(base, rev, fetch); err == nil {
				out.Counts = &counts
			}
		default: // Leave unavailable rather than queueing unbounded native work.
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) branchProtection(ctx context.Context, dir, user, id string) *bool {
	events, err := s.runLoreLimited(ctx, dir, user, false, "--remote", "branch", "metadata", "get", "--branch", id)
	if err != nil {
		return nil
	}
	return verifiedBranchProtection(events, id)
}

func verifiedBranchProtection(events []loreEvent, id string) *bool {
	var seenID, seenProtection bool
	var protected *bool
	for _, event := range events {
		var row loreMetadata
		if event.TagName != "metadata" || json.Unmarshal(event.Data, &row) != nil {
			continue
		}
		switch row.Key {
		case "id":
			var raw []byte
			if seenID || row.Value.TagName != "binary" || json.Unmarshal(row.Value.Data, &raw) != nil || !strings.EqualFold(hex.EncodeToString(raw), id) {
				return nil
			}
			seenID = true
		case "protect":
			if seenProtection || row.Value.TagName != "boolean" || json.Unmarshal(row.Value.Data, &protected) != nil || protected == nil {
				return nil
			}
			seenProtection = true
		}
	}
	if !seenID || !seenProtection {
		return nil
	}
	return protected
}

func readDefaultBranch(events []loreEvent) string {
	for _, event := range events {
		if event.TagName != "repositoryData" {
			continue
		}
		var info struct {
			Default string `json:"defaultBranch"`
		}
		if json.Unmarshal(event.Data, &info) == nil && fullMergeHash(info.Default, 32) {
			return info.Default
		}
	}
	return ""
}

// A destructive branch operation must not trust a repositoryInfo payload for
// a different Lore repository, or choose between ambiguous default records.
func verifiedArchiveDefault(events []loreEvent, repositoryID string) string {
	defaultID := ""
	for _, event := range events {
		if event.TagName != "repositoryData" {
			continue
		}
		var record struct {
			ID            string `json:"id"`
			DefaultBranch string `json:"defaultBranch"`
		}
		if defaultID != "" || json.Unmarshal(event.Data, &record) != nil ||
			!strings.EqualFold(record.ID, repositoryID) || !fullMergeHash(record.DefaultBranch, 32) {
			return ""
		}
		defaultID = record.DefaultBranch
	}
	return defaultID
}

func (s *Server) canArchiveBranch(ctx context.Context, user string, repo *repository) (bool, error) {
	allowed, err := s.hasRepositoryPermission(ctx, repo, user, permAdministerRepository)
	if err != nil || !allowed {
		return false, err
	}
	return s.remote != "" && !repo.Archived && repo.ProvisioningState == "active" &&
		repo.LoreRepositoryID != nil && validLoreRemoteName(repo.LoreRemoteName), nil
}

func archivedBranchInfo(events []loreEvent, id, revision, name string) bool {
	for _, event := range events {
		if event.TagName != "branchInfo" {
			continue
		}
		var row struct {
			ID, Name, LatestRemote string
			Archived               bool
		}
		if json.Unmarshal(event.Data, &row) == nil && strings.EqualFold(row.ID, id) &&
			row.Name != "" && (name == "" || row.Name == name) && row.Archived && strings.EqualFold(row.LatestRemote, revision) {
			return true
		}
	}
	return false
}

func (s *Server) verifyArchivePolicy(ctx context.Context, dir, user, nativeID, id string) (string, *apiError) {
	events, err := s.runLoreLimited(ctx, dir, user, false, "--remote", "repository", "info")
	defaultID := verifiedArchiveDefault(events, nativeID)
	if err != nil || defaultID == "" {
		return "", &apiError{status: http.StatusServiceUnavailable, message: "unable to verify the default branch"}
	}
	if strings.EqualFold(id, defaultID) {
		return "", &apiError{status: http.StatusConflict, message: "the default branch cannot be archived"}
	}
	protected := s.branchProtection(ctx, dir, user, id)
	if protected == nil {
		return "", &apiError{status: http.StatusServiceUnavailable, message: "unable to verify branch protection"}
	}
	if *protected {
		return "", &apiError{status: http.StatusConflict, message: "protected branches cannot be archived"}
	}
	return defaultID, nil
}

// archiveNativeBranch archives one active native branch at its confirmed
// revision. Callers must already have verified branch administration access.
// An already archived branch at the same pin is the desired end state.
func (s *Server) archiveNativeBranch(ctx context.Context, user string, repo *repository, id, revision string, beforeArchive func(context.Context) *apiError) *apiError {
	// Serialize this with web protection changes as well as other web archives
	// of the same immutable branch. Stock Lore independently enforces default
	// and protected branch guards for native clients outside this process.
	key := repo.ID + ":" + id
	if _, busy := branchProtectionWrites.LoadOrStore(key, true); busy {
		return &apiError{status: http.StatusConflict, message: "another change is in progress for this branch; refresh before retrying"}
	}
	defer branchProtectionWrites.Delete(key)
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return &apiError{status: http.StatusConflict, message: "the managed Lore workspace could not be verified"}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	token, err := s.accessToken(ctx, user)
	if err != nil {
		return &apiError{status: http.StatusServiceUnavailable, message: "native Lore credential unavailable"}
	}
	events, err := s.mergeLore(ctx, dir, token, false, "--remote", "branch", "info", id)
	branch, active := branchFromInfo(events, id)
	if err == nil && !active && archivedBranchInfo(events, id, revision, "") {
		return nil
	}
	if err != nil || !active {
		return &apiError{status: http.StatusConflict, message: "the branch tip changed or is unavailable; refresh and try again"}
	}
	defaultID, failure := s.verifyArchivePolicy(ctx, dir, user, *repo.LoreRepositoryID, id)
	if failure != nil {
		return failure
	}
	if !strings.EqualFold(branch.Revision, revision) {
		return &apiError{status: http.StatusConflict, message: "the branch tip changed or is unavailable; refresh and try again"}
	}
	// Lore refuses to archive the current branch even with --remote. The
	// shared browse checkout may be on that branch; never switch it or
	// touch its files. Anchor a private bare checkout on the verified default.
	staging, err := os.MkdirTemp(s.root, ".sourcelab-archive-")
	if err != nil {
		return &apiError{status: http.StatusServiceUnavailable, message: "unable to prepare private branch archive storage"}
	}
	defer os.RemoveAll(staging)
	defaultTip, err := s.mirrorBranchTip(ctx, dir, token, defaultID)
	if err != nil {
		return &apiError{status: http.StatusServiceUnavailable, message: "unable to verify the default branch revision"}
	}
	dir, ok := s.verifiedBareCheckout(ctx, staging, token, repo, defaultID, defaultTip)
	if !ok {
		return &apiError{status: http.StatusServiceUnavailable, message: "unable to verify the private branch archive checkout"}
	}
	// Permissions, the repository binding or the source can change while
	// preparing the checkout. Recheck them before issuing the native write.
	fresh, err := s.findRepository(ctx, repo.ID)
	if err != nil || fresh == nil || fresh.LoreRepositoryID == nil || *fresh.LoreRepositoryID != *repo.LoreRepositoryID {
		return &apiError{status: http.StatusConflict, message: "unable to verify the current native repository"}
	}
	if allowed, err := s.canArchiveBranch(ctx, user, fresh); err != nil || !allowed {
		return &apiError{status: http.StatusForbidden, message: "branch archive requires an active native repository and repository administration permission"}
	}
	if tip, err := s.mirrorBranchTip(ctx, dir, token, id); err != nil || !strings.EqualFold(tip, revision) {
		return &apiError{status: http.StatusConflict, message: "the branch tip changed or is unavailable; refresh and try again"}
	}
	if beforeArchive != nil {
		if failure := beforeArchive(ctx); failure != nil {
			return failure
		}
	}
	// Never supply --force: Lore independently rejects protected branches.
	// The stock archive command acts by branch ID, not an atomic revision CAS.
	_, archiveErr := s.runMirrorLore(ctx, dir, token, false, "--remote", "branch", "archive", id)
	events, err = s.runMirrorLore(ctx, dir, token, false, "--remote", "branch", "info", id)
	if err == nil && archivedBranchInfo(events, id, revision, branch.Name) {
		return nil
	}
	status := http.StatusServiceUnavailable
	if archiveErr != nil && err == nil {
		status = http.StatusConflict
	}
	return &apiError{status: status, message: "the archive could not be confirmed; refresh the branch list"}
}

func (s *Server) archiveWorkbenchBranch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	if user == "" {
		fail(w, r, http.StatusUnauthorized, "sign in to archive a branch")
		return
	}
	allowed, err := s.canArchiveBranch(r.Context(), user, repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to check repository permissions")
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "branch archive requires an active native repository and repository administration permission")
		return
	}
	id := strings.ToLower(r.PathValue("branch_id"))
	var input struct {
		Revision string `json:"revision"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if !fullMergeHash(id, 32) || decoder.Decode(&input) != nil ||
		decoder.Decode(new(any)) != io.EOF || !fullMergeHash(input.Revision, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "provide a valid branch and its confirmed revision")
		return
	}
	if failure := s.archiveNativeBranch(r.Context(), user, repo, id, input.Revision, nil); failure != nil {
		fail(w, r, failure.status, failure.message)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
