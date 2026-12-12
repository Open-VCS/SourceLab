package ociregistry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// VerifyCredential verifies a dedicated registry credential. A verifier must
// return an error for bad credentials, and must not use a web session or
// a token issued for another protocol.
type VerifyCredential func(ctx context.Context, username, secret string) (Principal, error)

// Exchange serves the Distribution token realm. Register it only on a
// trusted HTTPS route with a dedicated verifier. Distribution is configured
// with the same audience and the issuer's public certificate.
func (i *Issuer) Exchange(verify VerifyCredential) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		fail := func(code int, label string) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": label})
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			fail(http.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		if len(r.URL.RawQuery) > 4096 {
			fail(http.StatusBadRequest, "invalid_scope")
			return
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(q["service"]) != 1 || q.Get("service") != i.service {
			fail(http.StatusBadRequest, "invalid_service")
			return
		}
		// Clients can request an offline token (Docker does so during login).
		// This authority only returns a short-lived access token, never a refresh token.
		scopes, ok := parseRequestedScopes(q["scope"])
		if !ok {
			fail(http.StatusBadRequest, "invalid_scope")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		var principal Principal
		if auth := r.Header.Values("Authorization"); len(auth) != 0 {
			if len(auth) == 1 && len(auth[0]) <= 2048 && verify != nil {
				if user, secret, ok := r.BasicAuth(); ok && user != "" && secret != "" {
					principal, err = verify(ctx, user, secret)
				}
			}
			if err != nil || principal.UserID == "" {
				w.Header().Set("WWW-Authenticate", `Basic realm="SourceLab registry"`)
				fail(http.StatusUnauthorized, "invalid_credentials")
				return
			}
		}
		token, err := i.issue(ctx, principal, scopes, time.Now())
		if err != nil {
			fail(http.StatusServiceUnavailable, "registry_authorization_unavailable")
			return
		}
		_ = json.NewEncoder(w).Encode(token)
	})
}
