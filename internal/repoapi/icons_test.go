package repoapi

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"
)

func TestRepositoryIconLifecycleAndAccess(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, _ := insertRepositoryWithSlug(t, db, seed, "private-icon", "private")
	second, _ := insertRepositoryWithSlug(t, db, seed, "second-icon", "public")
	root := t.TempDir()
	mux := newTestMux(t, db, &fakeCLI{}, root)
	url := "/api/v1/repos/" + id + "/icon"
	other := "/api/v1/repos/" + second + "/icon"
	var content bytes.Buffer
	if err := png.Encode(&content, image.NewNRGBA(image.Rect(0, 0, 3, 4))); err != nil {
		t.Fatal(err)
	}
	pngData := "data:image/png;base64," + base64.StdEncoding.EncodeToString(content.Bytes())
	put := map[string]string{"icon": pngData}
	status := func(method, route, caller string, body any, expected int) {
		t.Helper()
		rec := request(t, mux, method, route, caller, body)
		if rec.Code != expected {
			t.Fatalf("%s %s: got %d: %s, want %d", method, route, rec.Code, rec.Body, expected)
		}
	}
	status(http.MethodPut, url, "", put, http.StatusUnauthorized)
	status(http.MethodPut, url, seed.OutsiderID, put, http.StatusNotFound)
	status(http.MethodGet, url, seed.OwnerID, nil, http.StatusNotFound)
	status(http.MethodPut, other, seed.OutsiderID, put, http.StatusForbidden)
	status(http.MethodPut, url, seed.OwnerID, map[string]string{"icon": "data:image/svg+xml;base64,PHN2Zy8+"}, http.StatusUnprocessableEntity)
	rec := request(t, mux, http.MethodPut, url, seed.OwnerID, put)
	if rec.Code != http.StatusOK {
		t.Fatalf("upload = %d: %s", rec.Code, rec.Body)
	}
	version := decode[map[string]string](t, rec)["icon_version"]
	if len(version) != 64 {
		t.Fatalf("no current icon version: %q", version)
	}
	versioned := url + "?v=" + version
	status(http.MethodGet, versioned, "", nil, http.StatusNotFound)
	status(http.MethodGet, versioned, seed.OutsiderID, nil, http.StatusNotFound)
	status(http.MethodDelete, url, seed.OutsiderID, nil, http.StatusNotFound)
	status(http.MethodGet, other+"?v="+version, "", nil, http.StatusNotFound)
	rec = request(t, mux, http.MethodGet, versioned, seed.OwnerID, nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), content.Bytes()) ||
		rec.Header().Get("Content-Type") != "image/png" ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("icon response %d %v", rec.Code, rec.Header())
	}
	profile := request(t, mux, http.MethodGet, "/api/v1/repos/"+id, seed.OwnerID, nil)
	if !strings.Contains(profile.Body.String(), version) || strings.Contains(profile.Body.String(), "base64") {
		t.Fatalf("version missing or base64 exposed: %s", profile.Body)
	}
	// Re-create the application handlers, using only persisted data.
	mux = newTestMux(t, db, &fakeCLI{}, root)
	status(http.MethodGet, versioned, seed.OwnerID, nil, http.StatusOK)
	status(http.MethodPut, other, seed.OwnerID, put, http.StatusOK)
	status(http.MethodGet, other+"?v="+version, "", nil, http.StatusOK)
	status(http.MethodDelete, url, seed.OwnerID, nil, http.StatusOK)
	status(http.MethodGet, versioned, seed.OwnerID, nil, http.StatusNotFound)
	status(http.MethodGet, other+"?v="+version, "", nil, http.StatusOK)
}
