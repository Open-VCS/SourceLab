package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/lore"
)

func TestGLBViewerFrameFollowsLiveConfiguration(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "isolated-glb.html"), []byte("<!doctype html><title>isolated frame</title>"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{
		Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	app := routesWithState(lore.CLI{}, nil, dir, nil, m)
	for _, phase := range []struct {
		value  string
		status int
	}{{"false", 404}, {"true", 200}, {"false", 404}} {
		if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
			"preview_plugins.glb": json.RawMessage(phase.value),
		}); err != nil {
			t.Fatal(err)
		}
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			response := httptest.NewRecorder()
			app.ServeHTTP(response, httptest.NewRequest(method, "/isolated-glb.html", nil))
			if response.Code != phase.status || response.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("viewer configured %s: %s gave %d, headers %v", phase.value, method, response.Code, response.Header())
			}
			if phase.status == 200 && response.Header().Get("Content-Security-Policy") != "sandbox allow-scripts; frame-ancestors 'self'" {
				t.Fatalf("viewer serving lost its isolation headers: %v", response.Header())
			}
		}
	}
}
