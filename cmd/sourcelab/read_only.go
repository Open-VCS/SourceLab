package main

import (
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/httpjson"
)

// Auth and the instance administrator's configuration endpoint keep their
// existing authorization. No repository mutation is exempted here.
func readOnlyWebPolicy(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if readOnlyWebAllows(r.Method, r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		httpjson.WriteJSON(w, http.StatusForbidden, map[string]string{"error": "This SourceLab instance is read-only."})
	})
}

func readOnlyWebAllows(method, path string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	case http.MethodPatch:
		return path == "/api/v1/admin/configuration"
	case http.MethodPost:
		switch path {
		case "/api/v1/auth/login", "/api/v1/auth/logout", authapi.WebPolicyPath,
			authapi.PasskeyLoginStartPath, authapi.PasskeyLoginFinishPath,
			authapi.WebOIDCStartPath, authapi.WebOIDCCompletePath:
			return true
		}
	}
	return false
}
