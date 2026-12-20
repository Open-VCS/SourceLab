package ociregistry_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/golang-jwt/jwt/v5"
)

func TestManifestInspectionBoundaries(t *testing.T) {
	orm, _ := registryIdentityFixture(t)
	key, der := signingIdentity(t)
	var requests, redirects atomic.Int32
	redirectTarget := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirects.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer redirectTarget.Close()
	wantDigest := "sha256:" + strings.Repeat("a", 64)
	var wrongDigest atomic.Bool
	registry := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		want := "/v2/r/" + repositoryA + "/build/tools/manifests/"
		if r.Method != http.MethodHead || !strings.HasPrefix(r.URL.Path, want) || r.URL.RawQuery != "" {
			t.Errorf("unexpected method, target or query: %s %s", r.Method, r.URL)
		}
		raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		claims := jwt.MapClaims{}
		if _, _, err := jwt.NewParser().ParseUnverified(raw, claims); err != nil {
			t.Error("request did not carry a bearer token")
		} else if data, err := json.Marshal(claims["access"]); err != nil ||
			string(data) != `[{"actions":["pull"],"name":"r/`+repositoryA+`/build/tools","type":"repository"}]` {
			t.Error("request bearer token did not have the exact pull-only scope")
		}
		switch strings.TrimPrefix(r.URL.Path, want) {
		case "redirect":
			http.Redirect(w, r, redirectTarget.URL, http.StatusTemporaryRedirect)
			return
		case "bad":
			w.Header().Set("Docker-Content-Digest", "unusable metadata")
		default:
			responseDigest := wantDigest
			if wrongDigest.Load() {
				responseDigest = "sha256:" + strings.Repeat("b", 64)
			}
			w.Header().Set("Docker-Content-Digest", responseDigest)
		}
		w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
		w.Header().Set("Content-Length", "256")
		w.Header().Set("X-Not-Public", "registry-internal-data")
		w.WriteHeader(http.StatusOK)
	}))
	defer registry.Close()
	issuer, err := ociregistry.NewIssuer(orm, registry.URL, der, key)
	if err != nil {
		t.Fatal(err)
	}
	inspect := func(actor, image, ref string) (ociregistry.ManifestMetadata, error) {
		return ociregistry.InspectManifestWithFixtureTLS(t, issuer, registry, actor, repositoryA, image, ref)
	}
	for _, input := range [][2]string{{"../other", "latest"}, {"other%2Fname", "latest"}, {"build/tools", "bad?query"}, {"build/tools", "x/y"}, {"build/tools", ""}} {
		if _, err := inspect("reader", input[0], input[1]); !errors.Is(err, ociregistry.ErrManifestInput) {
			t.Errorf("invalid image/reference %q unexpectedly reached transport: %v", input, err)
		}
	}
	if _, err := inspect("bob", "build/tools", "latest"); !errors.Is(err, ociregistry.ErrCredentialDenied) {
		t.Fatalf("unexpected permission result: %v", err)
	}
	if requests.Load() != 0 {
		t.Fatal("invalid or unauthorized lookup reached the configured registry")
	}
	got, err := inspect("reader", "build/tools", "latest")
	if err != nil || got.Digest != wantDigest || got.Size == nil || *got.Size != 256 {
		t.Fatalf("expected exact selected metadata, got %+v, %v", got, err)
	}
	for _, ref := range []string{"redirect", "bad"} {
		if _, err := inspect("reader", "build/tools", ref); !errors.Is(err, ociregistry.ErrManifestUnavailable) {
			t.Errorf("unexpected %q result: %v", ref, err)
		}
	}
	if redirects.Load() != 0 {
		t.Fatal("manifest inspection followed an upstream redirect")
	}
	wrongDigest.Store(true)
	if _, err := inspect("reader", "build/tools", wantDigest); !errors.Is(err, ociregistry.ErrManifestUnavailable) {
		t.Fatalf("accepted an upstream digest that did not match the exact request: %v", err)
	}
}
