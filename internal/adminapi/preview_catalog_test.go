package adminapi

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/plugincatalog"
)

func TestPreviewCatalogRequiresAdminAndCSRFAndDoesNotExposeEnvelope(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("preview-admin", "preview-admin@example.test", "auth-Strong-password-2323")
	user := env.register("preview-reader", "preview-reader@example.test", "auth-Strong-password-2432")
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := hex.EncodeToString(pub)
	const root = "/api/v1/admin/preview-catalog"
	for _, tc := range []struct {
		client testClient
		status int
	}{
		{testClient{}, http.StatusUnauthorized},
		{user, http.StatusForbidden},
	} {
		if r := env.request(http.MethodGet, root, tc.client, nil); r.Code != tc.status {
			t.Fatalf("catalog list %d, want %d", r.Code, tc.status)
		}
	}
	trust := map[string]string{"name": "Verified publisher", "public_key": key}
	noCSRF := admin
	noCSRF.CSRF = ""
	for _, actor := range []testClient{user, noCSRF} {
		if r := env.request(http.MethodPost, root+"/publishers", actor, trust); r.Code != http.StatusForbidden {
			t.Fatalf("trust without authority %d: %s", r.Code, r.Body)
		}
	}
	if r := env.request(http.MethodPost, root+"/publishers", admin, trust); r.Code != http.StatusNoContent {
		t.Fatalf("trust status %d: %s", r.Code, r.Body)
	}
	m, err := json.Marshal(plugincatalog.Manifest{SchemaVersion: 1, ID: "showcase", Version: "1.0.0",
		Name: "Fixture", Description: "Verified Markdown profiles", Hook: "markdown-extension", Extensions: []string{"fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	signed := plugincatalog.Envelope{PublicKey: key, Manifest: base64.StdEncoding.EncodeToString(m),
		Signature: hex.EncodeToString(ed25519.Sign(priv, append([]byte("VersionLab preview-plugin v1\x00"), m...)))}
	if r := env.request(http.MethodPost, root+"/packages", admin, signed); r.Code != http.StatusNoContent {
		t.Fatalf("import %d: %s", r.Code, r.Body)
	}
	r := env.request(http.MethodGet, root, admin, nil)
	if r.Code != http.StatusOK || strings.Contains(r.Body.String(), key) || strings.Contains(r.Body.String(), signed.Signature) {
		t.Fatalf("unsafe catalog response %d: %s", r.Code, r.Body)
	}
	var catalog plugincatalog.Catalog
	if err := json.Unmarshal(r.Body.Bytes(), &catalog); err != nil || len(catalog.Bundles) != 1 {
		t.Fatalf("catalog decode: %+v %v", catalog, err)
	}
	bundle := root + "/packages/" + catalog.Bundles[0].ID
	for _, action := range []string{"install", "enable", "disable", "uninstall", "forget"} {
		if r := env.request(http.MethodPatch, bundle, user, map[string]string{"action": action}); r.Code != http.StatusForbidden {
			t.Fatalf("reader action %s: %d %s", action, r.Code, r.Body)
		}
		if r := env.request(http.MethodPatch, bundle, admin, map[string]string{"action": action}); r.Code != http.StatusNoContent {
			t.Fatalf("admin action %s: %d %s", action, r.Code, r.Body)
		}
	}
}
