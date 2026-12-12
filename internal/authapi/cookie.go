package authapi

import (
	"github.com/Open-VCS/VersionLab/internal/brandmigration"
	"net/http"
	"time"
)

// sessionToken extracts the session token from the request cookie.
func sessionToken(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err == http.ErrNoCookie {
		cookie, err = r.Cookie(brandmigration.SessionCookie)
	}
	if err != nil || cookie.Value == "" {
		return "", false
	}
	return cookie.Value, true
}

func setAuthCookies(w http.ResponseWriter, cfg config, session, csrf string, expiresAt time.Time) {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge <= 0 {
		clearAuthCookies(w, cfg)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    session,
		Path:     "/",
		MaxAge:   maxAge,
		Expires:  expiresAt.UTC(),
		HttpOnly: true,
		Secure:   cfg.secureCookies,
		SameSite: http.SameSiteStrictMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    csrf,
		Path:     "/",
		MaxAge:   maxAge,
		Expires:  expiresAt.UTC(),
		HttpOnly: false,
		Secure:   cfg.secureCookies,
		SameSite: http.SameSiteStrictMode,
	})
}

func clearAuthCookies(w http.ResponseWriter, cfg config) {
	for _, name := range []string{sessionCookieName, csrfCookieName, brandmigration.SessionCookie, brandmigration.CSRFCookie} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: name == sessionCookieName || name == brandmigration.SessionCookie,
			Secure:   cfg.secureCookies,
			SameSite: http.SameSiteStrictMode,
		})
	}
}
