package main

import (
	"net/http"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/loreauth"
	"gorm.io/gorm"
)

const webTermsPage = "/terms"

// The browsing gate also exempts generic static-looking paths. For required
// acceptance only the known shell assets and control endpoints qualify, not
// a repository route or arbitrary URL just because it contains a dot.
func webPolicyExemptPath(path string) bool {
	switch path {
	case "/api/v1/auth/me", "/api/v1/auth/logout",
		"/manifest.webmanifest", "/branding/sourcelab.svg",
		"/branding/sourcelab-192.png", "/branding/sourcelab-512.png":
		return true
	}
	switch {
	case strings.HasPrefix(path, "/api/"),
		strings.HasPrefix(path, "/_app/"),
		strings.HasPrefix(path, "/ucs.auth.RebacApi/"),
		strings.HasPrefix(path, "/epic_urc.UrcAuthApi/"):
		return authenticationExemptPath(path)
	default:
		switch path {
		case "/health", "/ready", "/terms", "/terms/", "/sign-in", "/sign-in/", "/register", "/register/", loreauth.JWKSPath, loreauth.DiscoveryPath:
			return authenticationExemptPath(path)
		}
	}
	return false
}

func checkWebPolicy(w http.ResponseWriter, r *http.Request, db *gorm.DB, user, revision string) bool {
	accepted, err := authapi.HasWebPolicyAcceptance(r.Context(), db, user, revision)
	if err != nil {
		w.Header().Set("Cache-Control", "private, no-store")
		if isAPIPath(r.URL.Path) {
			httpjson.WriteError(w, http.StatusServiceUnavailable, "Policy acceptance is temporarily unavailable.")
		} else {
			http.Error(w, "Policy acceptance is temporarily unavailable.", http.StatusServiceUnavailable)
		}
		return false
	}
	if accepted {
		return true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if isAPIPath(r.URL.Path) {
		w.Header().Set("X-SourceLab-Web-Policy", "required")
		httpjson.WriteJSON(w, http.StatusForbidden, map[string]string{
			"error": "Accept the Terms of Service and Privacy Policy before continuing.",
			"code":  "web_policy_acceptance_required",
		})
	} else {
		http.Redirect(w, r, webTermsPage, http.StatusSeeOther)
	}
	return false
}
