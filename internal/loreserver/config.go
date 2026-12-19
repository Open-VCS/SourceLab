// Package loreserver supervises the unmodified upstream Lore server executable.
//
// SourceLab ships as one deployable application but does not fork Lore. This
// package owns the child process boundary: it generates a managed Lore
// configuration, starts the stock `loreserver` binary, waits for the official
// HTTP health endpoint, forwards and retains logs, reports unexpected exits,
// and performs a coordinated graceful shutdown.
//
// The package deliberately does not implement SourceLab authentication or
// authorization. Callers that expose Lore beyond loopback must supply an
// explicit AuthConfig; Start refuses a public configuration without one.
package loreserver

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/config"
)

const (
	// DefaultBinary is the stock upstream executable name resolved through PATH.
	DefaultBinary = "loreserver"
	// DefaultPort is the upstream gRPC/TCP and QUIC/UDP port.
	DefaultPort = 41337
	// DefaultHealthPort is the upstream HTTP health port.
	DefaultHealthPort = 41339
	// DefaultEnvironment selects the generated Lore environment overlay.
	DefaultEnvironment = "sourcelab"

	defaultBindHost = "127.0.0.1"

	// defaultOTLPQueueSize and defaultOTLPTimeout mirror the values Lore's
	// telemetry documentation uses for the export batch queues and timeout.
	defaultOTLPQueueSize = 2048
	defaultOTLPTimeout   = 10 * time.Second
)

// DefaultExpectedVersion pins the official release SourceLab is built against.
var DefaultExpectedVersion = config.LoreVersion()

var (
	// ErrAlreadyRunning is returned when Start is called on a live supervisor.
	ErrAlreadyRunning = errors.New("loreserver: already running")
	// ErrNotRunning is returned when an operation needs a live child process.
	ErrNotRunning = errors.New("loreserver: not running")
	// ErrPublicAuthRequired is returned when a public endpoint is requested
	// without explicit authentication and per-repository authorization.
	ErrPublicAuthRequired = errors.New("loreserver: public endpoints require explicit auth configuration")
	// ErrInsecureIdentity is returned when unsigned identity trust is requested.
	ErrInsecureIdentity = errors.New("loreserver: trust_unsigned_identity is not permitted")
	// ErrShutdownTimeout is returned when the child required a forced kill.
	ErrShutdownTimeout = errors.New("loreserver: graceful shutdown timed out")
	// ErrTLSRequired is returned when a secure Lore URL is advertised but no
	// certificate is configured or generated and the insecure opt-in is absent.
	ErrTLSRequired = errors.New("loreserver: lores:// requires a TLS certificate (set SOURCELAB_LORE_TLS_INSECURE=true only for development)")
)

// OIDCConfig advertises an OIDC provider to native Lore clients.
type OIDCConfig struct {
	ClientID                string
	Scopes                  []string
	ClientCredentialsScopes []string
	Preferred               bool
	ResourceTemplate        string
	ScopeTemplate           string
}

// AuthConfig maps the upstream [server.auth] surface SourceLab needs. SourceLab
// remains the issuer and permission authority; this package only renders the
// configuration that makes the stock Lore server verify those decisions.
type AuthConfig struct {
	// Issuers is the accepted JWT `iss` list. Required. Lore resolves OIDC
	// discovery and advertises the OIDC provider from the first entry, so the
	// first entry must be a reachable issuer URL when OIDC is enabled. Multiple
	// entries exist for an issuer cutover; the signing issuer stays accepted so
	// tokens already issued under it remain valid.
	Issuers []string
	// Audience is the JWT `aud` value Lore accepts. Required.
	Audience []string
	// JWKSEndpoint overrides OIDC discovery for the signing keys.
	JWKSEndpoint string
	// JWTType pins the JWT `typ` header, for example "at+jwt".
	JWTType string
	// AuthURL is Lore's UrcAuthApi endpoint when authorization is delegated.
	AuthURL string
	// UserURL is Lore's user directory endpoint.
	UserURL string
	// ResourceClaim selects per-repository JWT grants (ResourceGrantsAuthorizer).
	ResourceClaim string
	// PermissionClaim is the claim carrying allowed actions.
	PermissionClaim string
	// ResourceIDClaim and ResourceIDTemplate describe per-resource entries.
	ResourceIDClaim      string
	ResourceIDTemplate   string
	ResourceWildcard     string
	BaselineAccess       string
	RepositoryCatalog    string
	RepositoryCatalogURL string
	// ImplicitActions, when non-nil, is rendered explicitly. Leave nil to use
	// the upstream default unless a per-repository authorizer is selected.
	ImplicitActions []string
	// OIDC advertises the interactive/client-credentials login flow.
	OIDC *OIDCConfig
}

// Configured reports whether any authentication setting was supplied.
func (a AuthConfig) Configured() bool {
	return len(a.Issuers) > 0 ||
		len(a.Audience) > 0 ||
		strings.TrimSpace(a.JWKSEndpoint) != "" ||
		strings.TrimSpace(a.AuthURL) != "" ||
		strings.TrimSpace(a.ResourceClaim) != "" ||
		a.OIDC != nil
}

// AcceptedIssuers returns the trimmed `jwt_issuer` list Lore should accept.
func (a AuthConfig) AcceptedIssuers() []string {
	issuers := make([]string, 0, len(a.Issuers))
	for _, issuer := range a.Issuers {
		if issuer = strings.TrimSpace(issuer); issuer != "" {
			issuers = append(issuers, issuer)
		}
	}
	return issuers
}

func isHTTPURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func (a AuthConfig) validate() error {
	if !a.Configured() {
		return ErrPublicAuthRequired
	}
	issuers := a.AcceptedIssuers()
	if len(issuers) == 0 {
		return fmt.Errorf("%w: jwt_issuer is required", ErrPublicAuthRequired)
	}
	if len(a.Audience) == 0 {
		return fmt.Errorf("%w: jwt_audience is required", ErrPublicAuthRequired)
	}
	for _, audience := range a.Audience {
		if strings.TrimSpace(audience) == "" {
			return fmt.Errorf("%w: jwt_audience entries must not be empty", ErrPublicAuthRequired)
		}
	}
	if strings.TrimSpace(a.JWKSEndpoint) == "" && !isHTTPURL(issuers[0]) {
		return fmt.Errorf("%w: jwt_issuer must be an http(s) URL when no JWKS endpoint is set", ErrPublicAuthRequired)
	}
	if a.OIDC != nil && !isHTTPURL(issuers[0]) {
		// Lore advertises its OIDC provider as the first jwt_issuer entry and
		// fetches that entry's discovery document, so it must be a URL.
		return fmt.Errorf("%w: OIDC requires the first jwt_issuer entry to be the provider's issuer URL", ErrPublicAuthRequired)
	}
	if a.OIDC != nil && strings.TrimSpace(a.OIDC.ClientID) == "" {
		return fmt.Errorf("%w: OIDC client_id is required when OIDC is enabled", ErrPublicAuthRequired)
	}
	if a.ResourceClaim != "" {
		if a.OIDC == nil {
			return fmt.Errorf("%w: per-repository JWT grants require OIDC advertisement", ErrPublicAuthRequired)
		}
		if a.OIDC.ResourceTemplate != "" && a.OIDC.ScopeTemplate != "" {
			return fmt.Errorf("%w: OIDC resource_template and scope_template are mutually exclusive", ErrPublicAuthRequired)
		}
		if a.OIDC.ResourceTemplate == "" && a.OIDC.ScopeTemplate == "" {
			return fmt.Errorf("%w: per-repository JWT grants require an OIDC resource or scope template", ErrPublicAuthRequired)
		}
	}
	if a.AuthURL != "" && a.OIDC == nil {
		// auth_url alone is enough for clients to log in, but Lore requires a
		// server auth table either way, which validate already enforces.
		return nil
	}
	if a.ResourceClaim == "" && a.AuthURL == "" && a.OIDC == nil {
		return fmt.Errorf("%w: a login path (auth_url or OIDC) is required", ErrPublicAuthRequired)
	}
	return nil
}

func (a AuthConfig) perRepository() bool {
	return strings.TrimSpace(a.ResourceClaim) != "" || strings.TrimSpace(a.AuthURL) != ""
}

// OTLPConfig configures the optional OpenTelemetry collector export that the
// supervised Lore child performs. Lore's [telemetry.exporter] table requires
// all three fields when it is present, so SourceLab renders the complete table
// or none at all.
type OTLPConfig struct {
	// Endpoint is the OTLP collector endpoint, for example
	// "http://collector:4317". Empty disables the exporter.
	Endpoint string
	// QueueSize is the export batch queue size. Zero uses the default.
	QueueSize int
	// Timeout bounds one export attempt. Zero uses the default.
	Timeout time.Duration
}

// Configured reports whether an OTLP endpoint was supplied.
func (o OTLPConfig) Configured() bool {
	return strings.TrimSpace(o.Endpoint) != ""
}

// Config is the complete supervisor configuration. Zero values select the
// documented defaults; use ConfigFromEnv to apply SourceLab environment names.
type Config struct {
	nativePushProgram, nativePushPath string

	// Binary is the path or PATH-resolved name of the stock loreserver.
	Binary string
	// DataRoot is the persistent directory for generated config and stores.
	DataRoot string
	// AWSStore optionally uses the official AWS Lore storage plugin.
	AWSStore *AWSStoreConfig
	// Environment selects the generated TOML overlay name.
	Environment string
	// BindHost is the address all public Lore listeners bind. Defaults to
	// loopback; non-loopback values require Auth.
	BindHost string
	// PublicPort is the TCP gRPC and UDP QUIC port.
	PublicPort uint16
	// LoopbackGRPCPort moves TCP gRPC off the public port while leaving
	// QUIC on the existing public host and UDP port. Zero keeps the default.
	LoopbackGRPCPort uint16
	// HealthPort is the TCP HTTP health port.
	HealthPort uint16
	// PublicURL is the externally advertised native Lore endpoint. Its scheme
	// selects TLS (lores://) and its host is the certificate SAN and probe
	// server name.
	PublicURL string
	// AllowUnscopedPublicGrants explicitly opts out of the per-repository
	// authorization requirement. It is intended only for tests/migration.
	AllowUnscopedPublicGrants bool
	// Auth makes Lore verify SourceLab-issued tokens.
	Auth AuthConfig
	// AuthEnvironment contains child-only resolver and trust settings.
	AuthEnvironment []string
	// TLS configures the public gRPC and QUIC transport certificates.
	TLS TLSConfig

	// ExpectedVersion rejects a stock binary whose reported version differs.
	// Empty disables the exact check; the binary is still required to answer.
	ExpectedVersion string
	// ConnectionCloseTimeout maps to server.connection_close_timeout_seconds.
	ConnectionCloseTimeout time.Duration
	// RuntimeShutdownTimeout maps to server.runtime_shutdown_timeout_seconds.
	RuntimeShutdownTimeout time.Duration
	// StartTimeout bounds startup plus the first successful readiness check.
	StartTimeout time.Duration
	// StopGrace overrides the coordinated shutdown budget. Zero derives it
	// from the two upstream shutdown timeouts plus a margin (35s by default).
	StopGrace time.Duration
	// LogWriter receives forwarded child output. Defaults to os.Stderr.
	LogWriter io.Writer
	// LogPrefix prefixes each forwarded line. Defaults to "lore: ".
	LogPrefix string
	// ReadinessProbe adds an authenticated check after the official HTTP
	// health endpoint passes. It is required when any listener is public:
	// unauthenticated health alone does not prove native clients can operate.
	ReadinessProbe ReadinessProbe
	// OnTransportTLS, when set, receives the public transport trust anchor as
	// soon as it is prepared and before the child starts. Callers that must
	// scope the generated CA to their own CLI subprocesses use this so no
	// request reaching the server can observe an unprepared trust anchor.
	OnTransportTLS func(rootCAFile string, generated bool)
	// ProbeTimeout bounds one authenticated readiness probe. Defaults to 5s.
	ProbeTimeout time.Duration
	// OTLP optionally exports Lore's runtime metrics and traces to an
	// OpenTelemetry collector. Without it Lore emits no metrics and logs an
	// upstream ObservableGauge diagnostic that SourceLab filters.
	OTLP OTLPConfig

	// RefreshInterval is how often WaitReady polls the health endpoint.
	RefreshInterval time.Duration
}

func (c Config) normalized() (Config, error) {
	if strings.TrimSpace(c.Binary) == "" {
		c.Binary = DefaultBinary
	}
	if strings.TrimSpace(c.Environment) == "" {
		c.Environment = DefaultEnvironment
	}
	if !validEnvironment.MatchString(c.Environment) {
		return Config{}, fmt.Errorf("loreserver: invalid environment name %q", c.Environment)
	}
	if strings.TrimSpace(c.BindHost) == "" {
		c.BindHost = defaultBindHost
	}
	if c.PublicPort == 0 {
		c.PublicPort = DefaultPort
	}
	if c.HealthPort == 0 {
		c.HealthPort = DefaultHealthPort
	}
	if c.DataRoot == "" {
		c.DataRoot = filepath.Join(".data", "lore")
	}
	dataRoot, err := filepath.Abs(c.DataRoot)
	if err != nil {
		return Config{}, fmt.Errorf("loreserver: resolve data root: %w", err)
	}
	c.DataRoot = dataRoot
	if c.AWSStore != nil {
		if err := c.AWSStore.Validate(); err != nil {
			return Config{}, err
		}
	}
	if (strings.TrimSpace(c.TLS.CertFile) == "") != (strings.TrimSpace(c.TLS.KeyFile) == "") {
		return Config{}, fmt.Errorf("loreserver: TLS cert_file and pkey_file must be supplied together")
	}
	if isSecureLoreURL(c.PublicURL) {
		c.TLS.Enabled = true
		if !c.TLS.generateSet {
			c.TLS.Generate = true
		}
	}
	if strings.TrimSpace(c.TLS.CertFile) != "" {
		// An explicit certificate always implies a TLS listener; a mismatched
		// advertised scheme is an operator mistake, not a reason to serve
		// plaintext.
		c.TLS.Enabled = true
	}
	if c.TLS.Insecure && strings.TrimSpace(c.TLS.CertFile) == "" {
		// The explicit development opt-in allows a lores:// advertisement with
		// no certificate. It never weakens verification of a TLS listener.
		c.TLS.Enabled = false
	}
	if c.TLS.Enabled && strings.TrimSpace(c.TLS.CertFile) == "" {
		if !c.TLS.Generate {
			return Config{}, ErrTLSRequired
		}
		if strings.TrimSpace(c.TLS.Dir) == "" {
			c.TLS.Dir = filepath.Join(c.DataRoot, "tls")
		}
		tlsDir, err := filepath.Abs(c.TLS.Dir)
		if err != nil {
			return Config{}, fmt.Errorf("loreserver: resolve TLS directory: %w", err)
		}
		c.TLS.Dir = tlsDir
	}
	if c.ConnectionCloseTimeout <= 0 {
		c.ConnectionCloseTimeout = 5 * time.Second
	}
	if c.RuntimeShutdownTimeout <= 0 {
		c.RuntimeShutdownTimeout = 25 * time.Second
	}
	if c.StartTimeout <= 0 {
		c.StartTimeout = 30 * time.Second
	}
	if c.RefreshInterval <= 0 {
		c.RefreshInterval = 200 * time.Millisecond
	}
	if c.ProbeTimeout <= 0 {
		c.ProbeTimeout = 5 * time.Second
	}
	c.OTLP.Endpoint = strings.TrimSpace(c.OTLP.Endpoint)
	if c.OTLP.QueueSize <= 0 {
		c.OTLP.QueueSize = defaultOTLPQueueSize
	}
	if c.OTLP.Timeout <= 0 {
		c.OTLP.Timeout = defaultOTLPTimeout
	}
	if c.StopGrace <= 0 {
		c.StopGrace = c.ConnectionCloseTimeout + c.RuntimeShutdownTimeout + 5*time.Second
	}
	if c.LogWriter == nil {
		c.LogWriter = os.Stderr
	}
	if c.LogPrefix == "" {
		c.LogPrefix = "lore: "
	}
	if c.ExpectedVersion == "" {
		c.ExpectedVersion = DefaultExpectedVersion
	}

	if c.Auth.Configured() {
		if err := c.Auth.validate(); err != nil {
			return Config{}, err
		}
	}
	if c.Public() {
		if !c.Auth.Configured() {
			return Config{}, ErrPublicAuthRequired
		}
		if !c.Auth.perRepository() && !c.AllowUnscopedPublicGrants {
			return Config{}, fmt.Errorf("%w: configure ResourceClaim or AuthURL for per-repository authorization", ErrPublicAuthRequired)
		}
		if c.Auth.ImplicitActions != nil && len(c.Auth.ImplicitActions) != 0 && c.Auth.perRepository() {
			return Config{}, fmt.Errorf("%w: implicit_actions cannot be set with per-repository authorization", ErrPublicAuthRequired)
		}
		if c.ReadinessProbe == nil {
			return Config{}, fmt.Errorf("%w: set ReadinessProbe to prove authenticated native-client access", ErrPublicAuthRequired)
		}
	}
	return c, nil
}

// Public reports whether any Lore listener binds beyond loopback.
func (c Config) Public() bool {
	host := strings.TrimSpace(c.BindHost)
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		return true
	}
	if strings.EqualFold(host, "localhost") {
		return false
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		return !ip.IsLoopback()
	}
	// A non-literal hostname is treated as externally reachable.
	return true
}

// ClientHost is the address another process on this machine should dial.
func (c Config) ClientHost() string {
	switch strings.TrimSpace(c.BindHost) {
	case "", "0.0.0.0":
		return "127.0.0.1"
	case "::", "[::]":
		return "::1"
	default:
		return strings.Trim(strings.TrimSpace(c.BindHost), "[]")
	}
}

// GRPCAddress returns host:port for the public gRPC listener.
func (c Config) GRPCAddress() string {
	host, port := c.grpcHostPort()
	if c.LoopbackGRPCPort == 0 {
		host = c.ClientHost()
	}
	return net.JoinHostPort(host, strconv.Itoa(int(port)))
}

func (c Config) grpcHostPort() (string, uint16) {
	if c.LoopbackGRPCPort != 0 {
		return "127.0.0.1", c.LoopbackGRPCPort
	}
	return c.BindHost, c.PublicPort
}

// QUICAddress returns host:port for the public QUIC listener.
func (c Config) QUICAddress() string {
	return net.JoinHostPort(c.ClientHost(), strconv.Itoa(int(c.PublicPort)))
}

// HealthURL is the official upstream health endpoint used for readiness.
func (c Config) HealthURL() string {
	return "http://" + net.JoinHostPort(c.ClientHost(), strconv.Itoa(int(c.HealthPort))) + "/health_check"
}

var validEnvironment = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ConfigFromEnv builds a Config from SourceLab's documented environment names.
// Legacy names from the Rust baseline are honoured where they still make sense.
func ConfigFromEnv() Config {
	audience := splitList(firstEnv("", "SOURCELAB_LORE_AUTH_AUDIENCE", "SOURCELAB_LORE_JWT_AUDIENCE"))
	publicURL := firstEnv("", "SOURCELAB_LORE_PUBLIC_URL")
	secureURL := isSecureLoreURL(publicURL)
	generate := secureURL
	generateSet := false
	if raw, ok := os.LookupEnv("SOURCELAB_LORE_TLS_GENERATE"); ok {
		generate = parseBool(raw)
		generateSet = true
	}
	cfg := Config{
		Binary: firstEnv(DefaultBinary,
			"SOURCELAB_LORE_SERVER_BINARY",
			"SOURCELAB_LORE_SERVER_BIN",
		),
		DataRoot: firstEnv(filepath.Join(".data", "lore"),
			"SOURCELAB_LORE_DATA_ROOT",
			"SOURCELAB_LORE_SERVER_DATA_ROOT",
		),
		Environment:     firstEnv(DefaultEnvironment, "SOURCELAB_LORE_ENV"),
		BindHost:        firstEnv(defaultBindHost, "SOURCELAB_LORE_BIND_HOST"),
		PublicPort:      uint16(envInt(DefaultPort, "SOURCELAB_LORE_PORT")),
		HealthPort:      uint16(envInt(DefaultHealthPort, "SOURCELAB_LORE_HEALTH_PORT")),
		PublicURL:       publicURL,
		ExpectedVersion: firstEnv(DefaultExpectedVersion, "SOURCELAB_LORE_EXPECTED_VERSION"),
		TLS: TLSConfig{
			Enabled:     secureURL,
			CertFile:    firstEnv("", "SOURCELAB_LORE_TLS_CERT_FILE"),
			KeyFile:     firstEnv("", "SOURCELAB_LORE_TLS_KEY_FILE"),
			ChainFile:   firstEnv("", "SOURCELAB_LORE_TLS_CHAIN_FILE"),
			Dir:         firstEnv("", "SOURCELAB_LORE_TLS_DIR"),
			Generate:    generate,
			generateSet: generateSet,
			Insecure:    envBool("SOURCELAB_LORE_TLS_INSECURE"),
		},
		Auth: AuthConfig{
			Issuers: splitList(firstEnv("",
				"SOURCELAB_LORE_AUTH_ISSUER",
				"SOURCELAB_LORE_JWT_ISSUER",
			)),
			Audience:             audience,
			JWKSEndpoint:         firstEnv("", "SOURCELAB_LORE_AUTH_JWKS_URL", "SOURCELAB_LORE_JWKS_URL"),
			JWTType:              firstEnv("", "SOURCELAB_LORE_AUTH_JWT_TYPE"),
			AuthURL:              firstEnv("", "SOURCELAB_LORE_AUTH_URL"),
			UserURL:              firstEnv("", "SOURCELAB_LORE_USER_URL"),
			ResourceClaim:        firstEnv("", "SOURCELAB_LORE_AUTH_RESOURCE_CLAIM"),
			PermissionClaim:      firstEnv("", "SOURCELAB_LORE_AUTH_PERMISSION_CLAIM"),
			ResourceIDClaim:      firstEnv("", "SOURCELAB_LORE_AUTH_RESOURCE_ID_CLAIM"),
			ResourceIDTemplate:   firstEnv("", "SOURCELAB_LORE_AUTH_RESOURCE_ID_TEMPLATE"),
			ResourceWildcard:     firstEnv("", "SOURCELAB_LORE_AUTH_RESOURCE_WILDCARD"),
			BaselineAccess:       firstEnv("", "SOURCELAB_LORE_AUTH_BASELINE_ACCESS"),
			RepositoryCatalog:    firstEnv("", "SOURCELAB_LORE_AUTH_REPOSITORY_CATALOG"),
			RepositoryCatalogURL: firstEnv("", "SOURCELAB_LORE_AUTH_REPOSITORY_CATALOG_URL"),
		},
		OTLP: OTLPConfig{
			Endpoint:  firstEnv("", "SOURCELAB_LORE_OTLP_ENDPOINT"),
			QueueSize: envPositiveInt(defaultOTLPQueueSize, "SOURCELAB_LORE_OTLP_QUEUE_SIZE"),
			Timeout:   time.Duration(envPositiveInt(int(defaultOTLPTimeout/time.Millisecond), "SOURCELAB_LORE_OTLP_TIMEOUT_MILLIS")) * time.Millisecond,
		},
		AllowUnscopedPublicGrants: envBool("SOURCELAB_LORE_ALLOW_UNSCOPED_PUBLIC_GRANTS"),
	}
	if raw := os.Getenv("SOURCELAB_LORE_AUTH_OIDC_CLIENT_ID"); raw != "" {
		cfg.Auth.OIDC = &OIDCConfig{
			ClientID:                raw,
			Scopes:                  splitList(os.Getenv("SOURCELAB_LORE_AUTH_OIDC_SCOPES")),
			ClientCredentialsScopes: splitList(os.Getenv("SOURCELAB_LORE_AUTH_OIDC_CLIENT_CREDENTIALS_SCOPES")),
			Preferred:               envBool("SOURCELAB_LORE_AUTH_OIDC_PREFERRED"),
			ResourceTemplate:        os.Getenv("SOURCELAB_LORE_AUTH_OIDC_RESOURCE_TEMPLATE"),
			ScopeTemplate:           os.Getenv("SOURCELAB_LORE_AUTH_OIDC_SCOPE_TEMPLATE"),
		}
	}
	if raw := os.Getenv("SOURCELAB_LORE_AUTH_IMPLICIT_ACTIONS"); raw != "" {
		cfg.Auth.ImplicitActions = splitList(raw)
	}
	if raw := os.Getenv("SOURCELAB_LORE_SHUTDOWN_GRACE_SECONDS"); raw != "" {
		if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 {
			cfg.StopGrace = time.Duration(seconds) * time.Second
		}
	}
	return cfg
}

func firstEnv(fallback string, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return fallback
}

func envInt(fallback int, name string) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 || value > 65535 {
		return fallback
	}
	return value
}

// envPositiveInt reads a positive integer without the port range clamp.
func envPositiveInt(fallback int, name string) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

func envBool(name string) bool {
	return parseBool(os.Getenv(name))
}

func parseBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func isSecureLoreURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	return err == nil && strings.EqualFold(parsed.Scheme, "lores") && parsed.Host != ""
}

func splitList(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	var items []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}
