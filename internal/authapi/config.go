package authapi

import (
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookieName = "sourcelab_session"
	csrfCookieName    = "sourcelab_csrf"

	sessionDuration      = 30 * 24 * time.Hour
	sessionRotationAfter = 7 * 24 * time.Hour

	defaultLorePort = 41337
)

type config struct {
	publicURL      string
	allowedOrigins []string
	secureCookies  bool
	loreJWTSecret  string
	lorePort       int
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

	loreJWTSecret := os.Getenv("SOURCELAB_LORE_JWT_SECRET")
	if loreJWTSecret == "" {
		// Match the previous behaviour: when no explicit signing secret is
		// configured, generate one for this process. Tokens therefore do not
		// survive a restart unless SOURCELAB_LORE_JWT_SECRET is set.
		loreJWTSecret = processLoreJWTSecret()
	}

	lorePort := defaultLorePort
	if raw := os.Getenv("SOURCELAB_LORE_PORT"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 65535 {
			lorePort = parsed
		}
	}

	return config{
		publicURL:      publicURL,
		allowedOrigins: origins,
		secureCookies:  !isInsecureLoopback(publicURL),
		loreJWTSecret:  loreJWTSecret,
		lorePort:       lorePort,
	}
}

// processLoreJWTSecret returns one random signing secret per process. It is
// only used when SOURCELAB_LORE_JWT_SECRET is unset, so loadConfig can stay
// cheap and idempotent while keeping a stable key for the process lifetime.
var processLoreJWTSecret = sync.OnceValue(func() string {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic("authapi: read random Lore JWT secret: " + err.Error())
	}
	return hex.EncodeToString(raw)
})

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
