// Package markdownembed implements a fixed, opt-in set of external Markdown
// embeds. VersionLab never fetches or proxies provider content.
package markdownembed

import (
	"encoding/json"
	"net/http"
	"regexp"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

const (
	youtubeOrigin           = "https://www.youtube-nocookie.com"
	figmaOrigin             = "https://embed.figma.com"
	figmaInterstitialOrigin = "https://www.figma.com"
)

// FramePolicy narrows normal web pages to local previews and the fixed embed
// origins. The redirect route authorizes each new player against live settings.
// Figma may redirect through its official embed interstitial, then serve
// the requested shareable file on www.figma.com.
const FramePolicy = "frame-src 'self' " + youtubeOrigin + " " + figmaOrigin + " " + figmaInterstitialOrigin

var (
	youtubeID = regexp.MustCompile(`^[0-9A-Za-z_-]{11}$`)
	figmaID   = regexp.MustCompile(`^[0-9A-Za-z]{10,64}$`)
)

func providerURL(policy instanceconfig.MarkdownEmbedProviders, provider, kind, id string) string {
	if provider == "youtube" && policy.YouTube && kind == "video" && youtubeID.MatchString(id) {
		return youtubeOrigin + "/embed/" + id
	}
	if provider == "figma" && policy.Figma && figmaID.MatchString(id) {
		switch kind {
		case "design", "board", "proto":
			return figmaOrigin + "/" + kind + "/" + id + "?embed-host=versionlab"
		}
	}
	return ""
}

func Register(mux *http.ServeMux, manager *instanceconfig.Manager) {
	mux.HandleFunc("GET /api/v1/markdown-embeds", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(manager.MarkdownEmbedProviders())
	})
	mux.HandleFunc("GET /api/v1/markdown-embeds/{provider}/{kind}/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		target := providerURL(manager.MarkdownEmbedProviders(), r.PathValue("provider"), r.PathValue("kind"), r.PathValue("id"))
		if target == "" || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}

		// YouTube requires a Referer or equivalent identity signal. Share
		// no path/query, and send no Referer at all to the other provider.
		referrer := "no-referrer"
		if r.PathValue("provider") == "youtube" {
			referrer = "strict-origin"
		}
		w.Header().Set("Referrer-Policy", referrer)
		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
}
