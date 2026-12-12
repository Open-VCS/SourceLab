package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Open-VCS/VersionLab/internal/codesearch"
)

const (
	codeSearchManifestLimit  = 8000
	codeSearchFolderMaxBytes = 256
	codeSearchFolderMaxDepth = 8
)

var codeSearchReads = make(chan struct{}, 3)
var codeSearchAdmission = struct {
	sync.Mutex
	tokens float64
	last   time.Time
}{tokens: 6, last: time.Now()}

func codeSearchProbeAllowed() bool {
	codeSearchAdmission.Lock()
	defer codeSearchAdmission.Unlock()
	now := time.Now()
	codeSearchAdmission.tokens = min(6, codeSearchAdmission.tokens+2*now.Sub(codeSearchAdmission.last).Seconds())
	codeSearchAdmission.last = now
	if codeSearchAdmission.tokens < 1 {
		return false
	}
	codeSearchAdmission.tokens--
	return true
}

var errCodeSearchPin = errors.New("the selected active branch no longer has this revision")
var errCodeSearchFolder = errors.New("the selected folder is not an ordinary folder in this repository")
var errCodeSearchScope = errors.New("code search scope is unavailable")

type codeSearchPin struct {
	Branch   string `json:"branch_id"`
	Revision string `json:"revision"`
	Folder   string `json:"folder,omitempty"`
}

func (p *codeSearchPin) validate() bool {
	p.Branch, p.Revision = strings.ToLower(p.Branch), strings.ToLower(p.Revision)
	return fullMergeHash(p.Branch, 32) && fullMergeHash(p.Revision, 64)
}

func (p *codeSearchPin) validFolder() bool {
	if p.Folder == "" {
		return true
	}
	p.Folder = strings.TrimSuffix(p.Folder, "/")
	return len(p.Folder) <= codeSearchFolderMaxBytes && strings.Count(p.Folder, "/") < codeSearchFolderMaxDepth &&
		utf8.ValidString(p.Folder) && !strings.ContainsAny(p.Folder, "\x00\r\n") && validRepositoryPath(p.Folder) &&
		p.Folder != ".lore" && !strings.HasPrefix(p.Folder, ".lore/")
}

func (s *Server) registerCodeSearch(mux *http.ServeMux) {
	const route = "/api/v1/repos/{repo_id}/code-search"
	mux.HandleFunc("POST "+route+"/build", s.startCodeSearch)
	mux.HandleFunc("GET "+route, s.readCodeSearch)
}

func (s *Server) codeSearchKey(w http.ResponseWriter, r *http.Request, pin *codeSearchPin) (codesearch.Key, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, ok := s.caller(w, r, true)
	if !ok {
		return codesearch.Key{}, false
	}
	if !isUUID(r.PathValue("repo_id")) || !pin.validate() {
		fail(w, r, 422, "provide an exact native branch and revision")
		return codesearch.Key{}, false
	}
	if !pin.validFolder() {
		fail(w, r, 422, "choose a repository-relative folder of at most eight levels and 256 bytes")
		return codesearch.Key{}, false
	}
	if s.codeSearch == nil {
		fail(w, r, 503, "code search is unavailable on this instance")
		return codesearch.Key{}, false
	}
	repo, err := s.repositoryForView(r.Context(), r.PathValue("repo_id"), user)
	if err != nil {
		e := normalizeError(err)
		fail(w, r, e.status, e.message)
		return codesearch.Key{}, false
	}
	if repo.LoreRepositoryID == nil {
		fail(w, r, 422, "code search requires a managed native repository")
		return codesearch.Key{}, false
	}
	return codesearch.Key{Actor: user, Repository: repo.ID, Native: strings.ToLower(*repo.LoreRepositoryID), Branch: pin.Branch, Revision: pin.Revision, Folder: pin.Folder}, true
}

func (s *Server) admitCodeSearch(ctx context.Context, key codesearch.Key) (string, string, error) {
	select {
	case codeSearchReads <- struct{}{}:
		defer func() { <-codeSearchReads }()
	default:
		return "", "", codesearch.ErrBusy
	}
	if !codeSearchProbeAllowed() {
		return "", "", codesearch.ErrBusy
	}
	return s.authorizeCodeSearch(ctx, key)
}

// The single build worker revalidates independently of browser polling and
// cannot be starved by rate-limited status requests for other jobs.
func (s *Server) authorizeCodeSearch(ctx context.Context, key codesearch.Key) (string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2750*time.Millisecond)
	defer cancel()
	var active int
	err := s.orm.WithContext(ctx).Raw("SELECT COUNT(*) FROM users WHERE id=? AND suspended=FALSE", key.Actor).Row().Scan(&active)
	if err != nil || active != 1 {
		return "", "", errCodeSearchScope
	}
	repo, err := s.repositoryForView(ctx, key.Repository, key.Actor)
	if err != nil || s.remote == "" || repo.LoreRepositoryID == nil || !strings.EqualFold(*repo.LoreRepositoryID, key.Native) || !validLoreRemoteName(repo.LoreRemoteName) {
		return "", "", errCodeSearchScope
	}
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(workspace, repo) {
		return "", "", errCodeSearchScope
	}
	token, err := s.accessToken(ctx, key.Actor)
	if err != nil || token == "" {
		return "", "", errCodeSearchScope
	}
	events, err := s.runMirrorLore(ctx, workspace, token, false, "--remote", "branch", "info", key.Branch)
	if err != nil {
		return "", "", errCodeSearchScope
	}
	row, activeBranch := branchFromInfo(events, key.Branch)
	if !activeBranch || !strings.EqualFold(row.Revision, key.Revision) {
		return "", "", errCodeSearchPin
	}
	return workspace, token, nil
}

func codeSearchFailure(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errCodeSearchPin):
		fail(w, r, 409, "the branch changed or is unavailable; select its current revision")
	case errors.Is(err, errCodeSearchScope):
		fail(w, r, 404, "code search scope is unavailable")
	case errors.Is(err, codesearch.ErrBusy):
		fail(w, r, 429, "code search is busy; try again shortly")
	case errors.Is(err, codesearch.ErrNotReady):
		fail(w, r, 409, "build an index for this revision before searching")
	case errors.Is(err, codesearch.ErrQuery):
		fail(w, r, 422, err.Error())
	default:
		fail(w, r, 503, "code search is temporarily unavailable")
	}
}

func (s *Server) startCodeSearch(w http.ResponseWriter, r *http.Request) {
	var pin codeSearchPin
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	dec.DisallowUnknownFields()
	if dec.Decode(&pin) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		fail(w, r, 400, "invalid code search pin")
		return
	}
	key, ok := s.codeSearchKey(w, r, &pin)
	if !ok {
		return
	}
	if _, _, err := s.admitCodeSearch(r.Context(), key); err != nil {
		codeSearchFailure(w, r, err)
		return
	}
	status, err := s.codeSearch.Start(key, func(ctx context.Context, add func(string, []byte) error) (codesearch.Coverage, error) {
		return s.buildCodeSearch(ctx, key, add)
	})
	if err != nil {
		codeSearchFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, status)
}

func (s *Server) readCodeSearch(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	pin := codeSearchPin{Branch: query.Get("branch_id"), Revision: query.Get("revision"), Folder: query.Get("folder")}
	key, ok := s.codeSearchKey(w, r, &pin)
	if !ok {
		return
	}
	needle := query.Get("q")
	if query.Has("q") {
		if err := codesearch.Validate(needle); err != nil {
			codeSearchFailure(w, r, err)
			return
		}
	}
	if _, _, err := s.admitCodeSearch(r.Context(), key); err != nil {
		codeSearchFailure(w, r, err)
		return
	}
	status := s.codeSearch.Status(key)
	if !query.Has("q") {
		writeJSON(w, 200, status)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
	defer cancel()
	select {
	case codeSearchReads <- struct{}{}:
		defer func() { <-codeSearchReads }()
	default:
		codeSearchFailure(w, r, codesearch.ErrBusy)
		return
	}
	items, truncated, err := s.codeSearch.Search(ctx, key, needle)
	if err != nil {
		codeSearchFailure(w, r, err)
		return
	}
	// Do not return a completed query after web permission has changed
	// (e.g. while waiting for another query on the same SQLite connection).
	var active int
	err = s.orm.WithContext(ctx).Raw("SELECT COUNT(*) FROM users WHERE id=? AND suspended=FALSE", key.Actor).Row().Scan(&active)
	repo, repoErr := s.repositoryForView(ctx, key.Repository, key.Actor)
	if err != nil || active != 1 || repoErr != nil || repo.LoreRepositoryID == nil || !strings.EqualFold(*repo.LoreRepositoryID, key.Native) {
		codeSearchFailure(w, r, errCodeSearchScope)
		return
	}
	writeJSON(w, 200, struct {
		codesearch.Status
		Items     []codesearch.Match `json:"items"`
		Truncated bool               `json:"truncated"`
	}{status, items, truncated})
}

type searchNode struct {
	Name, TypeData string
	Mode, Flags    uint32
	ID             *uint64
	Size           *int64
}

func parseCodeSearchManifest(events []loreEvent, key codesearch.Key) ([]searchNode, int, error) {
	nodes := map[string]searchNode{}
	began, ended, success := false, false, false
	invalid := errors.New("incomplete or mismatched native tree")
	folderBase := path.Base(key.Folder)
	folderParent := path.Dir(key.Folder)
	for _, ev := range events {
		switch ev.TagName {
		case "repositoryDumpBegin":
			var header struct{ Repository, Revision string }
			if began || json.Unmarshal(ev.Data, &header) != nil || !strings.EqualFold(header.Repository, key.Native) || !strings.EqualFold(header.Revision, key.Revision) {
				return nil, 0, invalid
			}
			began = true
		case "repositoryStateDumpNode":
			var node searchNode
			if !began || ended || len(nodes) >= codeSearchManifestLimit || json.Unmarshal(ev.Data, &node) != nil {
				return nil, 0, invalid
			}
			name := strings.TrimSuffix(node.Name, "/")
			if key.Folder != "" {
				// Lore names a scoped dump relative to the scope's parent.
				// Require its exact starting node and never join/clean an
				// unvalidated native path.
				if len(nodes) == 0 && (name != folderBase || !ownSearchDirectory(node)) {
					return nil, 0, errCodeSearchFolder
				}
				if name != folderBase && !strings.HasPrefix(name, folderBase+"/") {
					return nil, 0, invalid
				}
			}
			if !validRepositoryPath(name) || !utf8.ValidString(name) || len(name) > 1024 || strings.ContainsAny(name, "\r\n\x00") {
				return nil, 0, invalid
			}
			if prior, dup := nodes[name]; dup {
				// Stock Lore expands a link by emitting a zero-ID pseudo
				// directory with the identical path. Keep the actual link
				// at the mount point, never use its expansion as ancestry.
				isExpansion := func(n searchNode) bool {
					return n.ID != nil && *n.ID == 0 && n.Flags == 0 && strings.HasSuffix(n.Name, "/") && strings.HasPrefix(n.TypeData, "child ")
				}
				isLink := func(n searchNode) bool {
					return n.ID != nil && *n.ID != 0 && n.Flags == 2 && strings.HasPrefix(n.TypeData, "link ")
				}
				switch {
				case isLink(prior) && isExpansion(node):
					continue
				case isExpansion(prior) && isLink(node):
					nodes[name] = node
				default:
					return nil, 0, invalid
				}
			} else {
				nodes[name] = node
			}
		case "repositoryDumpEnd":
			if !began || ended {
				return nil, 0, invalid
			}
			ended = true
		case "complete":
			var event struct{ Status *int }
			if json.Unmarshal(ev.Data, &event) == nil && event.Status != nil && *event.Status == 0 {
				success = true
			}
		}
	}
	if !began || !ended || !success {
		return nil, 0, invalid
	}
	if key.Folder != "" && !ownSearchDirectory(nodes[folderBase]) {
		return nil, 0, errCodeSearchFolder
	}
	files := make([]searchNode, 0)
	excluded := 0
	for name, node := range nodes {
		safe := true
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if !ownSearchDirectory(nodes[parent]) || parent == ".lore" {
				safe = false
				break
			}
		}
		// Do not even count descendants of links or unknown nodes. A
		// count of excluded roots is useful without leaking linked tree size.
		if !safe {
			continue
		}
		if ownSearchDirectory(node) && name != ".lore" {
			continue
		}
		if node.Name != name || node.Flags&^uint32(0x5) != 0 || node.Size == nil || *node.Size < 0 || node.Mode > 0x1fff || !strings.HasPrefix(node.TypeData, "addr ") || name == ".lore" {
			excluded++
			continue
		}
		if key.Folder != "" && folderParent != "." {
			node.Name = folderParent + "/" + node.Name
		}
		files = append(files, node)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, excluded, nil
}

func ownSearchDirectory(node searchNode) bool {
	return node.ID != nil && *node.ID != 0 && strings.HasSuffix(node.Name, "/") && strings.HasPrefix(node.TypeData, "child ") && node.Flags == 0 && node.Mode <= 0x1fff
}

func (s *Server) buildCodeSearch(ctx context.Context, key codesearch.Key, add func(string, []byte) error) (codesearch.Coverage, error) {
	dir, token, err := s.authorizeCodeSearch(ctx, key)
	if err != nil {
		return codesearch.Coverage{}, err
	}
	dump := []string{"--remote", "repository", "dump", "--revision", key.Revision}
	if key.Folder != "" {
		parts := strings.Split(key.Folder, "/")
		// Lore may resolve a path inside a linked repository without
		// reporting the link in the resulting dump. Verify each ancestor
		// from the outside in before asking for its descendants.
		for i := 1; i < len(parts); i++ {
			ancestor := key
			ancestor.Folder = strings.Join(parts[:i], "/")
			probe, err := s.runMirrorLore(ctx, dir, token, false,
				append(append([]string{}, dump...), "--path="+ancestor.Folder, "--max-depth=1")...)
			if err != nil {
				return codesearch.Coverage{}, err
			}
			if _, _, err := parseCodeSearchManifest(probe, ancestor); err != nil {
				return codesearch.Coverage{}, err
			}
		}
		dump = append(dump, "--path="+key.Folder)
	}
	events, err := s.runMirrorLore(ctx, dir, token, false, dump...)
	if err != nil {
		return codesearch.Coverage{}, err
	}
	files, excluded, err := parseCodeSearchManifest(events, key)
	if err != nil {
		return codesearch.Coverage{}, err
	}
	coverage := codesearch.Coverage{Excluded: excluded}
	scratch, err := os.MkdirTemp("", "versionlab-code-search-")
	if err != nil {
		return coverage, err
	}
	defer os.RemoveAll(scratch)
	output := filepath.Join(scratch, "blob")
	var fetched int64
	var attempted int
	for _, node := range files {
		if ctx.Err() != nil {
			return coverage, ctx.Err()
		}
		if *node.Size > codesearch.MaxFileBytes || fetched+*node.Size > codesearch.MaxSourceBytes || attempted >= codesearch.MaxFiles {
			coverage.Limited++
			continue
		}
		attempted++
		fetched += *node.Size
		_, err := s.runMirrorLore(ctx, dir, token, false, "--remote", "file", "write", "--path="+node.Name, "--revision", key.Revision, "--output", output)
		if err != nil {
			return coverage, err
		}
		data, err := readSearchBlob(output, *node.Size)
		_ = os.Remove(output)
		if err != nil {
			return coverage, err
		}
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || bytes.HasPrefix(data, []byte("version https://git-lfs.github.com/spec/v1")) {
			coverage.Excluded++
			continue
		}
		// Match the browser's existing source line preview limit.
		if capped, limited := limitSearchLines(data); limited {
			data = capped
			coverage.Limited++
		}
		if err := add(node.Name, data); err != nil {
			return coverage, err
		}
	}
	_, _, err = s.authorizeCodeSearch(ctx, key)
	return coverage, err
}

func readSearchBlob(name string, expected int64) ([]byte, error) {
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() != expected || expected > codesearch.MaxFileBytes {
		return nil, errors.New("native code search file differs from the verified tree")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, expected+1))
	if err != nil || int64(len(data)) != expected {
		return nil, errors.New("native code search file differs from the verified tree")
	}
	return data, nil
}

func limitSearchLines(data []byte) ([]byte, bool) {
	const maxBrowserLines = 20_000
	lines := 0
	for i, b := range data {
		if b != '\n' {
			continue
		}
		lines++
		if lines == maxBrowserLines && i+1 < len(data) {
			return data[:i+1], true
		}
	}
	return data, false
}
