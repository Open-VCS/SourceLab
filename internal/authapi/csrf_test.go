package authapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/websession"
)

func TestRequiresCSRF(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		if requiresCSRF(method) {
			t.Fatalf("%s must not require CSRF", method)
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		if !requiresCSRF(method) {
			t.Fatalf("%s must require CSRF", method)
		}
	}
}

func TestValidateCSRF(t *testing.T) {
	const token = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	digest := websession.CSRFDigest(token)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("X-CSRF-Token", token)
	if err := validateCSRF(req, digest); err != nil {
		t.Fatalf("header token rejected: %v", err)
	}
	if err := validateCSRF(req, websession.CSRFDigest("BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBA")); err == nil {
		t.Fatal("mismatched header token accepted")
	}

	query := httptest.NewRequest(http.MethodPost, "/?_csrf="+token, nil)
	if err := validateCSRF(query, digest); err != nil {
		t.Fatalf("query token rejected: %v", err)
	}

	if err := validateCSRF(httptest.NewRequest(http.MethodPost, "/", nil), digest); err == nil {
		t.Fatal("missing token accepted")
	}
}

func TestValidateOrigin(t *testing.T) {
	allowed := []string{"http://localhost:5173"}

	ok := httptest.NewRequest(http.MethodPost, "/", nil)
	ok.Header.Set("Origin", "http://localhost:5173")
	if err := validateOrigin(ok, allowed); err != nil {
		t.Fatalf("exact origin rejected: %v", err)
	}

	alternate := httptest.NewRequest(http.MethodPost, "/", nil)
	alternate.Header.Set("Origin", "http://127.0.0.1:5173")
	if err := validateOrigin(alternate, allowed); err != nil {
		t.Fatalf("loopback alternate rejected: %v", err)
	}

	evil := httptest.NewRequest(http.MethodPost, "/", nil)
	evil.Header.Set("Origin", "http://evil.example:5173")
	if err := validateOrigin(evil, allowed); err == nil {
		t.Fatal("foreign origin accepted")
	}

	production := []string{"https://example.com"}
	loopback := httptest.NewRequest(http.MethodPost, "/", nil)
	loopback.Header.Set("Origin", "http://localhost:443")
	if err := validateOrigin(loopback, production); err == nil {
		t.Fatal("loopback alias accepted for production origin")
	}
}
