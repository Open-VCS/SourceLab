package repoapi

import (
	"net/http"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/plugincatalog"
	"github.com/Open-VCS/VersionLab/internal/previewplugins"
)

const PreviewPluginsPath = "/api/v1/preview-plugins"

type previewPluginAvailability struct {
	ID          previewplugins.ID `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Enabled     bool              `json:"enabled"`
}

func (s *Server) getPreviewPlugins(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	descriptors := previewplugins.All()
	plugins := make([]previewPluginAvailability, 0, len(descriptors))
	for _, d := range descriptors {
		plugins = append(plugins, previewPluginAvailability{
			ID: d.ID, Name: d.Name, Description: d.Description,
			Enabled: instanceconfig.PreviewPluginEnabled(s.configuration, d.ID),
		})
	}
	aliases := []string{}
	if s.orm != nil {
		// If the catalog is temporarily unavailable, custom file previews
		// fail closed without changing the shipping preview configuration.
		if enabled, err := plugincatalog.New(s.orm).MarkdownExtensions(r.Context()); err == nil {
			aliases = enabled
		}
	}
	writeJSON(w, http.StatusOK, struct {
		Plugins            []previewPluginAvailability `json:"plugins"`
		MarkdownExtensions []string                    `json:"markdown_extensions"`
	}{plugins, aliases})
}

// Read the effective runtime value before allocating a native preview slot or
// opening repository storage. This gate does not authorize repository access.
func (s *Server) requirePreviewPlugin(w http.ResponseWriter, r *http.Request, surface previewplugins.Surface) bool {
	w.Header().Set("Cache-Control", "private, no-store")
	if !instanceconfig.PreviewPluginEnabled(s.configuration, previewplugins.ForSurface(surface)) {
		fail(w, r, http.StatusNotFound, "preview plugin is disabled")
		return false
	}
	return true
}
