package repoapi

import (
	"context"
	"errors"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Bound reads across repositories, in addition to the runner's output limit.
// The scan queries metadata only: it does not sync or materialize a checkout.
var repositoryUsageSlots = make(chan struct{}, 2)
var errUsageTree = errors.New("unable to verify the default branch tree")

const (
	maxUsageGroups       = 6
	usageTypesPageSize   = 20
	maxUsageMeasurements = 8
	usageMeasurementTTL  = 10 * time.Minute
)

// Keep byte totals within the exact integer range shared by Go and the browser.
const maxTrackedBytes = 1<<53 - 1

type repositoryUsageGroup struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Bytes uint64 `json:"bytes"`
	Files int    `json:"files"`
}

type repositoryUsageType struct {
	Extension string `json:"extension"`
	Bytes     uint64 `json:"bytes"`
	Files     int    `json:"files"`
}

type repositoryUsageTypePage struct {
	MeasurementID string                `json:"measurement_id"`
	Page          int                   `json:"page"`
	Pages         int                   `json:"pages"`
	Total         int                   `json:"total"`
	Groups        []repositoryUsageType `json:"groups"`
}

type repositoryUsageResponse struct {
	Branch          string                   `json:"branch"`
	Revision        string                   `json:"revision"`
	MeasuredAt      string                   `json:"measured_at"`
	Bytes           uint64                   `json:"bytes"`
	Files           int                      `json:"files"`
	ExcludedEntries int                      `json:"excluded_entries"`
	Groups          []repositoryUsageGroup   `json:"groups"`
	FileTypes       *repositoryUsageTypePage `json:"file_types,omitempty"`
	types           []repositoryUsageType
}

func parseRepositoryUsage(events []loreEvent, revision string) (repositoryUsageResponse, error) {
	result := repositoryUsageResponse{Revision: revision, Groups: make([]repositoryUsageGroup, 0)}
	groups := make(map[string]repositoryUsageGroup)
	typeGroups := make(map[string]repositoryUsageType)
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
		ext := usageExtension(name)
		typeGroup, found := typeGroups[ext]
		if !found {
			// Do not hold the full native path in memory through its suffix.
			ext = strings.Clone(ext)
			typeGroup.Extension = ext
		}
		typeGroup.Bytes += size
		typeGroup.Files++
		typeGroups[ext] = typeGroup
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
	result.types = make([]repositoryUsageType, 0, len(typeGroups))
	for _, group := range typeGroups {
		result.types = append(result.types, group)
	}
	slices.SortFunc(result.types, func(a, b repositoryUsageType) int {
		switch {
		case a.Bytes > b.Bytes:
			return -1
		case a.Bytes < b.Bytes:
			return 1
		default:
			return strings.Compare(a.Extension, b.Extension)
		}
	})
	return result, nil
}

func usageExtension(name string) string {
	base := path.Base(name)
	extension := path.Ext(base)
	if len(extension) < 2 || len(extension) == len(base) {
		return ""
	}
	return strings.ToLower(extension)
}

type repositoryUsageMeasurement struct {
	id, repoID string
	expires    time.Time
	report     repositoryUsageResponse
}

// A measurement pins both breakdowns to one native metadata scan, including
// when pagination overlaps a new native push. Measurements are short-lived
// and independently permission-checked on every request. This is not a
// cache of the branch tip: opening the page and Recalculate still scan fresh.
type repositoryUsageMeasurements struct {
	mu     sync.Mutex
	recent []repositoryUsageMeasurement
}

func (m *repositoryUsageMeasurements) add(repoID string, report repositoryUsageResponse, now time.Time) repositoryUsageMeasurement {
	item := repositoryUsageMeasurement{uuid.NewString(), repoID, now.Add(usageMeasurementTTL), report}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recent = slices.DeleteFunc(m.recent, func(entry repositoryUsageMeasurement) bool { return !now.Before(entry.expires) })
	if len(m.recent) >= maxUsageMeasurements {
		m.recent = slices.Delete(m.recent, 0, 1)
	}
	m.recent = append(m.recent, item)
	return item
}

func (m *repositoryUsageMeasurements) get(repoID, id string, now time.Time) (repositoryUsageMeasurement, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recent = slices.DeleteFunc(m.recent, func(entry repositoryUsageMeasurement) bool { return !now.Before(entry.expires) })
	for _, item := range m.recent {
		if item.id == id && item.repoID == repoID {
			return item, true
		}
	}
	return repositoryUsageMeasurement{}, false
}

func (m repositoryUsageMeasurement) page(page int) (repositoryUsageResponse, bool) {
	types := m.report.types
	pages := max(1, (len(types)+usageTypesPageSize-1)/usageTypesPageSize)
	if page < 1 || page > pages {
		return repositoryUsageResponse{}, false
	}
	start := (page - 1) * usageTypesPageSize
	report := m.report
	report.FileTypes = &repositoryUsageTypePage{
		MeasurementID: m.id,
		Page:          page,
		Pages:         pages,
		Total:         len(types),
		Groups:        types[start:min(start+usageTypesPageSize, len(types))],
	}
	return report, true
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
	query := r.URL.Query()
	if query.Has("measurement") || query.Has("page") {
		measurementID := query.Get("measurement")
		page, pageErr := strconv.Atoi(query.Get("page"))
		if _, idErr := uuid.Parse(measurementID); len(measurementID) != 36 || idErr != nil || pageErr != nil || page < 1 {
			fail(w, r, http.StatusUnprocessableEntity, "A valid usage measurement and page are required.")
			return
		}
		measurement, ok := s.usageMeasurements.get(repo.ID, measurementID, time.Now())
		if !ok {
			fail(w, r, http.StatusNotFound, "This usage measurement is no longer available. Recalculate usage to get a new report.")
			return
		}
		report, ok := measurement.page(page)
		if !ok {
			fail(w, r, http.StatusUnprocessableEntity, "That file-type page does not exist in this measurement.")
			return
		}
		writeJSON(w, http.StatusOK, report)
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
	observed := time.Now()
	usage, defaultID, err := s.measureRepositoryUsage(ctx, repo, callerID, s.runLoreLimited)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, err.Error())
		return
	}
	// A ranking observation is deliberately best effort: an unavailable stats
	// write must not hide the already verified per-repository usage report.
	_ = s.recordRepositoryUsage(ctx, repo, usage, defaultID, observed)
	now := time.Now()
	usage.MeasuredAt = observed.UTC().Format(time.RFC3339Nano)
	measurement := s.usageMeasurements.add(repo.ID, usage, now)
	report, _ := measurement.page(1)
	writeJSON(w, http.StatusOK, report)
}

type repositoryUsageLore func(ctx context.Context, workspace, callerID string, offline bool, args ...string) ([]loreEvent, error)

func (s *Server) measureRepositoryUsage(ctx context.Context, repo *repository, callerID string, run repositoryUsageLore) (repositoryUsageResponse, string, error) {
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		return repositoryUsageResponse{}, "", errors.New("Repository storage is unavailable.")
	}
	offline := s.remote == ""
	prefix := []string{}
	if !offline {
		prefix = append(prefix, "--remote")
	}
	events, err := run(ctx, workspace, callerID, offline, append(prefix, "repository", "info")...)
	defaultID := readDefaultBranch(events)
	if err != nil || defaultID == "" {
		return repositoryUsageResponse{}, "", errors.New("Unable to verify the Lore default branch.")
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
		events, err = run(ctx, workspace, callerID, false, "--remote", "branch", "info", defaultID)
		branch, found = branchFromInfo(events, defaultID)
	}
	if err != nil {
		return repositoryUsageResponse{}, "", errors.New("Unable to read the Lore default branch.")
	}
	if !found || strings.Trim(branch.Revision, "0") == "" {
		return repositoryUsageResponse{}, "", errors.New("No readable default-branch revision is available yet.")
	}
	pin := defaultID + "@" + branch.Revision
	events, err = run(ctx, workspace, callerID, offline, append(prefix, "repository", "dump", "--revision", pin)...)
	if err != nil {
		return repositoryUsageResponse{}, "", errors.New("Unable to scan the Lore tree within the time or output limit.")
	}
	usage, err := parseRepositoryUsage(events, branch.Revision)
	if err != nil {
		return repositoryUsageResponse{}, "", err
	}
	usage.Branch = branch.Name
	return usage, defaultID, nil
}
