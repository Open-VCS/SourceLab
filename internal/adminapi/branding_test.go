package adminapi

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func TestInstanceIconAccessPersistenceAndReset(t *testing.T) {
	env, path := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	member := env.register("bob", "bob@example.test", "password-bob")
	empty := testClient{}
	profile := "/api/v1/instance"
	iconPath := profile + "/icon"
	assertError(t, env.request(http.MethodGet, iconPath, empty, nil), http.StatusNotFound, "")
	manifest := env.request(http.MethodGet, "/manifest.webmanifest", empty, nil)
	assertError(t, manifest, http.StatusOK, "")
	if !strings.Contains(manifest.Body.String(), "branding/versionlab-192.png") {
		t.Fatal("default manifest did not include packaged icons")
	}

	raster := image.NewNRGBA(image.Rect(0, 0, 3, 4))
	raster.Set(1, 1, color.NRGBA{R: 228, A: 255})
	var raw bytes.Buffer
	if err := png.Encode(&raw, raster); err != nil {
		t.Fatal(err)
	}
	value := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw.Bytes())
	saved := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	patch := configurationPatch(saved.Revision, map[string]any{instanceconfig.IconKey: value})
	assertError(t, env.request(http.MethodPatch, configurationEndpoint, member, patch), http.StatusForbidden, "")
	result := configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin, patch))
	reopened, err := instanceconfig.Open(path, configurationTestOptions(nil))
	if err != nil || reopened.Value(instanceconfig.IconKey) != value {
		t.Fatalf("icon not persisted: %v", err)
	}

	public := env.request(http.MethodGet, profile, empty, nil)
	doc := decodeJSONBody[map[string]any](t, public)
	link, _ := doc["icon_url"].(string)
	if !strings.HasPrefix(link, iconPath+"?v=") || strings.Contains(public.Body.String(), "base64") {
		t.Fatal("profile must return just a versioned image URL")
	}
	rec := env.request(http.MethodGet, link, empty, nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), raw.Bytes()) ||
		rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("public icon response = %d %v", rec.Code, rec.Header())
	}
	for _, size := range []struct {
		query  string
		pixels int
	}{{"192", 192}, {"512", 512}} {
		rec = env.request(http.MethodGet, link+"&size="+size.query, empty, nil)
		config, err := png.DecodeConfig(rec.Body)
		if rec.Code != http.StatusOK || err != nil || config.Width != size.pixels || config.Height != size.pixels {
			t.Fatalf("bad manifest icon %v, code %d: %v", config, rec.Code, err)
		}
	}
	manifest = env.request(http.MethodGet, "/manifest.webmanifest", empty, nil)
	if manifest.Header().Get("Content-Type") != "application/manifest+json" || !strings.Contains(manifest.Body.String(), iconPath+"?v=") {
		t.Fatal("custom icon missing from manifest")
	}
	assertError(t, env.request(http.MethodPatch, configurationEndpoint, admin, configurationPatch(result.Revision, map[string]any{instanceconfig.IconKey: "https://example.com/icon.png"})), http.StatusUnprocessableEntity, "")
	configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin, configurationPatch(result.Revision, map[string]any{instanceconfig.IconKey: ""})))
	assertError(t, env.request(http.MethodGet, link, empty, nil), http.StatusNotFound, "")
	public = env.request(http.MethodGet, profile, empty, nil)
	if strings.Contains(public.Body.String(), "icon_url") {
		t.Fatal("reset retained custom URL")
	}
}
