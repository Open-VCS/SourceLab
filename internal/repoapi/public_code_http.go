package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

type publicCodeView struct {
	scope    publicCodeScope
	branch   workbenchBranch
	selector string
}

// code_branch is explicit: old exact revision links stay immutable, and a
// mixed request may constrain (but must never override) the shared live pin.
func (s *Server) publicCodeHTTP(w http.ResponseWriter, r *http.Request, user string, repo *repository) (*publicCodeView, bool) {
	q := r.URL.Query()
	selectors, marked := q["code_branch"]
	if !marked {
		return nil, true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if len(selectors) != 1 || !(selectors[0] == "default" || fullMergeHash(selectors[0], 32) && strings.ToLower(selectors[0]) == selectors[0]) {
		fail(w, r, 422, "code_branch must be default or an exact lowercase branch ID")
		return nil, false
	}
	revisions := q["revision"]
	if len(revisions) > 1 || len(revisions) == 1 && !fullMergeHash(revisions[0], 64) {
		fail(w, r, 422, "a live Code revision constraint must be an exact revision")
		return nil, false
	}
	scope, eligible, err := s.publicCodeScope(r.Context(), repo.ID, user)
	if err != nil {
		writePublicCodeError(w, r, err)
		return nil, false
	}
	if !eligible {
		fail(w, r, 404, "public repository Code is not available")
		return nil, false
	}
	branch, err := s.publicCodeBranch(r.Context(), scope, selectors[0])
	if err != nil {
		writePublicCodeError(w, r, err)
		return nil, false
	}
	if len(revisions) == 1 && !strings.EqualFold(revisions[0], branch.Revision) {
		fail(w, r, 409, "the branch has changed; refresh the repository view")
		return nil, false
	}
	return &publicCodeView{scope, branch, selectors[0]}, true
}

func writePublicCodeError(w http.ResponseWriter, r *http.Request, err error) {
	var api *apiError
	if errors.As(err, &api) {
		fail(w, r, api.status, api.message)
		return
	}
	w.Header().Set("Retry-After", "1")
	fail(w, r, 503, "public repository content could not be verified; retry shortly")
}

func (s *Server) publicCodeRun(ctx context.Context, reader publicCodeReader, args ...string) ([]loreEvent, error) {
	cli, ok := s.lore.(usageScopedCLI)
	if !ok || reader.Token == "" {
		return nil, errLoreUnavailable
	}
	raw, err := cli.RunLimitedWithAccessToken(ctx, reader.Workdir, reader.Token, maxCompareOutputBytes, append([]string{"--json", "--no-gc", "--remote"}, args...)...)
	if err != nil {
		return nil, err
	}
	var events []loreEvent
	for _, line := range strings.Split(raw, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var e loreEvent
		if json.Unmarshal([]byte(line), &e) != nil || e.TagName == "" {
			return nil, errPinnedRootUnverified
		}
		events = append(events, e)
	}
	if len(events) == 0 || events[len(events)-1].TagName != "complete" || !successfulCodeOwnerLoreEvent(events[len(events)-1].Data) {
		return nil, errPinnedRootUnverified
	}
	return events, nil
}

type publicCodeNode struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	Regular bool   `json:"regular,omitempty"`
	Size    int64  `json:"size,omitempty"`
}

func publicCodePath(name string) bool {
	return len(name) <= 4096 && !strings.ContainsRune(name, 0) && (name == "" || validRepositoryPath(name))
}

func publicDirectoryNodes(events []loreEvent, native, revision, dir string) ([]publicCodeNode, error) {
	nodes := make([]publicCodeNode, 0)
	seen := map[string]bool{}
	gotDir := dir == ""
	err := walkPinnedRoot(events, native, revision, func(n pinnedRootNode) error {
		name := scopedTreePath(dir, strings.TrimSuffix(n.Name, "/"))
		directory := n.Flags == 0 && n.Mode <= 0x1fff && strings.HasPrefix(n.TypeData, "child ")
		if dir != "" && name == dir {
			if gotDir || !directory {
				return errPinnedRootUnverified
			}
			gotDir = true
			return nil
		}
		if !gotDir || !publicCodePath(name) || name == "" || !isDirectChild(dir, name) || seen[name] {
			return errPinnedRootUnverified
		}
		seen[name] = true
		row := publicCodeNode{Path: name, Kind: "file"}
		if directory {
			row.Kind = "dir"
		} else if n.boundedRegularFile(1<<63 - 1) {
			row.Regular = true
			row.Size = *n.Size
		}
		nodes = append(nodes, row)
		return nil
	})
	if err != nil || !gotDir {
		return nil, errPinnedRootUnverified
	}
	return nodes, nil
}

// readPublicDirectory reads one shallow, repository-owned directory on an exact
// native branch/revision. Callers verify its ancestry from the root first.
func (s *Server) readPublicDirectory(ctx context.Context, r publicCodeReader, branch, revision, dir string) ([]publicCodeNode, error) {
	args := []string{"repository", "dump", "--revision", branch + "@" + revision, "--max-depth=1"}
	if dir != "" {
		args[len(args)-1] = "--max-depth=2"
		args = append(args, "--path="+dir)
	}
	events, err := s.publicCodeRun(ctx, r, args...)
	if err != nil {
		return nil, err
	}
	return publicDirectoryNodes(events, r.Native, revision, dir)
}

func (s *Server) publicCodeDirectory(ctx context.Context, v *publicCodeView, dir string) ([]publicCodeNode, error) {
	if !publicCodePath(dir) {
		return nil, &apiError{422, "invalid repository directory"}
	}
	// Only publicCodeBranch may attest an actually unborn native branch.
	if v.branch.Revision == "" {
		if dir != "" {
			return nil, &apiError{404, "directory not found"}
		}
		return []publicCodeNode{}, nil
	}
	// Each step verifies the parent from the outside in. A linked Lore tree
	// can look like a directory in a leaf dump; it is never traversed.
	// Bound the whole path proof, rather than imposing a new, arbitrary path
	// depth limit on repositories with deeply nested source trees. Completed
	// ancestor proofs are shared on retry; expiry never turns into an empty list.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	dirs := []string{""}
	if dir != "" {
		parts := strings.Split(dir, "/")
		for i := range parts {
			dirs = append(dirs, strings.Join(parts[:i+1], "/"))
		}
	}
	var nodes []publicCodeNode
	for _, d := range dirs {
		if d != "" {
			own := false
			for _, n := range nodes {
				if n.Path == d && n.Kind == "dir" {
					own = true
					break
				}
			}
			if !own {
				return nil, &apiError{404, "directory not found in the repository's own tree"}
			}
		}
		encoded, err := s.publicCodeBytes(ctx, v.scope, v.branch, "dir", d, func(ctx context.Context, reader publicCodeReader) ([]byte, error) {
			ns, err := s.readPublicDirectory(ctx, reader, v.branch.ID, v.branch.Revision, d)
			if err != nil {
				return nil, err
			}
			return json.Marshal(ns)
		})
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(encoded, &nodes); err != nil {
			return nil, err
		}
	}
	return nodes, nil
}

func (s *Server) publicCodeFileNode(ctx context.Context, v *publicCodeView, name string) (publicCodeNode, error) {
	if name == "" || !publicCodePath(name) {
		return publicCodeNode{}, &apiError{422, "invalid file path"}
	}
	d := ""
	if pos := strings.LastIndexByte(name, '/'); pos >= 0 {
		d = name[:pos]
	}
	ns, err := s.publicCodeDirectory(ctx, v, d)
	if err != nil {
		return publicCodeNode{}, err
	}
	for _, n := range ns {
		if n.Path == name && n.Regular {
			return n, nil
		}
	}
	return publicCodeNode{}, &apiError{404, "file not found in the repository's own tree"}
}

// Recheck the caller immediately before writing the body: revocation wins over
// in-flight cache loads, including a public-to-private transition during a fill.
func (s *Server) publicCodeCurrent(w http.ResponseWriter, r *http.Request, user string, v *publicCodeView) bool {
	scope, eligible, err := s.publicCodeScope(r.Context(), v.scope.Repo, user)
	if err != nil {
		writePublicCodeError(w, r, err)
		return false
	}
	if !eligible || scope != v.scope {
		fail(w, r, 404, "public repository Code is not available")
		return false
	}
	current, err := s.publicCodeBranch(r.Context(), scope, v.selector)
	if err != nil {
		writePublicCodeError(w, r, err)
		return false
	}
	if current.ID != v.branch.ID || current.Revision != v.branch.Revision {
		fail(w, r, 409, "the branch has changed; refresh the repository view")
		return false
	}
	return true
}

func (s *Server) sendPublicCodeJSON(w http.ResponseWriter, r *http.Request, user string, v *publicCodeView, data []byte, err error) bool {
	if err != nil {
		writePublicCodeError(w, r, err)
		return false
	}
	if !s.publicCodeCurrent(w, r, user, v) {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	_, err = w.Write(append(append(make([]byte, 0, len(data)+1), data...), '\n'))
	return err == nil
}

func (s *Server) publicWorkbenchCatalog(w http.ResponseWriter, r *http.Request, user string, repo *repository, catalog bool) bool {
	v, ok := s.publicCodeHTTP(w, r, user, repo)
	if !ok {
		return true
	}
	if v == nil {
		return false
	}
	c, err := s.publicCodeCatalog(r.Context(), v.scope)
	if err != nil {
		writePublicCodeError(w, r, err)
		return true
	}
	branches := append([]workbenchBranch{}, c.Branches...)
	replaced := false
	for i := range branches {
		if branches[i].ID == v.branch.ID {
			branches[i] = v.branch
			replaced = true
			break
		}
	}
	if !replaced {
		fail(w, r, 409, "the branch list has changed; refresh the repository view")
		return true
	}
	// The existing branch-list DTO requires an exact revision for every row.
	// Expose a separately verified empty selection rather than inventing one.
	branches = slices.DeleteFunc(branches, func(row workbenchBranch) bool { return row.Revision == "" })
	if !s.publicCodeCurrent(w, r, user, v) {
		return true
	}
	if catalog {
		writeJSON(w, 200, map[string]any{"branches": branches, "default_id": c.DefaultID, "can_publish": s.remote != "", "unborn": v.branch.Revision == "", "push_updates": user != "" && !repo.Archived && s.nativeBranchUpdatesAvailable()})
	} else {
		writeJSON(w, 200, struct {
			Branches    []workbenchBranch `json:"branches"`
			PushUpdates bool              `json:"push_updates,omitempty"`
			Unborn      bool              `json:"unborn,omitempty"`
		}{branches, user != "" && !repo.Archived && s.nativeBranchUpdatesAvailable(), v.branch.Revision == ""})
	}
	return true
}

func (s *Server) servePublicTree(w http.ResponseWriter, r *http.Request, user string, v *publicCodeView) {
	dir := r.URL.Query().Get("path")
	nodes, err := s.publicCodeDirectory(r.Context(), v, dir)
	if err != nil {
		writePublicCodeError(w, r, err)
		return
	}
	rows := make([]treeEntryResponse, 0, len(nodes))
	for _, n := range nodes {
		rows = append(rows, treeEntryResponse{n.Path, n.Kind})
	}
	data, err := json.Marshal(treeResponse{rows, v.branch.Revision, v.branch.Revision})
	if s.sendPublicCodeJSON(w, r, user, v, data, err) && dir == "" && r.Method == http.MethodGet && r.Header.Get("X-SourceLab-Web-Overview") == "1" && s.overviewTraffic.Recording(v.scope.Repo) && r.Context().Err() == nil {
		s.overviewTraffic.Record(v.scope.Repo, time.Now())
	}
}
