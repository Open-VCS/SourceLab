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

	"github.com/Open-VCS/SourceLab/internal/previewplugins"
)

const maxGLBPreviewBytes = 8 << 20

var glbPreviewSlots = make(chan struct{}, 2)

func (s *Server) getGLBPreview(w http.ResponseWriter, r *http.Request) {
	if !s.requirePreviewPlugin(w, r, previewplugins.GLBGeometry) {
		return
	}
	caller, ok := s.caller(w, r, false)
	if !ok {
		return
	}
	id, name, revision := r.PathValue("repo_id"), r.URL.Query().Get("path"), r.URL.Query().Get("revision")
	if !isUUID(id) || !validRepositoryPath(name) || !fullMergeHash(revision, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "3D previews require an exact repository revision and file path")
		return
	}
	if !s.requireLore(w, r) {
		return
	}
	repo, err := s.repositoryForView(r.Context(), id, caller)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !strings.EqualFold(path.Ext(name), ".glb") {
		fail(w, r, http.StatusUnsupportedMediaType, "only binary glTF models are supported")
		return
	}
	select {
	case glbPreviewSlots <- struct{}{}:
		defer func() { <-glbPreviewSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		fail(w, r, http.StatusServiceUnavailable, "3D previews are busy; try again")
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
	if size > maxGLBPreviewBytes {
		fail(w, r, http.StatusRequestEntityTooLarge, "3D preview exceeds 8 MiB")
		return
	}
	temp, err := s.fetchFileTemp(ctx, workspace, caller, name, revision)
	if err != nil {
		failMediaPreview(w, r, err)
		return
	}
	defer temp.cleanup()
	f, err := os.Open(temp.path)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not read the pinned model")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		fail(w, r, http.StatusInternalServerError, "unable to verify pinned model size")
		return
	}
	var prefix [20]byte
	_, err = io.ReadFull(f, prefix[:])
	if err != nil || !glbEnvelope(prefix, size) {
		fail(w, r, http.StatusUnsupportedMediaType, "pinned file is not a supported GLB container")
		return
	}
	if r.Context().Err() != nil {
		return
	}
	w.Header().Set("Content-Type", "model/gltf-binary")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	controller := http.NewResponseController(w)
	if controller.SetWriteDeadline(time.Now().Add(30*time.Second)) == nil {
		defer func() { _ = controller.SetWriteDeadline(time.Time{}) }()
	}
	if r.Method == http.MethodHead {
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err == nil {
		_, _ = io.Copy(w, f)
	}
}

// Validate the identification and bounded JSON chunk header, not the scene.
// Complete admission and scene decoding happen only in the isolated frame.
func glbEnvelope(prefix [20]byte, size int64) bool {
	word := func(at int) uint32 { return binary.LittleEndian.Uint32(prefix[at:]) }
	jsonSize := int64(word(12))
	return size >= 32 && size <= maxGLBPreviewBytes && word(0) == 0x46546c67 &&
		word(4) == 2 && int64(word(8)) == size && jsonSize > 0 && jsonSize <= 256<<10 &&
		jsonSize%4 == 0 && jsonSize+28 < size && word(16) == 0x4e4f534a
}
