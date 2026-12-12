package authapi

import (
	"crypto/subtle"
	"net/http"
	"net/url"

	"github.com/Open-VCS/VersionLab/internal/websession"
)

// requiresCSRF reports whether method is unsafe and therefore needs the
// synchronizer token plus origin validation.
func requiresCSRF(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

// validateOrigin checks the Origin header against the configured allow-list.
// Loopback aliases (localhost <-> 127.0.0.1 over plain HTTP) are accepted so a
// browser opened via either spelling works in development.
func validateOrigin(r *http.Request, allowed []string) error {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return errOrigin("missing Origin header")
	}
	for _, candidate := range allowed {
		if origin == candidate {
			return nil
		}
	}
	if alternate, ok := loopbackAlternate(origin); ok {
		for _, candidate := range allowed {
			if alternate == candidate {
				return nil
			}
		}
	}
	for _, candidate := range allowed {
		if alternate, ok := loopbackAlternate(candidate); ok && alternate == origin {
			return nil
		}
	}
	return errOrigin("origin '" + origin + "' not in allowed list")
}

func loopbackAlternate(raw string) (string, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" {
		return "", false
	}
	var host string
	switch parsed.Hostname() {
	case "localhost":
		host = "127.0.0.1"
	case "127.0.0.1":
		host = "localhost"
	default:
		return "", false
	}
	if port := parsed.Port(); port != "" {
		host += ":" + port
	}
	parsed.Host = host
	return parsed.String(), true
}

// validateCSRF compares the current token's digest with the persisted digest.
// It accepts the X-CSRF-Token header or a _csrf query parameter.
func validateCSRF(r *http.Request, want string) error {
	got := r.Header.Get("X-CSRF-Token")
	if got == "" {
		got = r.URL.Query().Get("_csrf")
	}
	if !websession.ValidRaw(got) {
		return errCSRF()
	}
	if subtle.ConstantTimeCompare([]byte(websession.CSRFDigest(got)), []byte(want)) != 1 {
		return errCSRF()
	}
	return nil
}
