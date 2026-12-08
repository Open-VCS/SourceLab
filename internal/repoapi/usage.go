package repoapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Bound reads across repositories, in addition to the runner's output limit.
// The scan queries metadata only: it does not sync or materialize a checkout.
var repositoryUsageSlots = make(chan struct{}, 2)
var errUsageTree = errors.New("unable to verify the default branch tree")

const maxUsageGroups = 6

// Keep byte totals within the exact integer range shared by Go and the browser.
const maxTrackedBytes = 1<<53 - 1

type repositoryUsageGroup struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Bytes uint64 `json:"bytes"`
	Files int    `json:"files"`
}

type repositoryUsageResponse struct {
	Branch          string                 `json:"branch"`
	Revision        string                 `json:"revision"`
	MeasuredAt      string                 `json:"measured_at"`
	Bytes           uint64                 `json:"bytes"`
	Files           int                    `json:"files"`
	ExcludedEntries int                    `json:"excluded_entries"`
	Groups          []repositoryUsageGroup `json:"groups"`
}

func parseRepositoryUsage(events []loreEvent, revision string) (repositoryUsageResponse, error) {
	result := repositoryUsageResponse{Revision: revision, Groups: make([]repositoryUsageGroup, 0)}
	groups := make(map[string]repositoryUsageGroup)
	excluded, err := walkTrackedFiles(events, revision, func(name string, size uint64) error {
		if size > maxTrackedBytes-result.Bytes {
			return errUsageTree
		}
		root, _, directory := strings.Cut(name, "/")
		kind := "directory"
		if !directory {
			kind, root = "root", ""
		}
		group := groups[root]
		group.Name, group.Kind = root, kind
		group.Bytes += size
		group.Files++
		groups[root] = group
		result.Bytes += size
		result.Files++
		return nil
	})
	if err != nil {
		return repositoryUsageResponse{}, errUsageTree
	}
	result.ExcludedEntries = excluded
	for _, group := range groups {
		result.Groups = append(result.Groups, group)
	}
	slices.SortFunc(result.Groups, func(a, b repositoryUsageGroup) int {
		switch {
		case a.Bytes > b.Bytes:
			return -1
		case a.Bytes < b.Bytes:
			return 1
		default:
			return strings.Compare(a.Name, b.Name)
		}
	})
	if len(result.Groups) > maxUsageGroups {
		other := repositoryUsageGroup{Kind: "other"}
		for _, group := range result.Groups[maxUsageGroups-1:] {
			other.Bytes += group.Bytes
			other.Files += group.Files
		}
		result.Groups = append(result.Groups[:maxUsageGroups-1], other)
	}
	return result, nil
}

func (s *Server) getRepositoryUsage(w http.ResponseWriter, r *http.Request) {
	callerID, repo, ok := s.workbenchRepo(w, r)
	if !ok {
		return
	}
	if callerID == "" {
		fail(w, r, http.StatusUnauthorized, "authentication required")
		return
	}
	allowed, err := s.canAdmin(r.Context(), repo, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "insufficient permissions to administer repository")
		return
	}
	if !s.requireLore(w, r) {
		return
	}
	if repo.ProvisioningState != "active" {
		fail(w, r, http.StatusConflict, "Usage is available after the repository is provisioned.")
		return
	}
	select {
	case repositoryUsageSlots <- struct{}{}:
		defer func() { <-repositoryUsageSlots }()
	default:
		fail(w, r, http.StatusServiceUnavailable, "Usage scans are busy. Try again shortly.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "Repository storage is unavailable.")
		return
	}
	offline := s.remote == ""
	prefix := []string{}
	if !offline {
		prefix = append(prefix, "--remote")
	}
	events, err := s.runLoreLimited(ctx, workspace, callerID, offline, append(prefix, "repository", "info")...)
	defaultID := readDefaultBranch(events)
	if err != nil || defaultID == "" {
		fail(w, r, http.StatusServiceUnavailable, "Unable to verify the Lore default branch.")
		return
	}
	var branch workbenchBranch
	var found bool
	if offline {
		var branches []workbenchBranch
		branches, err = s.readWorkbenchBranches(ctx, workspace, callerID)
		for _, candidate := range branches {
			if strings.EqualFold(candidate.ID, defaultID) {
				branch, found = candidate, true
				break
			}
		}
	} else {
		// An exact native lookup avoids reading Lore's shared branch-list
		// cache, which can lag a recent push during Recalculate.
		events, err = s.runLoreLimited(ctx, workspace, callerID, false, "--remote", "branch", "info", defaultID)
		branch, found = branchFromInfo(events, defaultID)
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "Unable to read the Lore default branch.")
		return
	}
	if !found || strings.Trim(branch.Revision, "0") == "" {
		fail(w, r, http.StatusServiceUnavailable, "No readable default-branch revision is available yet.")
		return
	}
	pin := defaultID + "@" + branch.Revision
	events, err = s.runLoreLimited(ctx, workspace, callerID, offline, append(prefix, "repository", "dump", "--revision", pin)...)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "Unable to scan the Lore tree within the time or output limit.")
		return
	}
	usage, err := parseRepositoryUsage(events, branch.Revision)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, err.Error())
		return
	}
	usage.Branch = branch.Name
	usage.MeasuredAt = time.Now().UTC().Format(time.RFC3339Nano)
	writeJSON(w, http.StatusOK, usage)
}
