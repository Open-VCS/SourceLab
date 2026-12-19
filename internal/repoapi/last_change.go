package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	lastChangeBatch        = 16
	lastChangeHistoryLimit = 1024
	lastChangeRowLimit     = 4096
	lastChangeCacheSize    = 16
	lastChangeJobs         = 8
	lastChangeIdle         = 2 * time.Minute
)

var lastChangeSlot = make(chan struct{}, 1)
var errLastChangeHistory = errors.New("unable to verify the selected revision history")

type lastChangeEntry struct {
	Path        string `json:"path"`
	Revision    string `json:"revision"`
	Summary     string `json:"summary"`
	CommittedAt string `json:"committed_at,omitempty"`
}

type lastChanges struct {
	Revision string            `json:"revision"`
	Changes  []lastChangeEntry `json:"changes"`
	Complete bool              `json:"complete"`
	Cursor   string            `json:"cursor,omitempty"`
}

type lastChangeKey struct{ storage, revision, path string }

type lastChangeScan struct {
	key                lastChangeKey
	cursor, position   string
	pending            map[string]bool
	changes            []lastChangeEntry
	started, touched   time.Time
	examined, failures int
	overflow           bool
	done               bool
}

type lastChangeCache struct {
	sync.Mutex
	entries map[lastChangeKey]lastChanges
	fifo    []lastChangeKey
	// In-progress scans are accessed only under lastChangeSlot.
	scans map[lastChangeKey]*lastChangeScan
}

func (c *lastChangeCache) get(key lastChangeKey) (lastChanges, bool) {
	c.Lock()
	defer c.Unlock()
	result, ok := c.entries[key]
	return result, ok
}

func (c *lastChangeCache) put(key lastChangeKey, result lastChanges) {
	if !result.Complete {
		return
	}
	c.Lock()
	defer c.Unlock()
	if c.entries == nil {
		c.entries = make(map[lastChangeKey]lastChanges)
	}
	if _, exists := c.entries[key]; exists {
		return
	}
	if len(c.fifo) >= lastChangeCacheSize {
		delete(c.entries, c.fifo[0])
		c.fifo = c.fifo[1:]
	}
	c.entries[key] = result
	c.fifo = append(c.fifo, key)
}

func (c *lastChangeCache) find(key lastChangeKey, cursor string) (*lastChangeScan, bool) {
	now := time.Now()
	for id, scan := range c.scans {
		if now.Sub(scan.touched) > lastChangeIdle {
			delete(c.scans, id)
		}
	}
	scan := c.scans[key]
	return scan, cursor == "" || (scan != nil && scan.cursor == cursor)
}

func (c *lastChangeCache) start(key lastChangeKey, targets []string, overflow bool) *lastChangeScan {
	if c.scans == nil {
		c.scans = make(map[lastChangeKey]*lastChangeScan)
	}
	if len(c.scans) >= lastChangeJobs {
		var oldest *lastChangeScan
		for _, candidate := range c.scans {
			if oldest == nil || candidate.touched.Before(oldest.touched) {
				oldest = candidate
			}
		}
		delete(c.scans, oldest.key)
	}
	scan := &lastChangeScan{key: key, cursor: uuid.NewString(), position: key.revision, started: time.Now(), touched: time.Now(),
		pending: make(map[string]bool, len(targets)), changes: []lastChangeEntry{}, overflow: overflow}
	for _, target := range targets {
		scan.pending[target] = true
	}
	c.scans[key] = scan
	return scan
}

type lastChangeCommit struct {
	revision, parent, summary, committedAt string
}

// Lore's history stream follows parent[0]. Verify every edge before trusting
// any title and stop instead of jumping across a missing or reordered row.
func lastChangeHistory(events []loreEvent, revision string) ([]lastChangeCommit, error) {
	rows := make([]lastChangeCommit, 0)
	expected := revision
	seen := make(map[string]bool)
	for _, event := range events {
		switch event.TagName {
		case "revisionHistoryEntry":
			var raw struct {
				Revision string
				Parent   branchParents
			}
			if json.Unmarshal(event.Data, &raw) != nil || !fullMergeHash(raw.Revision, 64) ||
				!strings.EqualFold(raw.Revision, expected) || len(raw.Parent[0]) != 64 ||
				!isRevisionHash(raw.Parent[0]) || seen[expected] || len(rows) >= lastChangeBatch {
				return nil, errLastChangeHistory
			}
			seen[expected] = true
			parent := strings.ToLower(raw.Parent[0])
			rows = append(rows, lastChangeCommit{revision: expected, parent: parent, summary: "No message"})
			expected = parent
		case "metadata":
			if len(rows) == 0 {
				continue
			}
			var metadata loreMetadata
			if err := json.Unmarshal(event.Data, &metadata); err != nil {
				continue
			}
			row := &rows[len(rows)-1]
			switch metadata.Key {
			case "message":
				var message string
				if json.Unmarshal(metadata.Value.Data, &message) == nil {
					if title, _, _ := strings.Cut(strings.TrimSpace(message), "\n"); strings.TrimSpace(title) != "" {
						chars := []rune(strings.TrimSpace(title))
						if len(chars) > 255 {
							title = string(chars[:254]) + "…"
						} else {
							title = string(chars)
						}
						row.summary = title
					}
				}
			case "timestamp":
				var millis int64
				if json.Unmarshal(metadata.Value.Data, &millis) == nil && millis > 0 && millis < 253402300800000 {
					row.committedAt = time.UnixMilli(millis).UTC().Format(time.RFC3339)
				}
			}
		}
	}
	if len(rows) == 0 {
		return nil, errLastChangeHistory
	}
	return rows, nil
}

func lastChangeTargets(events []loreEvent, revision, dir string) ([]string, bool, error) {
	if !verifiedDumpPin(events, revision) {
		return nil, false, errLastChangeHistory
	}
	rows := make([]string, 0)
	seen := make(map[string]bool)
	for _, event := range events {
		if event.TagName != "repositoryStateDumpNode" {
			continue
		}
		var node loreDumpNode
		if json.Unmarshal(event.Data, &node) != nil {
			return nil, false, errLastChangeHistory
		}
		name := scopedTreePath(dir, strings.TrimSuffix(node.Name, "/"))
		if !validRepositoryPath(name) || !isDirectChild(dir, name) || seen[name] {
			continue
		}
		seen[name] = true
		rows = append(rows, name)
	}
	slices.Sort(rows)
	return rows[:min(len(rows), lastChangeRowLimit)], len(rows) > lastChangeRowLimit, nil
}

func verifiedDumpPin(events []loreEvent, revision string) bool {
	begin, end := false, false
	for _, event := range events {
		switch event.TagName {
		case "repositoryDumpBegin":
			var row struct{ Revision string }
			if begin || end || json.Unmarshal(event.Data, &row) != nil || !strings.EqualFold(row.Revision, revision) {
				return false
			}
			begin = true
		case "repositoryDumpEnd":
			if !begin || end {
				return false
			}
			end = true
		case "repositoryStateDumpNode":
			if !begin || end {
				return false
			}
		}
	}
	return begin && end
}

// Keep is still an actual modification in Lore diff output (e.g. editing
// the content or changing permissions while keeping the node). Both paths of
// a native move matter for the immediate directory rows that contain them.
func changedListingPaths(events []loreEvent, dir string) (map[string]bool, bool, error) {
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	rows := make(map[string]bool)
	ancestorMoved := false
	for _, event := range events {
		if event.TagName != "revisionDiffFile" {
			continue
		}
		var change struct{ Path, FromPath, Action string }
		if json.Unmarshal(event.Data, &change) != nil {
			return nil, false, errLastChangeHistory
		}
		for _, raw := range []string{change.Path, change.FromPath} {
			if raw == "" {
				continue
			}
			name := strings.TrimSuffix(raw, "/")
			if !validRepositoryPath(name) {
				return nil, false, errLastChangeHistory
			}
			if rest, inside := strings.CutPrefix(name, prefix); inside && rest != "" {
				child, _, _ := strings.Cut(rest, "/")
				rows[prefix+child] = true
			}
			if change.Action != "keep" && (strings.HasPrefix(prefix, name+"/")) {
				ancestorMoved = true
			}
		}
	}
	return rows, ancestorMoved, nil
}

func (scan *lastChangeScan) advance(commits []lastChangeCommit, diff func(parent, child string) ([]loreEvent, error)) {
	previous := scan.examined
	for _, commit := range commits {
		if len(scan.pending) == 0 || scan.examined >= lastChangeHistoryLimit {
			break
		}
		if commit.revision != scan.position {
			break
		}
		all := strings.Trim(commit.parent, "0") == ""
		var changed map[string]bool
		if !all {
			events, err := diff(commit.parent, commit.revision)
			if err != nil {
				break
			}
			changed, all, err = changedListingPaths(events, scan.key.path)
			if err != nil {
				break
			}
		}
		for target := range scan.pending {
			if all || changed[target] {
				scan.changes = append(scan.changes, lastChangeEntry{target, commit.revision, commit.summary, commit.committedAt})
				delete(scan.pending, target)
			}
		}
		scan.position = commit.parent
		scan.examined++
	}
	if scan.examined == previous {
		scan.failures++
	} else {
		scan.failures = 0
	}
	scan.touched = time.Now()
	scan.done = len(scan.pending) == 0 || scan.examined >= lastChangeHistoryLimit || scan.failures >= 3 || time.Since(scan.started) >= lastChangeIdle
}

func (scan *lastChangeScan) result() lastChanges {
	result := lastChanges{Revision: scan.key.revision, Changes: scan.changes,
		Complete: len(scan.pending) == 0 && !scan.overflow}
	if !scan.done {
		result.Cursor = scan.cursor
	}
	return result
}

func writeLastChangePage(w http.ResponseWriter, r *http.Request, result lastChanges, offset int) {
	if offset > len(result.Changes) {
		fail(w, r, http.StatusGone, "The last-change scan expired.")
		return
	}
	result.Changes = result.Changes[offset:]
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) getLastChanges(w http.ResponseWriter, r *http.Request) {
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok || !s.requireLore(w, r) {
		return
	}
	revision := strings.ToLower(r.URL.Query().Get("revision"))
	dir := r.URL.Query().Get("path")
	if (!r.URL.Query().Has("code_branch") && !fullMergeHash(revision, 64)) || (len(dir) > 4096 || dir != "" && !validRepositoryPath(dir)) {
		fail(w, r, http.StatusUnprocessableEntity, "an immutable revision and valid directory path are required")
		return
	}
	if repo.ProvisioningState != "active" {
		fail(w, r, http.StatusConflict, "Repository provisioning is not complete.")
		return
	}
	cursor := r.URL.Query().Get("cursor")
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 || parsed > lastChangeRowLimit || (parsed > 0 && cursor == "") {
			fail(w, r, http.StatusUnprocessableEntity, "invalid last-change offset")
			return
		}
		offset = parsed
	}
	if view, ok := s.publicCodeHTTP(w, r, user, repo); !ok {
		return
	} else if view != nil {
		s.servePublicLastChanges(w, r, user, view, dir, cursor, offset)
		return
	}
	key := lastChangeKey{repo.StorageID, revision, dir}
	if cached, ok := s.lastChangeCache.get(key); ok {
		writeLastChangePage(w, r, cached, offset)
		return
	}
	select {
	case lastChangeSlot <- struct{}{}:
		defer func() { <-lastChangeSlot }()
	case <-time.After(150 * time.Millisecond):
		w.Header().Set("Retry-After", "1")
		fail(w, r, http.StatusServiceUnavailable, "Last-change scans are busy. Try again shortly.")
		return
	case <-r.Context().Done():
		return
	}
	if cached, ok := s.lastChangeCache.get(key); ok {
		writeLastChangePage(w, r, cached, offset)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "Repository storage is unavailable.")
		return
	}
	read := func(args ...string) ([]loreEvent, error) {
		args = append([]string{"--no-block"}, args...)
		events, err := s.runLoreLimited(ctx, workspace, user, true, args...)
		if err != nil && s.remote != "" && ctx.Err() == nil {
			return s.runLoreLimited(ctx, workspace, user, false, append([]string{"--remote"}, args...)...)
		}
		return events, err
	}
	scan, ok := s.lastChangeCache.find(key, cursor)
	if !ok {
		fail(w, r, http.StatusGone, "The last-change scan expired.")
		return
	}
	if scan == nil {
		depth := "1"
		if dir != "" {
			depth = "2"
		}
		treeArgs := []string{"repository", "dump", "--max-depth", depth, "--revision", revision}
		if dir != "" {
			treeArgs = append(treeArgs, "--path", dir)
		}
		tree, err := read(treeArgs...)
		if err != nil {
			fail(w, r, http.StatusServiceUnavailable, errLastChangeHistory.Error())
			return
		}
		targets, overflow, err := lastChangeTargets(tree, revision, dir)
		if err != nil {
			fail(w, r, http.StatusServiceUnavailable, err.Error())
			return
		}
		if len(targets) == 0 {
			result := lastChanges{Revision: revision, Changes: []lastChangeEntry{}, Complete: true}
			s.lastChangeCache.put(key, result)
			writeJSON(w, http.StatusOK, result)
			return
		}
		scan = s.lastChangeCache.start(key, targets, overflow)
	}
	if !scan.done {
		history, err := read("history", "--oneline", "--revision", scan.position, strconv.Itoa(lastChangeBatch))
		var commits []lastChangeCommit
		if err == nil {
			commits, _ = lastChangeHistory(history, scan.position)
		}
		scan.advance(commits, func(parent, child string) ([]loreEvent, error) {
			// Unscoped metadata catches moves across directories and changes
			// to ancestor directory names without reading file contents.
			return read("revision", "diff", parent, "--target", child)
		})
	}
	result := scan.result()
	if result.Complete {
		s.lastChangeCache.put(key, result)
		delete(s.lastChangeCache.scans, key)
	}
	writeLastChangePage(w, r, result, offset)
}
