package repoapi

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/previewplugins"
)

const maxUnrealMetadataBytes = 4 << 20

var unrealMetadataSlots = make(chan struct{}, 2)

func unrealPackageExtension(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".uasset" || ext == ".umap"
}

// getUnrealMetadataPreview only hydrates a verified owned, exact Lore file.
// VersionLab does not deserialize the Unreal package; the browser isolates it
// with a bounded WebAssembly parser after the user opens the preview.
func (s *Server) getUnrealMetadataPreview(w http.ResponseWriter, r *http.Request) {
	if !s.requirePreviewPlugin(w, r, previewplugins.UnrealMetadata) {
		return
	}
	caller, ok := s.caller(w, r, false)
	if !ok {
		return
	}
	id, name, revision := r.PathValue("repo_id"), r.URL.Query().Get("path"), r.URL.Query().Get("revision")
	if !isUUID(id) || !validRepositoryPath(name) || !fullMergeHash(revision, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "Unreal preview requires an exact repository revision and file path")
		return
	}
	if !s.requireLore(w, r) {
		return
	}
	repo, err := s.repositoryForView(r.Context(), id, caller)
	if err != nil {
		e := normalizeError(err)
		fail(w, r, e.status, e.message)
		return
	}
	if !unrealPackageExtension(name) {
		fail(w, r, http.StatusUnsupportedMediaType, "only Unreal package files can be inspected")
		return
	}
	select {
	case unrealMetadataSlots <- struct{}{}:
		defer func() { <-unrealMetadataSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		fail(w, r, http.StatusServiceUnavailable, "Unreal previews are busy; try again")
		return
	}
	workspace, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "invalid repository storage path")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	size, err := s.pinnedOwnTreeFileSize(ctx, workspace, caller, repo, name, revision)
	if err != nil {
		failMediaPreview(w, r, err)
		return
	}
	if size > maxUnrealMetadataBytes {
		fail(w, r, http.StatusRequestEntityTooLarge, "Unreal metadata preview exceeds 4 MiB")
		return
	}
	if size < 4 {
		fail(w, r, http.StatusUnsupportedMediaType, "pinned file is not an Unreal editor package")
		return
	}
	tmp, err := s.fetchFileTemp(ctx, workspace, caller, name, revision)
	if err != nil {
		failMediaPreview(w, r, err)
		return
	}
	defer tmp.cleanup()
	f, err := os.Open(tmp.path)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not read pinned Unreal package")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		fail(w, r, http.StatusInternalServerError, "could not verify pinned Unreal package size")
		return
	}
	var prefix [4]byte
	if _, err := io.ReadFull(f, prefix[:]); err != nil || binary.LittleEndian.Uint32(prefix[:]) != 0x9e2a83c1 {
		fail(w, r, http.StatusUnsupportedMediaType, "pinned file is not an Unreal editor package")
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		fail(w, r, http.StatusInternalServerError, "could not read pinned Unreal package")
		return
	}
	if r.Context().Err() != nil {
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	controller := http.NewResponseController(w)
	if controller.SetWriteDeadline(time.Now().Add(30*time.Second)) == nil {
		defer func() { _ = controller.SetWriteDeadline(time.Time{}) }()
	}
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, f)
	}
}
