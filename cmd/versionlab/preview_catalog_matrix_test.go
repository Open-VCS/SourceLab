package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/plugincatalog"
)

func checkPreviewCatalogMatrix(
	t *testing.T,
	request func(method, path, body string, cookies []*http.Cookie, status int) *httptest.ResponseRecorder,
	admin, member []*http.Cookie,
) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := hex.EncodeToString(pub)
	body := func(v any) string {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	const root = "/api/v1/admin/preview-catalog"
	trust := body(map[string]string{"public_key": key, "name": "Matrix publisher"})
	request(http.MethodPost, root+"/publishers", trust, member, http.StatusForbidden)
	request(http.MethodPost, root+"/publishers", trust, admin, http.StatusNoContent)
	publish := func(version string, extensions ...string) {
		t.Helper()
		m := []byte(body(plugincatalog.Manifest{SchemaVersion: 1, ID: "matrix", Version: version, Name: "Matrix profile",
			Description: "Database matrix preview profile", Hook: "markdown-extension", Extensions: extensions}))
		input := body(plugincatalog.Envelope{PublicKey: key, Manifest: base64.StdEncoding.EncodeToString(m),
			Signature: hex.EncodeToString(ed25519.Sign(priv, append([]byte("VersionLab preview-plugin v1\x00"), m...)))})
		request(http.MethodPost, root+"/packages", input, admin, http.StatusNoContent)
	}
	publish("1.0.0", "matrixnote")
	list := request(http.MethodGet, root, "", admin, http.StatusOK)
	var catalog plugincatalog.Catalog
	if err := json.NewDecoder(list.Body).Decode(&catalog); err != nil || len(catalog.Bundles) != 1 || len(catalog.Publishers) != 1 {
		t.Fatalf("invalid plugin catalog response: %+v %v", catalog, err)
	}
	id, publisher := catalog.Bundles[0].ID, catalog.Publishers[0].Fingerprint
	checkAliases := func(want []string) {
		t.Helper()
		results := request(http.MethodGet, "/api/v1/preview-plugins", "", nil, http.StatusOK)
		var display struct {
			Markdown []string `json:"markdown_extensions"`
		}
		if err := json.NewDecoder(results.Body).Decode(&display); err != nil || !slices.Equal(display.Markdown, want) {
			t.Fatalf("public profile mappings: got %v, want %v, error %v", display.Markdown, want, err)
		}
	}
	request(http.MethodPatch, root+"/packages/"+id, `{"action":"install"}`, admin, http.StatusNoContent)
	checkAliases(nil)
	request(http.MethodPatch, root+"/packages/"+id, `{"action":"enable"}`, admin, http.StatusNoContent)
	checkAliases([]string{"matrixnote"})
	publish("1.1.0", "matrixnew")
	list = request(http.MethodGet, root, "", admin, http.StatusOK)
	if err := json.NewDecoder(list.Body).Decode(&catalog); err != nil || len(catalog.Bundles) != 2 {
		t.Fatalf("invalid two-version catalog: %+v %v", catalog, err)
	}
	var first, second plugincatalog.Bundle
	for _, bundle := range catalog.Bundles {
		if bundle.ID == id {
			first = bundle
		} else {
			second = bundle
		}
	}
	enabled := true
	upgrade := body(plugincatalog.VersionReview{CurrentID: first.ID, CurrentDigest: first.ManifestDigest, TargetDigest: second.ManifestDigest, Enabled: &enabled})
	switchPath := root + "/packages/" + second.ID + "/switch-version"
	request(http.MethodPost, switchPath, upgrade, member, http.StatusForbidden)
	checkAliases([]string{"matrixnote"})
	request(http.MethodPost, switchPath, upgrade, admin, http.StatusNoContent)
	checkAliases([]string{"matrixnew"})
	request(http.MethodPost, switchPath, upgrade, admin, http.StatusConflict)
	rollback := body(plugincatalog.VersionReview{CurrentID: second.ID, CurrentDigest: second.ManifestDigest, TargetDigest: first.ManifestDigest, Enabled: &enabled})
	request(http.MethodPost, root+"/packages/"+first.ID+"/switch-version", rollback, admin, http.StatusNoContent)
	checkAliases([]string{"matrixnote"})
	request(http.MethodDelete, root+"/publishers/"+publisher, `{}`, admin, http.StatusNoContent)
	checkAliases(nil)
	request(http.MethodPatch, root+"/packages/"+id, `{"action":"enable"}`, admin, http.StatusForbidden)
}
