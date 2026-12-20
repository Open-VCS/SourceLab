package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/previewplugins"
	"github.com/Open-VCS/SourceLab/internal/workfeed"
)

// maxFilePreviewBytes bounds how much text is returned in the JSON file view so
// highlighting and rendering stay predictable regardless of file size.
const maxFilePreviewBytes = 1024 * 1024

type treeEntryResponse struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

type treeResponse struct {
	Entries          []treeEntryResponse `json:"entries"`
	Revision         string              `json:"revision"`
	VerifiedRevision string              `json:"verified_revision,omitempty"`
}

type fileResponse struct {
	Content   string `json:"content"`
	IsBinary  bool   `json:"is_binary"`
	Path      string `json:"path"`
	Revision  string `json:"revision"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
	MIME      string `json:"mime"`
}

type historyEntryResponse struct {
	Revision    string `json:"revision"`
	Summary     string `json:"summary"`
	CommittedAt string `json:"committed_at,omitempty"`
	Author      string `json:"author,omitempty"`
	authorID    string
}

type historyResponse struct {
	Entries []historyEntryResponse `json:"entries"`
	HasMore bool                   `json:"has_more"`
	Total   int                    `json:"total"`
}

type readmeResponse struct {
	Content  string `json:"content"`
	Path     string `json:"path"`
	Revision string `json:"revision,omitempty"`
}

type commitRequest struct {
	Message string   `json:"message"`
	Files   []string `json:"files"`
}

type commitResponse struct {
	Revision string `json:"revision"`
	Message  string `json:"message"`
}

func (s *Server) requireLore(w http.ResponseWriter, r *http.Request) bool {
	if s.lore == nil {
		fail(w, r, http.StatusServiceUnavailable, "lore integration is not available")
		return false
	}
	return true
}

func (s *Server) repositoryWorkspace(_ context.Context, repo *repository) (string, error) {
	id := ""
	if repo.LoreRepositoryID != nil {
		id = *repo.LoreRepositoryID
	}
	return s.managedWorkspace(repo.StorageID, id)
}

func (s *Server) managedWorkspace(storageID, loreID string) (string, error) {
	dir, err := s.workspacePath(storageID)
	if err != nil {
		return "", err
	}
	if err := s.managedWorkspaceRemote.Ensure(storageID, loreID); err != nil {
		return "", err
	}
	return dir, nil
}

// syncFromRemote refreshes the shared workspace from the native Lore remote so
// a push from a native client is visible to web readers. It is best effort:
// a fresh repository has no remote revision yet, and local content remains
// readable while the daemon catches up.
func (s *Server) syncFromRemote(ctx context.Context, workspace, callerID string) {
	if s.remote == "" || s.lore == nil {
		return
	}
	args := make([]string, 0, 4)
	if token, err := s.accessToken(ctx, callerID); err == nil && token != "" {
		args = append(args, "--access-token", token)
	}
	// Cache fetched fragments locally so a subsequent offline file read can
	// serve the native revision from this workspace instead of failing with a
	// missing immutable address.
	args = append(args, "--cache", "sync")
	_, _ = s.runLore(ctx, workspace, false, args...)
}

func (s *Server) syncForBrowse(ctx context.Context, workspace, callerID string) {
	if s.remote == "" || s.lore == nil {
		return
	}
	// All callers must first authorize the repository read. A SourceLab
	// user ID is also the identity used when minting the native credential.
	s.browseSyncs.wait(ctx, browseSyncKey{workspace: workspace, callerID: callerID}, func(shared context.Context) {
		s.syncFromRemote(shared, workspace, callerID)
	})
}

// pushToRemote publishes a web commit to the native Lore remote. A failed push
// leaves the commit in the workspace and is reported to the caller so the
// operation is not silently local-only.
func (s *Server) pushToRemote(ctx context.Context, workspace, callerID string) error {
	if s.remote == "" {
		return nil
	}
	args := make([]string, 0, 3)
	token, err := s.accessToken(ctx, callerID)
	if err != nil {
		return &apiError{status: http.StatusServiceUnavailable, message: "native Lore credential unavailable"}
	}
	if token != "" {
		args = append(args, "--access-token", token)
	}
	args = append(args, "push")
	if _, err := s.runLore(ctx, workspace, false, args...); err != nil {
		return loreFailure(err)
	}
	return nil
}

type browseWorkspace struct {
	repoID    string
	callerID  string
	workspace string
}

// resolveBrowseWorkspace preserves the validation and visibility order common
// to tree, history, README and compare. Handlers still own query validation,
// other response headers, and when or how to synchronize the workspace.
func (s *Server) resolveBrowseWorkspace(w http.ResponseWriter, r *http.Request) (browseWorkspace, bool) {
	// Visibility and permissions can change even when the requested revision
	// is immutable. Always check the current request, not a cached response.
	w.Header().Set("Cache-Control", "private, no-store")
	callerID, ok := s.caller(w, r, false)
	if !ok {
		return browseWorkspace{}, false
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return browseWorkspace{}, false
	}
	if !s.requireLore(w, r) {
		return browseWorkspace{}, false
	}
	repo, err := s.repositoryForView(r.Context(), repoID, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return browseWorkspace{}, false
	}
	workspace, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "invalid repository storage path")
		return browseWorkspace{}, false
	}
	return browseWorkspace{repoID: repoID, callerID: callerID, workspace: workspace}, true
}

func (s *Server) getTree(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("code_branch") {
		user, repo, ok := s.workbenchRepo(w, r)
		if !ok {
			return
		}
		v, ok := s.publicCodeHTTP(w, r, user, repo)
		if !ok {
			return
		}
		s.servePublicTree(w, r, user, v)
		return
	}
	target, ok := s.resolveBrowseWorkspace(w, r)
	if !ok {
		return
	}
	path := r.URL.Query().Get("path")
	if path != "" && !validRepositoryPath(path) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository path")
		return
	}
	revision := r.URL.Query().Get("revision")
	if !validWorkbenchRevision(revision) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid revision")
		return
	}

	// This endpoint returns only immediate children. Stock Lore counts
	// the selected directory itself at depth 1 for --path, so a scoped
	// listing needs depth 2 even when the selected path is deeply nested.
	depth := "1"
	if path != "" {
		depth = "2"
	}
	args := []string{"repository", "dump", "--max-depth", depth}
	if isRevisionHash(revision) {
		args = append(args, "--revision", revision)
	}
	if path != "" {
		args = append(args, "--path", path)
	}
	events, err := s.readBrowseTree(r.Context(), target.workspace, target.callerID, revision, args)
	if err != nil {
		api := loreFailure(err)
		fail(w, r, api.status, api.message)
		return
	}

	entries := make([]treeEntryResponse, 0)
	verifiedRevision := verifiedBrowseTreeRevision(events, revision)
	for _, event := range events {
		if event.TagName != "repositoryStateDumpNode" {
			continue
		}
		var node loreDumpNode
		if err := json.Unmarshal(event.Data, &node); err != nil {
			continue
		}
		kind := "file"
		// A typed repository link retains its legacy, non-directory row.
		// Lore 0.16 adds a slash to its label, not a directory to this tree.
		if !node.isRepositoryLink() && (strings.HasPrefix(node.TypeData, "child") || strings.HasSuffix(node.Name, "/")) {
			kind = "dir"
		}
		name := scopedTreePath(path, strings.TrimSuffix(node.Name, "/"))
		if !validRepositoryPath(name) || !isDirectChild(path, name) {
			continue
		}
		entries = append(entries, treeEntryResponse{Path: name, Kind: kind})
	}
	if revision == "" {
		revision = "HEAD"
	}
	response := treeResponse{Entries: entries, Revision: revision, VerifiedRevision: verifiedRevision}
	// This browser marker is only a measurement label. It never changes
	// authorization, the read, the cache policy, or the response format.
	countOverview := r.Method == http.MethodGet && path == "" &&
		r.Header.Get("X-SourceLab-Web-Overview") == "1" && s.overviewTraffic.Recording(target.repoID)
	if err := httpjson.WriteJSONResult(w, http.StatusOK, response); err == nil && countOverview && r.Context().Err() == nil {
		s.overviewTraffic.Record(target.repoID, time.Now())
	}
}

// An exact immutable pin needs no workspace tip refresh. Try the local
// cache first and, after an incomplete or missing local dump, read only that
// revision from the remote using the transport identity of this caller.
// Prefixes and current tips still use the existing workspace synchronization.
func (s *Server) readBrowseTree(ctx context.Context, workspace, callerID, revision string, args []string) ([]loreEvent, error) {
	if s.remote != "" && fullMergeHash(revision, 64) {
		events, err := s.runLoreLimited(ctx, workspace, callerID, true, args...)
		if err == nil && verifiedDumpPin(events, revision) {
			return events, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		events, err = s.runLoreLimited(ctx, workspace, callerID, false, append([]string{"--remote", "--cache"}, args...)...)
		if err != nil {
			return nil, err
		}
		if !verifiedDumpPin(events, revision) {
			return nil, errors.New("could not verify the requested native tree revision")
		}
		return events, nil
	}
	s.syncForBrowse(ctx, workspace, callerID)
	events, err := s.runLoreLimited(ctx, workspace, callerID, true, args...)
	if err != nil && revision != "" && s.remote != "" {
		return s.runLoreLimited(ctx, workspace, callerID, false, args...)
	}
	return events, err
}

func verifiedBrowseTreeRevision(events []loreEvent, revision string) string {
	verified := ""
	for _, event := range events {
		if event.TagName != "repositoryDumpBegin" {
			continue
		}
		var dump struct{ Revision string }
		if json.Unmarshal(event.Data, &dump) == nil && fullMergeHash(dump.Revision, 64) &&
			(revision == "" || strings.HasPrefix(strings.ToLower(dump.Revision), strings.ToLower(revision))) {
			verified = strings.ToLower(dump.Revision)
		}
	}
	return verified
}

// A dump scoped to dir/subdir can emit paths relative to dir (beginning
// with subdir/) rather than rooted in the repository. Normalize that stock
// output, but preserve rooted paths before validating immediate children.
func scopedTreePath(parent, name string) string {
	if parent == "" || name == parent || strings.HasPrefix(name, parent+"/") {
		return name
	}
	if i := strings.LastIndexByte(parent, '/'); i >= 0 {
		base := parent[i+1:]
		if name == base || strings.HasPrefix(name, base+"/") {
			return parent[:i+1] + name
		}
	}
	return name
}

// isDirectChild reports whether a dumped node name is an immediate child of the
// requested directory. Lore's dump is recursive and emits full repository
// paths, so browsing a directory must hide deeper descendants to keep the
// listing scoped to one level.
func isDirectChild(parent, name string) bool {
	if parent == "" {
		return !strings.Contains(name, "/")
	}
	prefix := parent + "/"
	if !strings.HasPrefix(name, prefix) {
		return false
	}
	return !strings.Contains(strings.TrimPrefix(name, prefix), "/")
}

// resolveRevision returns an immutable revision hash for a file read. A valid
// explicit revision is used as-is; otherwise the latest revision visible to the
// caller is resolved through history so the response can carry a permalink that
// stays valid after later pushes. An empty result means no revision could be
// resolved, in which case Lore reads the local working state.
func (s *Server) resolveRevision(ctx context.Context, workspace, callerID, requested string) string {
	if isRevisionHash(requested) {
		return requested
	}
	events, err := s.historyEvents(ctx, workspace, callerID, 1)
	if err != nil {
		return ""
	}
	for _, event := range events {
		if event.TagName != "revisionHistoryEntry" {
			continue
		}
		var entry loreHistoryEntry
		if err := json.Unmarshal(event.Data, &entry); err == nil && entry.Revision != "" {
			return entry.Revision
		}
	}
	return ""
}

type browseFileTarget struct {
	repo                      *repository
	workspace, callerID, path string
}

// authorizeBrowseFile shares the existing repository and path checks between
// file metadata, content inspection, and raw transfer.
func (s *Server) authorizeBrowseFile(w http.ResponseWriter, r *http.Request) (browseFileTarget, bool) {
	// Visibility and permissions can change even when the requested revision
	// is immutable. Always check the current request, not a cached response.
	w.Header().Set("Cache-Control", "private, no-store")
	callerID, ok := s.caller(w, r, false)
	if !ok {
		return browseFileTarget{}, false
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return browseFileTarget{}, false
	}
	if !s.requireLore(w, r) {
		return browseFileTarget{}, false
	}
	repo, err := s.repositoryForView(r.Context(), repoID, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return browseFileTarget{}, false
	}
	workspace, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "invalid repository storage path")
		return browseFileTarget{}, false
	}

	filePath := r.URL.Query().Get("path")
	if !validRepositoryPath(filePath) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid file path")
		return browseFileTarget{}, false
	}
	return browseFileTarget{repo: repo, workspace: workspace, callerID: callerID, path: filePath}, true
}

// prepareFileRead stages file content for the caller to consume and clean up.
func (s *Server) prepareFileRead(w http.ResponseWriter, r *http.Request, target browseFileTarget, preview string) (temp *loreFileRead, revision string, ok bool) {
	ctx := r.Context()
	if preview != "" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if !fullMergeHash(r.URL.Query().Get("revision"), 64) {
			fail(w, r, http.StatusUnprocessableEntity, "image previews require an exact revision")
			return nil, "", false
		}
		if !supportedRawImagePreview(target.path, preview) {
			fail(w, r, http.StatusUnsupportedMediaType, "unsupported image preview format")
			return nil, "", false
		}
	}
	if preview != "" {
		// The request is already pinned. Do not sync the working tree (or
		// hydrate the file) before checking native tracked size.
		revision = r.URL.Query().Get("revision")
		size, err := s.pinnedOwnTreeFileSize(ctx, target.workspace, target.callerID, target.repo, target.path, revision)
		if err != nil {
			if ctx.Err() != nil {
				fail(w, r, http.StatusServiceUnavailable, "pinned preview is temporarily unavailable")
				return nil, "", false
			}
			api := normalizeError(err)
			fail(w, r, api.status, api.message)
			return nil, "", false
		}
		if size > rawPreviewByteLimit(target.path, preview) {
			fail(w, r, http.StatusRequestEntityTooLarge, "image exceeds the preview render limit")
			return nil, "", false
		}
	} else {
		s.syncForBrowse(r.Context(), target.workspace, target.callerID)
		revision = s.resolveRevision(r.Context(), target.workspace, target.callerID, r.URL.Query().Get("revision"))
	}
	temp, err := s.fetchFileTemp(ctx, target.workspace, target.callerID, target.path, revision)
	if err != nil {
		api := loreFailure(err)
		fail(w, r, api.status, api.message)
		return nil, "", false
	}
	return temp, revision, true
}

func (s *Server) getFile(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("code_branch") {
		user, repo, ok := s.workbenchRepo(w, r)
		if !ok {
			return
		}
		v, ok := s.publicCodeHTTP(w, r, user, repo)
		if !ok {
			return
		}
		s.servePublicFile(w, r, user, v)
		return
	}
	target, ok := s.authorizeBrowseFile(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("view") == "asset-metadata" && s.serveAssetMetadata(w, r, target) {
		return
	}
	temp, revision, ok := s.prepareFileRead(w, r, target, "")
	if !ok {
		return
	}
	filePath := target.path
	defer temp.cleanup()

	preview, size, truncated, err := readFilePreview(temp.path)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not read file content")
		return
	}
	writeJSON(w, http.StatusOK, formatBrowseFile(preview, size, truncated, filePath, revision))
}

func formatBrowseFile(preview []byte, size int64, truncated bool, filePath, revision string) fileResponse {
	isBinary := bytes.IndexByte(preview, 0) >= 0
	if truncated && !isBinary {
		preview = trimPartialRune(preview)
	}
	display := string(preview)
	switch {
	case isBinary:
		display = "[binary file]"
	case truncated:
		display = display + "\n... [truncated at 1 MiB]"
	}
	return fileResponse{
		Content:   display,
		IsBinary:  isBinary,
		Path:      filePath,
		Revision:  revision,
		Size:      size,
		Truncated: truncated,
		MIME:      fileMIME(filePath, isBinary),
	}
}

func (s *Server) getRawFile(w http.ResponseWriter, r *http.Request) {
	preview := r.URL.Query().Get("preview")
	if preview != "raster" && preview != "image" && preview != "markdown" {
		preview = ""
	}
	if preview != "" {
		surface := previewplugins.RasterFile
		if preview == "raster" {
			surface = previewplugins.RasterComparison
		}
		if !s.requirePreviewPlugin(w, r, surface) {
			return
		}
		select {
		case rasterPreviewSlots <- struct{}{}:
			defer func() { <-rasterPreviewSlots }()
		default:
			fail(w, r, http.StatusServiceUnavailable, "image previews are busy; retry shortly")
			return
		}
	}
	if r.URL.Query().Has("code_branch") {
		user, repo, ok := s.workbenchRepo(w, r)
		if !ok {
			return
		}
		v, ok := s.publicCodeHTTP(w, r, user, repo)
		if !ok {
			return
		}
		s.servePublicRaw(w, r, user, v, preview)
		return
	}
	target, ok := s.authorizeBrowseFile(w, r)
	if !ok {
		return
	}
	temp, _, ok := s.prepareFileRead(w, r, target, preview)
	if !ok {
		return
	}
	defer temp.cleanup()
	filePath := target.path

	file, err := os.Open(temp.path)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not read file content")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not read file content")
		return
	}

	serveBrowseRaw(w, r, file, filePath, preview, info.Size())
}

func serveBrowseRaw(w http.ResponseWriter, r *http.Request, file io.ReadSeeker, filePath, preview string, size int64) {
	if preview != "" {
		media := imageContentTypes[strings.ToLower(path.Ext(filePath))]
		if size > rawPreviewByteLimit(filePath, preview) {
			fail(w, r, http.StatusRequestEntityTooLarge, "image exceeds the preview render limit")
			return
		}
		if preview == "markdown" && strings.EqualFold(path.Ext(filePath), ".svg") {
			if !passiveMarkdownSVG(file) {
				fail(w, r, http.StatusUnsupportedMediaType, "unsupported SVG preview content")
				return
			}
			media = "image/svg+xml"
		} else if comparisonRasterMIME(filePath) != "" {
			switch rasterPreviewStatus(file, media, size) {
			case http.StatusRequestEntityTooLarge:
				fail(w, r, http.StatusRequestEntityTooLarge, "image exceeds the comparison render limit")
				return
			case http.StatusUnsupportedMediaType:
				fail(w, r, http.StatusUnsupportedMediaType, "invalid or unsupported image")
				return
			}
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			fail(w, r, http.StatusInternalServerError, "could not read preview image")
			return
		}
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		if preview == "markdown" {
			w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		}
		w.Header().Set("Content-Type", media)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = io.Copy(w, file)
		}
		return
	}

	prefix := make([]byte, 8192)
	n, readErr := file.Read(prefix)
	if readErr != nil && readErr != io.EOF {
		fail(w, r, http.StatusInternalServerError, "could not read file content")
		return
	}
	prefix = prefix[:n]
	isBinary := bytes.IndexByte(prefix, 0) >= 0
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		fail(w, r, http.StatusInternalServerError, "could not read file content")
		return
	}

	contentType := rawContentType(filePath, isBinary)
	disposition := rawDisposition(filePath, isBinary, r.URL.Query().Get("download") == "1")
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	if disposition != "" {
		w.Header().Set("Content-Disposition", disposition)
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	// Stream the file straight from disk; large downloads are never loaded into
	// memory in full.
	_, _ = io.Copy(w, file)
}

// loreFileRead owns one private request directory, including native
// sidecars created while writing. It survives a successful handoff until the
// caller finishes consuming the file.
type loreFileRead struct {
	root string
	path string
}

func (f *loreFileRead) cleanup() { _ = os.RemoveAll(f.root) }

// fetchFileTemp streams the requested file revision directly to disk. Only
// the returned request owns this directory; an aborted Lore command can leave
// a .~loretemp sidecar that must be removed together with its output.
func (s *Server) fetchFileTemp(ctx context.Context, workspace, callerID, filePath, revision string) (*loreFileRead, error) {
	root, err := os.MkdirTemp(workspace, ".sourcelab-file-*")
	if err != nil {
		return nil, err
	}
	temp := &loreFileRead{root: root, path: filepath.Join(root, "local")}
	args := []string{"file", "write", "--path", filePath, "--output", temp.path}
	if revision != "" {
		args = append(args, "--revision", revision)
	}
	_, err = s.runLore(ctx, workspace, true, args...)
	if err != nil && ctx.Err() == nil && revision != "" && s.remote != "" {
		// Don't let a partial local write collide with the native fallback.
		temp.path = filepath.Join(root, "remote")
		args[5] = temp.path
		_, err = s.runLoreLimited(ctx, workspace, callerID, false, args...)
	}
	if err != nil {
		temp.cleanup()
		return nil, err
	}
	return temp, nil
}

// readFilePreview reads at most maxFilePreviewBytes from name and reports the
// full file size from stat, so arbitrarily large files are never fully read into
// memory for the JSON view.
func readFilePreview(name string) (preview []byte, size int64, truncated bool, err error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, 0, false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, 0, false, err
	}
	size = info.Size()
	data, err := io.ReadAll(io.LimitReader(file, int64(maxFilePreviewBytes)+1))
	if err != nil {
		return nil, 0, false, err
	}
	if int64(len(data)) > int64(maxFilePreviewBytes) {
		return data[:maxFilePreviewBytes], size, true, nil
	}
	return data, size, false, nil
}

// trimPartialRune drops an incomplete trailing UTF-8 sequence introduced by the
// preview byte limit so the editor receives valid text.
func trimPartialRune(data []byte) []byte {
	for i := 0; i < utf8.UTFMax-1 && len(data) > 0 && !utf8.Valid(data); i++ {
		data = data[:len(data)-1]
	}
	return data
}

// imageContentTypes is deliberately limited to raster formats that browsers
// render as images. SVG is excluded because it can carry active content.
var imageContentTypes = map[string]string{
	".avif": "image/avif",
	".bmp":  "image/bmp",
	".gif":  "image/gif",
	".ico":  "image/x-icon",
	".jpeg": "image/jpeg",
	".jpg":  "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
}

func isImagePath(filePath string) bool {
	_, ok := imageContentTypes[strings.ToLower(path.Ext(filePath))]
	return ok
}

// fileMIME reports the safe MIME type for the JSON file view. Text is always
// text/plain so untrusted content cannot be interpreted as markup.
func fileMIME(filePath string, isBinary bool) string {
	if isBinary {
		if contentType, ok := imageContentTypes[strings.ToLower(path.Ext(filePath))]; ok {
			return contentType
		}
		return "application/octet-stream"
	}
	return "text/plain; charset=utf-8"
}

// rawContentType picks a safe Content-Type for a raw response. Supported raster
// images keep their image type for previews; text is served as text/plain so a
// malicious HTML or SVG payload cannot execute; everything else is an opaque
// byte stream.
func rawContentType(filePath string, isBinary bool) string {
	if contentType, ok := imageContentTypes[strings.ToLower(path.Ext(filePath))]; ok {
		return contentType
	}
	if !isBinary {
		return "text/plain; charset=utf-8"
	}
	return "application/octet-stream"
}

// rawDisposition builds a safe Content-Disposition value. Text and previewable
// images are inline; explicit downloads and non-previewable binaries are
// attachments. The filename is reduced to a clean base name so header injection
// and path traversal cannot reach the client.
func rawDisposition(filePath string, isBinary, download bool) string {
	name := path.Base(strings.ReplaceAll(filePath, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	disposition := "inline"
	if download || (isBinary && !isImagePath(filePath)) {
		disposition = "attachment"
	}
	formatted := mime.FormatMediaType(disposition, map[string]string{"filename": name})
	if formatted == "" {
		return disposition
	}
	return formatted
}

func (s *Server) getHistory(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("code_branch") {
		user, repo, ok := s.workbenchRepo(w, r)
		if !ok {
			return
		}
		v, ok := s.publicCodeHTTP(w, r, user, repo)
		if !ok {
			return
		}
		limit, ok := browseHistoryLimit(w, r)
		if !ok {
			return
		}
		s.servePublicHistory(w, r, user, v, limit, strconv.Itoa(limit))
		return
	}
	target, ok := s.resolveBrowseWorkspace(w, r)
	if !ok {
		return
	}
	s.syncForBrowse(r.Context(), target.workspace, target.callerID)

	limit, ok := browseHistoryLimit(w, r)
	if !ok {
		return
	}
	revision := r.URL.Query().Get("revision")
	if !validWorkbenchRevision(revision) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid revision")
		return
	}
	var (
		events []loreEvent
		err    error
	)
	if revision == "" {
		events, err = s.historyEvents(r.Context(), target.workspace, target.callerID, limit)
	} else {
		args := []string{"history", strconv.Itoa(limit), "--revision", revision}
		events, err = s.runLoreLimited(r.Context(), target.workspace, target.callerID, true, args...)
		if err != nil && s.remote != "" {
			events, err = s.runLoreLimited(r.Context(), target.workspace, target.callerID, false, args...)
		}
	}
	if err != nil {
		api := loreFailure(err)
		fail(w, r, api.status, api.message)
		return
	}

	writeJSON(w, http.StatusOK, s.projectBrowseHistory(r.Context(), events, limit))
}
func browseHistoryLimit(w http.ResponseWriter, r *http.Request) (int, bool) {
	limit := 50
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, parseErr := strconv.Atoi(value)
		if parseErr != nil || parsed < 1 {
			fail(w, r, http.StatusUnprocessableEntity, "invalid history limit")
			return 0, false
		}
		limit = parsed
	}
	if limit > 200 {
		limit = 200
	}

	return limit, true
}

func (s *Server) projectBrowseHistory(ctx context.Context, events []loreEvent, limit int) historyResponse {
	entries := make([]historyEntryResponse, 0)
	total := 0
	for _, event := range events {
		switch event.TagName {
		case "revisionHistoryEntry":
			var entry loreHistoryEntry
			if err := json.Unmarshal(event.Data, &entry); err != nil || entry.Revision == "" {
				continue
			}
			if total == 0 {
				total = int(entry.RevisionNumber)
			}
			entries = append(entries, historyEntryResponse{
				Revision: entry.Revision,
				Summary:  "No message",
			})
		case "metadata":
			var metadata loreMetadata
			if err := json.Unmarshal(event.Data, &metadata); err != nil || len(entries) == 0 {
				continue
			}
			row := &entries[len(entries)-1]
			switch metadata.Key {
			case "message":
				var summary string
				if json.Unmarshal(metadata.Value.Data, &summary) == nil {
					row.Summary = summary
				}
			case "timestamp":
				var millis int64
				if json.Unmarshal(metadata.Value.Data, &millis) == nil && millis > 0 && millis < 253402300800000 {
					row.CommittedAt = time.UnixMilli(millis).UTC().Format(time.RFC3339)
				}
			case "created-by":
				var author string
				if json.Unmarshal(metadata.Value.Data, &author) == nil && isUUID(author) {
					row.authorID = author
				}
			}
		}
	}
	s.attachHistoryAuthors(ctx, entries)
	return historyResponse{
		Entries: entries,
		HasMore: len(entries) >= limit,
		Total:   total,
	}
}

// historyEvents lists revisions, tolerating the sparse local workspaces Lore
// creates: older revision state fragments may not be cached, so a local read
// can fail part-way through the chain. Retry through the managed remote, then
// fall back to the latest revision so callers still learn the revision number.
func (s *Server) historyEvents(ctx context.Context, workspace, callerID string, limit int) ([]loreEvent, error) {
	events, err := s.runLore(ctx, workspace, true, "history", strconv.Itoa(limit))
	if err == nil {
		return events, nil
	}
	if s.remote != "" {
		args := []string{"history", strconv.Itoa(limit)}
		if token, tokenErr := s.accessToken(ctx, callerID); tokenErr == nil && token != "" {
			args = append([]string{"--access-token", token}, args...)
		}
		if remoteEvents, remoteErr := s.runLore(ctx, workspace, false, args...); remoteErr == nil {
			return remoteEvents, nil
		}
	}
	if latest, latestErr := s.runLore(ctx, workspace, true, "history", "1"); latestErr == nil {
		return latest, nil
	}
	return nil, err
}

func (s *Server) getReadme(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("code_branch") {
		user, repo, ok := s.workbenchRepo(w, r)
		if !ok {
			return
		}
		v, ok := s.publicCodeHTTP(w, r, user, repo)
		if !ok {
			return
		}
		s.servePublicReadme(w, r, user, v)
		return
	}
	target, ok := s.resolveBrowseWorkspace(w, r)
	if !ok {
		return
	}
	directory := r.URL.Query().Get("path")
	if directory != "" && (!validRepositoryPath(directory) || strings.ContainsRune(directory, 0)) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository path")
		return
	}
	revision := r.URL.Query().Get("revision")
	if !validWorkbenchRevision(revision) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid revision")
		return
	}
	// An exact README already has a revision. The file reader tries the
	// workspace first and fetches from Lore only if those bytes are absent.
	if !fullMergeHash(revision, 64) {
		s.syncForBrowse(r.Context(), target.workspace, target.callerID)
	}
	revision = s.resolveRevision(r.Context(), target.workspace, target.callerID, revision)
	for _, name := range readmeNames {
		candidate := path.Join(directory, name)
		temp, fileErr := s.fetchFileTemp(r.Context(), target.workspace, target.callerID, candidate, revision)
		if fileErr != nil {
			continue
		}
		content, _, _, readErr := readFilePreview(temp.path)
		temp.cleanup()
		if readErr != nil {
			continue
		}
		if len(content) == 0 || bytes.Contains(content, []byte{0}) {
			continue
		}
		writeJSON(w, http.StatusOK, readmeResponse{Content: string(content), Path: candidate, Revision: revision})
		return
	}
	fail(w, r, http.StatusNotFound, "README not found")
}

func (s *Server) commitFiles(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	if !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	if !s.requireLore(w, r) {
		return
	}
	repo, err := s.repositoryForView(r.Context(), repoID, callerID)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if repo.Archived {
		fail(w, r, http.StatusConflict, "repository is archived; unarchive it to accept changes")
		return
	}

	allowed, err := s.hasRepositoryPermission(r.Context(), repo, callerID, permPushRepository)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "insufficient permissions to push")
		return
	}

	var body commitRequest
	if err := decodeJSON(r, &body); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(body.Message) == "" {
		fail(w, r, http.StatusUnprocessableEntity, "commit message is required")
		return
	}
	for _, file := range body.Files {
		if !validRepositoryPath(file) || strings.IndexByte(file, 0) >= 0 || len(file) >= maxWebStagePathBytes {
			fail(w, r, http.StatusUnprocessableEntity, "invalid file path: "+file)
			return
		}
	}
	workspace, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "invalid repository storage path")
		return
	}

	if err := s.stageWebCommitPaths(r.Context(), workspace, body.Files); err != nil {
		api := loreFailure(err)
		fail(w, r, api.status, "stage failed: "+api.message)
		return
	}
	events, err := s.runLore(r.Context(), workspace, true, "commit", body.Message)
	if err != nil {
		api := loreFailure(err)
		fail(w, r, api.status, "commit failed: "+api.message)
		return
	}

	revision := ""
	for _, event := range events {
		if event.TagName != "revisionCommitRevision" {
			continue
		}
		var commit loreCommitRevision
		if err := json.Unmarshal(event.Data, &commit); err == nil {
			revision = commit.Revision
		}
	}
	if err := s.pushToRemote(r.Context(), workspace, callerID); err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, "commit recorded locally but push failed: "+api.message)
		return
	}
	if len(revision) == 64 && isRevisionHash(revision) && strings.Trim(revision, "0") != "" {
		if err := workfeed.RecordRevision(r.Context(), s.orm, repo.ID, callerID, revision, body.Message); err != nil {
			// The commit already exists in Lore. Failing the HTTP operation at
			// this point would invite a retry of an already published revision.
			log.Print("sourcelab: unable to record a web revision in work activity")
		}
	}
	writeJSON(w, http.StatusOK, commitResponse{Revision: revision, Message: body.Message})
}
