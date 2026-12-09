package repoapi

import (
	"context"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/previewplugins"
)

// Only the filename suggests a viewer. The contents and MIME are not
// inspected until a caller intentionally requests a preview or original.
type assetMetadataResponse struct {
	View          string            `json:"view"`
	Path          string            `json:"path"`
	Revision      string            `json:"revision"`
	Size          int64             `json:"size"`
	PreviewPlugin previewplugins.ID `json:"preview_plugin"`
}

func assetCandidatePlugin(name string) previewplugins.ID {
	switch {
	case isImagePath(name):
		return previewplugins.Raster
	case strings.EqualFold(path.Ext(name), ".glb"):
		return previewplugins.GLB
	case mediaPreviewMIME(name) != "":
		return previewplugins.Media
	case unrealPackageExtension(name):
		return previewplugins.Unreal
	default:
		return ""
	}
}

// serveAssetMetadata handles the fast path for an authorized, exact pin. Our
// existing scoped Lore tree verification proves the size, repo identity, full
// revision, and every ancestor without syncing or writing a file. Linked,
// unsupported, or otherwise unverified files use the original content path.
func (s *Server) serveAssetMetadata(w http.ResponseWriter, r *http.Request, target browseFileTarget) bool {
	pin := r.URL.Query().Get("revision")
	plugin := assetCandidatePlugin(target.path)
	if plugin == "" || !fullMergeHash(pin, 64) {
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	size, err := s.pinnedOwnTreeFileSize(ctx, target.workspace, target.callerID, target.repo, target.path, pin)
	if err != nil {
		if r.Context().Err() != nil {
			return true
		}
		if ctx.Err() != nil {
			fail(w, r, http.StatusServiceUnavailable, "pinned file metadata is temporarily unavailable")
			return true
		}
		return false
	}
	writeJSON(w, http.StatusOK, assetMetadataResponse{
		View: "asset-metadata", Path: target.path, Revision: strings.ToLower(pin),
		Size: size, PreviewPlugin: plugin,
	})
	return true
}
