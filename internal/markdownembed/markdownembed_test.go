package markdownembed

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func TestRoutesEnforceLivePolicyAndProviderBoundaries(t *testing.T) {
	m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	Register(mux, m)
	request := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("policy response must be uncached: %s: %d %v", path, w.Code, w.Header())
		}
		return w
	}
	set := func(key string, value string) {
		t.Helper()
		if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{key: json.RawMessage(value)}); err != nil {
			t.Fatal(err)
		}
	}
	policy := func(expect instanceconfig.MarkdownEmbedProviders) {
		t.Helper()
		w := request("/api/v1/markdown-embeds")
		var actual instanceconfig.MarkdownEmbedProviders
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &actual) != nil || actual != expect {
			t.Fatalf("policy request = %d, %s, want %+v", w.Code, w.Body.String(), expect)
		}
	}
	youtube := "/api/v1/markdown-embeds/youtube/video/jNQXAC9IVRw"
	figma := "/api/v1/markdown-embeds/figma/design/nrPSsILSYjesyc5UHjYYa4"
	check := func(path, location, referrer string) {
		t.Helper()
		w := request(path)
		wantStatus := http.StatusTemporaryRedirect
		if location == "" {
			wantStatus = http.StatusNotFound
		}
		if w.Code != wantStatus || w.Header().Get("Location") != location || w.Header().Get("Referrer-Policy") != referrer {
			t.Fatalf("%s: got %d %v; wanted %d %s (%s)", path, w.Code, w.Header(), wantStatus, location, referrer)
		}
		if location != "" && w.Body.Len() != 0 {
			t.Fatalf("unexpected response body for %s", path)
		}
	}
	policy(instanceconfig.MarkdownEmbedProviders{})
	check(youtube, "", "")
	check(figma, "", "")
	set(instanceconfig.MarkdownYouTubeEnabledKey, "true")
	set(instanceconfig.MarkdownFigmaEnabledKey, "true")
	policy(instanceconfig.MarkdownEmbedProviders{})
	set(instanceconfig.MarkdownEmbedsEnabledKey, "true")
	policy(instanceconfig.MarkdownEmbedProviders{YouTube: true, Figma: true})
	check(youtube, youtubeOrigin+"/embed/jNQXAC9IVRw", "strict-origin")
	check(figma, figmaOrigin+"/design/nrPSsILSYjesyc5UHjYYa4?embed-host=versionlab", "no-referrer")
	for _, bad := range []string{
		youtube + "?redirect=https%3A%2F%2Fnot-allowed.example",
		"/api/v1/markdown-embeds/youtube/invalid/jNQXAC9IVRw",
		"/api/v1/markdown-embeds/youtube/video/jNQXAC9IVRw%2Fsecret",
		"/api/v1/markdown-embeds/other/video/jNQXAC9IVRw",
		strings.Replace(figma, "/design/", "/make/", 1),
	} {
		check(bad, "", "")
	}
	set(instanceconfig.MarkdownYouTubeEnabledKey, "false")
	policy(instanceconfig.MarkdownEmbedProviders{Figma: true})
	check(youtube, "", "")
	check(figma, figmaOrigin+"/design/nrPSsILSYjesyc5UHjYYa4?embed-host=versionlab", "no-referrer")
	set(instanceconfig.MarkdownFigmaEnabledKey, "false")
	policy(instanceconfig.MarkdownEmbedProviders{})
	check(figma, "", "")
}
