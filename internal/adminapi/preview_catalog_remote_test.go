package adminapi

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/authapi"
	"github.com/Open-VCS/VersionLab/internal/plugincatalog"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func signedRemotePreviewFixture(t *testing.T, id string) (plugincatalog.Envelope, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := json.Marshal(plugincatalog.Manifest{SchemaVersion: 1, ID: id, Version: "1.0.0", Name: "Remote Fixture",
		Description: "A signed test preview package", Hook: "markdown-extension", Extensions: []string{id}})
	if err != nil {
		t.Fatal(err)
	}
	fp := sha256.Sum256(pub)
	return plugincatalog.Envelope{PublicKey: hex.EncodeToString(pub), Manifest: base64.StdEncoding.EncodeToString(manifest),
		Signature: hex.EncodeToString(ed25519.Sign(priv, append([]byte("VersionLab preview-plugin v1\x00"), manifest...)))}, hex.EncodeToString(fp[:])
}

func TestRemotePreviewImportRequiresAdminAndSelectedTrustedSigner(t *testing.T) {
	const path = "/api/v1/admin/preview-catalog/packages/import-url"
	const remote = "https://publisher.example.test/preview-package.json"
	env := newTestEnv(t)
	admin := env.register("remote-admin", "remote-admin@example.test", "auth-Strong-password-2323")
	user := env.register("remote-reader", "remote-reader@example.test", "auth-Strong-password-2432")
	// The production route is wired and rejects this input before it could dial.
	if r := env.request("POST", path, admin, map[string]string{"url": "https://localhost/test", "publisher_fingerprint": strings.Repeat("0", 64)}); r.Code != 422 {
		t.Fatalf("unexpected production rejection %d: %s", r.Code, r.Body.String())
	}
	orm, err := store.OpenGORMFromDB(env.db)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{orm: orm, userID: func(r *http.Request) (string, error) { return authapi.UserID(r, env.db) }}
	catalog := plugincatalog.New(orm)
	first, publisher := signedRemotePreviewFixture(t, "signedpkg")
	other, second := signedRemotePreviewFixture(t, "otherpkg")

	calls := 0
	var duringFetch func()
	response := first
	// The same HTTP handler is used, injecting only the remote response; the
	// dedicated fetch tests exercise the actual bounded TLS request layer.
	env.mux = http.NewServeMux()
	env.mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		s.fetchAndImportPreviewPackage(w, r, func(ctx context.Context, address string) (plugincatalog.Envelope, error) {
			calls++
			if address != remote {
				t.Errorf("unexpected remote address %q", address)
			}
			if duringFetch != nil {
				duringFetch()
			}
			return response, nil
		})
	})
	body := map[string]string{"url": remote, "publisher_fingerprint": publisher}
	expect := func(actor testClient, want int) {
		t.Helper()
		if r := env.request("POST", path, actor, body); r.Code != want || r.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("HTTP %d, want %d: %s", r.Code, want, r.Body)
		}
	}
	noCSRF := admin
	noCSRF.CSRF = ""
	expect(testClient{}, 401)
	expect(user, 403)
	expect(noCSRF, 403)
	expect(admin, 403)
	if calls != 0 {
		t.Fatal("untrusted caller or publisher caused an outbound request")
	}
	for _, e := range []plugincatalog.Envelope{first, other} {
		if err := catalog.Trust(t.Context(), e.PublicKey, "Verified publisher"); err != nil {
			t.Fatal(err)
		}
	}

	response = other
	expect(admin, 422) // Signed, but by a different already-trusted key.
	response = first
	response.Signature = strings.Repeat("00", ed25519.SignatureSize)
	expect(admin, 422)
	response = first
	duringFetch = func() {
		if err := catalog.Revoke(t.Context(), publisher); err != nil {
			t.Fatal(err)
		}
	}
	expect(admin, 403)
	if err := catalog.Trust(t.Context(), first.PublicKey, "Verified publisher"); err != nil {
		t.Fatal(err)
	}

	duringFetch = func() {
		if _, err := env.db.Exec("UPDATE users SET is_admin=FALSE WHERE id=?", admin.UserID); err != nil {
			t.Fatal(err)
		}
	}
	expect(admin, 403)
	if _, err := env.db.Exec("UPDATE users SET is_admin=TRUE WHERE id=?", admin.UserID); err != nil {
		t.Fatal(err)
	}
	duringFetch = nil
	if list, err := catalog.List(t.Context()); err != nil || len(list.Bundles) != 0 {
		t.Fatalf("failed imports registered a package: %+v %v", list.Bundles, err)
	}
	expect(admin, 204)
	expect(admin, 204)
	list, err := catalog.List(t.Context())
	if err != nil || len(list.Bundles) != 1 || list.Bundles[0].PublisherID != publisher || list.Bundles[0].PublisherID == second ||
		list.Bundles[0].Installed || list.Bundles[0].Enabled {
		t.Fatalf("unverified, duplicate or automatically enabled result: %+v %v", list.Bundles, err)
	}
	if aliases, err := catalog.MarkdownExtensions(t.Context()); err != nil || len(aliases) != 0 {
		t.Fatalf("remote import modified public preview state: %v %v", aliases, err)
	}
}
