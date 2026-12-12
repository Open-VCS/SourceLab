package authapi

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Open-VCS/VersionLab/internal/brandmigration"
	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

const (
	sessionCookieName = "versionlab_session"
	csrfCookieName    = "versionlab_csrf"

	defaultWebSessionLifetime = time.Duration(instanceconfig.DefaultWebSessionLifetimeMinutes) * time.Minute
	sessionRotationAfter      = 7 * 24 * time.Hour

	defaultLorePort = 41337
)

type config struct {
	publicURL      string
	allowedOrigins []string
	secureCookies  bool
	loreJWTSecret  string
	lorePort       int
	lorePublicURL  string
	loreAuthURL    string
	webOIDC        oidcSettings
}

// loadConfig mirrors ServerConfig::from_env for the auth-related settings.
func loadConfig() config {
	publicURL := brandmigration.Getenv("VERSIONLAB_PUBLIC_URL")
	if publicURL == "" {
		publicURL = "http://localhost:8080"
	}

	origins := []string{publicURL}
	if raw := brandmigration.Getenv("VERSIONLAB_ALLOWED_ORIGINS"); raw != "" {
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

	loreJWTSecret := brandmigration.Getenv("VERSIONLAB_LORE_JWT_SECRET")
	if loreJWTSecret == "" {
		// Match the previous behaviour: when no explicit signing secret is
		// configured, generate one for this process. Tokens therefore do not
		// survive a restart unless VERSIONLAB_LORE_JWT_SECRET is set.
		loreJWTSecret = processLoreJWTSecret()
	}

	lorePort := defaultLorePort
	if raw := brandmigration.Getenv("VERSIONLAB_LORE_PORT"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 65535 {
			lorePort = parsed
		}
	}

	lorePublicURL := strings.TrimSpace(brandmigration.Getenv("VERSIONLAB_LORE_PUBLIC_URL"))
	loreAuthURL := strings.TrimSpace(brandmigration.Getenv("VERSIONLAB_LORE_AUTH_URL"))
	if loreAuthURL == "" {
		loreAuthURL = publicURL
	}
	loreAuthURL = advertisedAuthURL(loreAuthURL, publicURL)

	return config{
		publicURL:      publicURL,
		allowedOrigins: origins,
		secureCookies:  !isInsecureLoopback(publicURL),
		loreJWTSecret:  loreJWTSecret,
		lorePort:       lorePort,
		lorePublicURL:  lorePublicURL,
		loreAuthURL:    loreAuthURL,
	}
}

func activeConfig(managers ...*instanceconfig.Manager) config {
	if len(managers) == 0 || managers[0] == nil {
		return loadConfig()
	}
	settings := managers[0]
	publicURL := settings.Value("server.public_url").(string)
	if publicURL == "" {
		publicURL = "http://localhost:8080"
	}
	origins := append([]string(nil), settings.Value("security.allowed_origins").([]string)...)
	if len(origins) == 0 {
		origins = []string{publicURL}
	}
	for i := range origins {
		origins[i] = strings.TrimRight(origins[i], "/")
	}
	loreJWTSecret := settings.Value("security.legacy_jwt_secret").(string)
	if loreJWTSecret == "" {
		loreJWTSecret = TemporaryLoreJWTSecret()
	}
	return config{
		publicURL:      publicURL,
		allowedOrigins: origins,
		secureCookies:  !isInsecureLoopback(publicURL),
		loreJWTSecret:  loreJWTSecret,
		lorePort:       int(settings.Value("lore.port").(int64)),
		lorePublicURL:  settings.Value("lore.public_url").(string),
		loreAuthURL:    advertisedAuthURL(settings.Value("authentication.lore_auth_url").(string), publicURL),
		webOIDC:        oidcConfig(settings, publicURL),
	}
}

// webSessionLifetime reads the live policy only when establishing a session.
func (s *server) webSessionLifetime() time.Duration {
	if s.instanceManager == nil {
		return defaultWebSessionLifetime
	}
	minutes := s.instanceManager.Value(instanceconfig.WebSessionLifetimeKey).(int64)
	return time.Duration(minutes) * time.Minute
}

// TemporaryLoreJWTSecret provides a shared process-lifetime fallback to the
// web auth service and the supervised Lore auth exchange. It is never written
// into the environment or TOML file.
func TemporaryLoreJWTSecret() string { return processLoreJWTSecret() }

// processLoreJWTSecret returns one random signing secret per process. It is
// only used when VERSIONLAB_LORE_JWT_SECRET is unset, so loadConfig can stay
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
	return isLoopbackHostname(parsed.Hostname())
}

// isLoopbackHostname reports whether host only resolves on the local machine.
func isLoopbackHostname(host string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// isLocalOnlyHostname also treats wildcard bind addresses as local-only.
func isLocalOnlyHostname(host string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	switch host {
	case "0.0.0.0", "::":
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsUnspecified()
	}
	return isLoopbackHostname(host)
}

// isLoopbackURL reports whether raw is a URL whose host is local-only.
func isLoopbackURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return isLocalOnlyHostname(parsed.Hostname())
}

// advertisedAuthURL keeps the externally advertised auth endpoint reachable
// for public deployments. A loopback override is only honoured when the
// deployment itself is loopback (the development default).
func advertisedAuthURL(authURL, publicURL string) string {
	authURL = strings.TrimSpace(authURL)
	if authURL == "" {
		authURL = strings.TrimSpace(publicURL)
	}
	if authURL == "" {
		return ""
	}
	if publicURL != "" && isLoopbackURL(authURL) && !isLoopbackURL(publicURL) {
		return strings.TrimRight(strings.TrimSpace(publicURL), "/")
	}
	return strings.TrimRight(authURL, "/")
}

// loreEndpoint is the parsed native Lore address advertised to clients.
type loreEndpoint struct {
	scheme string
	host   string
	port   int
}

// parseLoreEndpoint accepts the native lore:// and lores:// schemes as well as
// http/https (mapped to lore/lores) so operators can reuse their proxy URLs.
func parseLoreEndpoint(raw string) (loreEndpoint, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Hostname() == "" {
		return loreEndpoint{}, false
	}

	scheme := "lore"
	switch strings.ToLower(parsed.Scheme) {
	case "lore", "http":
		scheme = "lore"
	case "lores", "https":
		scheme = "lores"
	default:
		return loreEndpoint{}, false
	}

	port := 0
	if rawPort := parsed.Port(); rawPort != "" {
		if parsedPort, err := strconv.Atoi(rawPort); err == nil && parsedPort > 0 && parsedPort <= 65535 {
			port = parsedPort
		}
	}

	return loreEndpoint{scheme: scheme, host: parsed.Hostname(), port: port}, true
}

func (e loreEndpoint) remoteURL(defaultPort int) string {
	port := e.port
	if port == 0 {
		port = defaultPort
	}
	return fmt.Sprintf("%s://%s", e.scheme, net.JoinHostPort(e.host, strconv.Itoa(port)))
}

// loreRemoteURL derives the clone remote from the externally advertised Lore
// endpoint. It falls back to the web origin only when no Lore endpoint is
// configured, and never advertises loopback for a non-loopback deployment.
func loreRemoteURL(lorePublicURL, publicURL string, lorePort int) string {
	if endpoint, ok := parseLoreEndpoint(lorePublicURL); ok {
		if !isLocalOnlyHostname(endpoint.host) || isLoopbackURL(publicURL) || publicURL == "" {
			return endpoint.remoteURL(lorePort)
		}
	}
	if endpoint, ok := parseLoreEndpoint(publicURL); ok {
		// The web origin's port is not the Lore port; always use the managed
		// Lore port unless the public Lore endpoint supplied an explicit one.
		endpoint.port = 0
		return endpoint.remoteURL(lorePort)
	}
	return loreEndpoint{scheme: "lore", host: "localhost"}.remoteURL(lorePort)
}

// lorePublicHostname returns the host clients use for the advertised remote.
// It is also the legacy token audience, so it must match the clone URL.
func lorePublicHostname(lorePublicURL, publicURL string) string {
	if endpoint, ok := parseLoreEndpoint(lorePublicURL); ok {
		if !isLocalOnlyHostname(endpoint.host) || isLoopbackURL(publicURL) || publicURL == "" {
			return endpoint.host
		}
	}
	if endpoint, ok := parseLoreEndpoint(publicURL); ok {
		return endpoint.host
	}
	return ""
}
