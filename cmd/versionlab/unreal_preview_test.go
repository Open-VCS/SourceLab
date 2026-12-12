package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/lore"
)

func TestUnrealViewerWorkerAndModuleFollowLiveConfiguration(t *testing.T) {
	dir := t.TempDir()
	for _, asset := range []string{"unreal-metadata-worker.js", "unreal-metadata.wasm"} {
		if err := os.WriteFile(filepath.Join(dir, asset), []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{
		Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	app := routesWithState(lore.CLI{}, nil, dir, nil, m)
	for _, phase := range []struct {
		value string
		code  int
	}{{"false", 404}, {"true", 200}, {"false", 404}} {
		if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
			"preview_plugins.unreal": json.RawMessage(phase.value),
		}); err != nil {
			t.Fatal(err)
		}
		for asset, contentType := range map[string]string{
			"/unreal-metadata-worker.js": "text/javascript",
			"/unreal-metadata.wasm":      "application/wasm",
		} {
			response := httptest.NewRecorder()
			app.ServeHTTP(response, httptest.NewRequest(http.MethodGet, asset, nil))
			if response.Code != phase.code || response.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("%s configured %s: HTTP %d", asset, phase.value, response.Code)
			}
			if phase.code == 200 && (!strings.HasPrefix(response.Header().Get("Content-Type"), contentType) ||
				response.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" ||
				response.Header().Get("Content-Security-Policy") != "default-src 'none'; script-src 'wasm-unsafe-eval'; connect-src 'none'; worker-src 'none'") {
				t.Fatalf("missing dedicated worker policy: %v", response.Header())
			}
		}
	}
}
