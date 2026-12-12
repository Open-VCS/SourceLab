package repoapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/previewplugins"
)

const maxMediaPreviewBytes = 32 << 20

var mediaPreviewSlots = make(chan struct{}, 2)

func mediaPreviewMIME(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".wav":
		return "audio/wave"
	case ".webm":
		return "video/webm"
	default:
		return ""
	}
}

// The fixed MIME comes from an allowlist and must agree with the native
// bytes, not the filename or a user-controlled Content-Type.
func mediaHeaderMatches(prefix []byte, media string) bool {
	if media == "" || http.DetectContentType(prefix) != media {
		return false
	}
	if media != "video/webm" {
		return true
	}
	// The MIME sniff recognizes any EBML header, including Matroska files.
	// Verify the finite EBML header's DocType before naming it WebM.
	size, n := ebmlPreviewSize(prefix[4:])
	if n == 0 || size > uint64(len(prefix)-4-n) {
		return false
	}
	fields := prefix[4+n : 4+n+int(size)]
	for len(fields) >= 2 {
		idBytes := 1
		for mask := byte(0x80); mask != 0 && fields[0]&mask == 0; mask >>= 1 {
			idBytes++
		}
		if idBytes > 4 || idBytes >= len(fields) {
			return false
		}
		fieldSize, n := ebmlPreviewSize(fields[idBytes:])
		if n == 0 || fieldSize > uint64(len(fields)-idBytes-n) {
			return false
		}
		end := idBytes + n + int(fieldSize)
		if idBytes == 2 && fields[0] == 0x42 && fields[1] == 0x82 {
			return string(fields[idBytes+n:end]) == "webm"
		}
		fields = fields[end:]
	}
	return false
}

// EBML encodes a length in 1 to 8 bytes, using the leading set bit to
// indicate width. All value bits set denotes unknown size and is rejected.
func ebmlPreviewSize(data []byte) (uint64, int) {
	if len(data) == 0 {
		return 0, 0
	}
	width := 1
	for mask := byte(0x80); mask != 0; mask >>= 1 {
		if data[0]&mask != 0 {
			if width > len(data) {
				return 0, 0
			}
			value := uint64(data[0] & (mask - 1))
			for _, b := range data[1:width] {
				value = value<<8 | uint64(b)
			}
			if value == (uint64(1)<<(7*width))-1 {
				return 0, 0
			}
			return value, width
		}
		width++
	}
	return 0, 0
}

func (s *Server) getMediaPreview(w http.ResponseWriter, r *http.Request) {
	if !s.requirePreviewPlugin(w, r, previewplugins.MediaPlayback) {
		return
	}
	callerID, ok := s.caller(w, r, false)
	if !ok {
		return
	}
	repoID := r.PathValue("repo_id")
	name, revision := r.URL.Query().Get("path"), r.URL.Query().Get("revision")
	if !isUUID(repoID) || !validRepositoryPath(name) || strings.Count(name, "/") >= maxPinnedPreviewDepth || !fullMergeHash(revision, 64) {
		fail(w, r, http.StatusUnprocessableEntity, "media previews require an exact repository revision and file path")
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
	media := mediaPreviewMIME(name)
	if media == "" {
		fail(w, r, http.StatusUnsupportedMediaType, "unsupported media preview format")
		return
	}
	// Browsers use single byte ranges for these previews. Do not let a request
	// amplify bounded file reads by asking for multipart ranges.
	ranges := r.Header.Values("Range")
	if len(ranges) > 1 || (len(ranges) == 1 && strings.Contains(ranges[0], ",")) {
		fail(w, r, http.StatusRequestedRangeNotSatisfiable, "only one byte range is supported")
		return
	}
	select {
	case mediaPreviewSlots <- struct{}{}:
		defer func() { <-mediaPreviewSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		fail(w, r, http.StatusServiceUnavailable, "media previews are busy; try again")
		return
	}
	workspace, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "invalid repository storage path")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	size, err := s.pinnedOwnTreeFileSize(ctx, workspace, callerID, repo, name, revision)
	if err != nil {
		failMediaPreview(w, r, err)
		return
	}
	if size > maxMediaPreviewBytes {
		fail(w, r, http.StatusRequestEntityTooLarge, "media preview exceeds 32 MiB")
		return
	}
	temp, err := s.fetchFileTemp(ctx, workspace, callerID, name, revision)
	if err != nil {
		failMediaPreview(w, r, err)
		return
	}
	defer temp.cleanup()
	file, err := os.Open(temp.path)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not read pinned media")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		fail(w, r, http.StatusInternalServerError, "unable to verify pinned media size")
		return
	}
	var prefix [512]byte
	n, err := file.ReadAt(prefix[:], 0)
	if (err != nil && err != io.EOF) || !mediaHeaderMatches(prefix[:n], media) {
		fail(w, r, http.StatusUnsupportedMediaType, "pinned bytes do not match the preview format")
		return
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	if r.Context().Err() != nil {
		return
	}
	controller := http.NewResponseController(w)
	if controller.SetWriteDeadline(time.Now().Add(30*time.Second)) == nil {
		defer func() { _ = controller.SetWriteDeadline(time.Time{}) }()
	}
	http.ServeContent(w, r, path.Base(name), time.Time{}, file)
}

func failMediaPreview(w http.ResponseWriter, r *http.Request, err error) {
	var api *apiError
	switch {
	case errors.As(err, &api):
		fail(w, r, api.status, api.message)
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		fail(w, r, http.StatusServiceUnavailable, "pinned media is temporarily unavailable")
	default:
		fail(w, r, http.StatusNotFound, "pinned media could not be read")
	}
}
