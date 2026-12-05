package authapi

import (
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	sessionCookieName = "sourcelab_session"
	csrfCookieName    = "sourcelab_csrf"

	sessionDuration      = 30 * 24 * time.Hour
	sessionRotationAfter = 7 * 24 * time.Hour
)

type config struct {
	publicURL      string
	allowedOrigins []string
	secureCookies  bool
}

// loadConfig mirrors ServerConfig::from_env for the auth-related settings.
func loadConfig() config {
	publicURL := os.Getenv("SOURCELAB_PUBLIC_URL")
	if publicURL == "" {
		publicURL = "http://localhost:8080"
	}

	origins := []string{publicURL}
	if raw := os.Getenv("SOURCELAB_ALLOWED_ORIGINS"); raw != "" {
		origins = origins[:0]
		for _, origin := range strings.Split(raw, ",") {
			if origin = strings.TrimSpace(origin); origin != "" {
				origins = append(origins, origin)
			}
		}
		if len(origins) == 0 {
			origins = []string{publicURL}
		}
	}

	return config{
		publicURL:      publicURL,
		allowedOrigins: origins,
		secureCookies:  !isInsecureLoopback(publicURL),
	}
}

// isInsecureLoopback reports whether publicURL is plain-HTTP on a loopback
// host. Those are the only origins allowed to use a non-Secure cookie.
func isInsecureLoopback(publicURL string) bool {
	parsed, err := url.Parse(publicURL)
	if err != nil || parsed.Scheme != "http" {
		return false
	}
	switch parsed.Hostname() {
	case "localhost", "127.0.0.1":
		return true
	default:
		return false
	}
}
