package instanceconfig

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/clientip"
	"github.com/Open-VCS/SourceLab/internal/loreserver"
	"github.com/Open-VCS/SourceLab/internal/metrics"
	"github.com/Open-VCS/SourceLab/internal/mirrorconfig"
	"github.com/Open-VCS/SourceLab/internal/overviewtraffic"
	"github.com/Open-VCS/SourceLab/internal/store"
)

const (
	// DefaultBindAddress and DefaultRepositoryRoot retain the original native
	// defaults when SourceLab runs outside its packaged image.
	DefaultBindAddress    = "127.0.0.1:8080"
	DefaultRepositoryRoot = ".data/go-lore/repos"
)

const DefaultDatabaseMigrationTimeoutSeconds = 120

const CIRunnerClaimsEnabledKey = "ci.runner_claims_enabled"

const ManagedMirrorsEnabledKey = "mirroring.enabled"
const WebhookDeliveryEnabledKey = "webhooks.delivery_enabled"
const AllowInvitationRegistrationKey = "authentication.allow_invitation_registration"

const MirrorCommitReplayKey = "labs.mirror_commit_replay"

const (
	AllowLoreDeviceApprovalKey      = "authentication.allow_lore_device_approval"
	AllowUserPublicVisibilityKey    = "repositories.allow_user_public_visibility"
	AllowUserRepositoryCreationKey  = "repositories.allow_user_creation"
	AllowUserAccessGroupCreationKey = "teams.allow_user_access_group_creation"
	AllowUserTeamCreationKey        = "teams.allow_user_team_creation"
)

const RequireMergeHeadRevisionKey = "repositories.require_merge_head_revision"

const ConfigurationAuditRetentionDaysKey = "logging.configuration_audit_retention_days"
const RepositoryAuditRetentionDaysKey = "logging.repository_audit_retention_days"

const LandingModeKey = "instance.landing_mode"
const LandingMarkdownKey = "instance.landing_markdown"

const OverviewTrafficRepositoriesKey = "metrics.overview_traffic_repositories"

var landingModes = []string{"sign_in", "product_showcase", "explore_repositories", "custom_markdown"}

var repositoryVisibilityChoices = []string{"private", "public"}
var operationalLogFormats = []string{"text", "json"}

// Schema is the table of settings consumed by SourceLab. All keys belong to
// this schema, and are generated, reconciled, validated, and surfaced to
// administrators by the manager. Defaults specific to the official container
// are still built-in defaults, not environment overrides.
var Schema = slices.Concat([]Setting{
	{Key: ReadOnlyModeKey, Label: "Read-only mode", Description: "Block repository and collaboration writes and pause their workers. Authorized reads and sign-in remain available. Restart to close existing native sessions and apply the change.", Default: false, Editable: true, Restart: true, Env: []string{"SOURCELAB_READ_ONLY"}},
	{Key: "instance.name", Label: "Instance name", Description: "Display name for the SourceLab instance.", Constraints: "1–120 UTF-8 bytes", Default: "SourceLab", Env: []string{"SOURCELAB_INSTANCE_NAME"}, Editable: true, Validate: validateInstanceName},
	{Key: SchemeKey, Label: "Default color scheme", Description: "Use the visitor’s system preference or select a fixed light or dark variant.", Default: "system", Editable: true, Choices: []string{"system", "light", "dark"}, Validate: oneOf("system", "light", "dark")},
	{Key: MotionKey, Label: "Default animations", Description: "Motion level for the web interface. Disabled turns off motion for everyone. System reduced motion always takes precedence over full motion.", Default: "full", Editable: true, Choices: []string{"full", "reduced", "disabled"}, Validate: oneOf("full", "reduced", "disabled")},
	{Key: MotionOverrideKey, Label: "Allow animation preferences", Description: "Allow signed-in users to choose a motion level unless animations are disabled instance-wide.", Default: true, Editable: true},
	{Key: ThemeCatalogKey, Label: "Theme catalog", Description: "Theme choices and visual tokens. Manage these in Appearance → Themes.", Constraints: "Up to 32 custom themes and 48 KiB of validated JSON.", Default: defaultCatalog, Editable: true, Validate: validateThemes},
	{Key: LandingModeKey, Label: "Unauthenticated landing page", Description: "Choose what visitors see at the root URL. Signed-in users go to their dashboard. Required authentication or policy acceptance takes precedence.", Default: "sign_in", Choices: landingModes, Editable: true, Validate: oneOf(landingModes...)},
	{Key: LandingMarkdownKey, Label: "Custom landing Markdown", Description: "Public content for Custom Markdown mode. Leave blank to show sign-in. Do not include secrets.", Constraints: "Up to 16 KiB of valid UTF-8 Markdown.", Default: "", Editable: true, Validate: validatePublicMarkdown},
	{Key: IconKey, Label: "Instance icon", Description: "Custom icon for the site, browser tab, and installed web app. Empty restores the SourceLab icon.", Constraints: "PNG or JPEG base64 data URI; at most 64 KiB and 512 × 512 pixels.", Default: "", Env: []string{"SOURCELAB_INSTANCE_ICON"}, Editable: true, Validate: validateIcon},
	{Key: "server.bind_address", Label: "HTTP listen address", Description: "IP address or hostname and TCP port for SourceLab's web and API server.", Constraints: "Host and port; use [address]:port for IPv6. Port 0 selects an available port.", Default: DefaultBindAddress, ContainerDefault: "0.0.0.0:8080", Env: []string{"SOURCELAB_GO_ADDR", "SOURCELAB_API_BIND"}, Restart: true, Editable: true, Validate: validateBind},
	{Key: "server.public_url", Label: "Public web URL", Description: "Externally reachable URL. Also supplies defaults for cookie security and advertised Lore authentication URLs. Empty derives local Lore endpoints from the listener.", Constraints: "An HTTP(S) URL or empty for local development.", Default: "", ContainerDefault: "http://localhost:8080", Env: []string{"SOURCELAB_PUBLIC_URL"}, Restart: true, Editable: true, Validate: validateHTTPURL},
	{Key: "server.web_directory", Label: "Frontend assets directory", Description: "Directory containing the compiled web application. Empty runs the API without static frontend assets.", Default: "", ContainerDefault: "/opt/sourcelab/web", Env: []string{"SOURCELAB_WEB_DIR", "SOURCELAB_STATIC_ASSETS_PATH"}, Restart: true, DeploymentReason: "SourceLab loads its web assets from this directory at startup. A wrong path can take the web interface offline."},
	{Key: "database.url", Label: "Database URL", Description: "Database connection string. It can include credentials; prefer a mounted secret file for passwords.", Constraints: "SQLite, PostgreSQL, MySQL, or MariaDB URL.", Default: store.DefaultDatabaseURL, ContainerDefault: "sqlite:///data/sourcelab.db?mode=rwc", Env: []string{"SOURCELAB_DATABASE_URL"}, Restart: true, Sensitive: true, Validate: validateDatabaseURL, SecretFileKey: "database.url_file"},
	{Key: "database.url_file", Label: "Database URL secret file", Description: "Optional mounted file containing the entire database URL.", Default: "", Restart: true, Sensitive: true},
	{Key: "database.migration_timeout_seconds", Label: "Database migration timeout", Description: "Maximum time for schema changes and the administrator bootstrap check after connecting to the database.", Constraints: "1–1800 seconds.", Default: int64(DefaultDatabaseMigrationTimeoutSeconds), Env: []string{"SOURCELAB_DATABASE_MIGRATION_TIMEOUT_SECONDS"}, Restart: true, Editable: true, Validate: integerRange(1, 1800)},

	{Key: "lore.cli_binary", Label: "Lore CLI", Description: "Path or PATH-resolved name of the official Lore client. Empty resolves lore on PATH.", Default: "", ContainerDefault: "/usr/local/bin/lore", Env: []string{"SOURCELAB_LORE_BIN", "SOURCELAB_LORE_CLI_BINARY"}, Restart: true, DeploymentReason: "This selects an executable on the host. Manage the binary and its path together when deploying SourceLab."},
	{Key: "lore.server_binary", Label: "Lore server binary", Description: "Path or PATH-resolved name of the official, unmodified Lore server.", Default: loreserver.DefaultBinary, ContainerDefault: "/usr/local/bin/loreserver", Env: []string{"SOURCELAB_LORE_SERVER_BINARY", "SOURCELAB_LORE_SERVER_BIN"}, Restart: true, DeploymentReason: "This selects the executable SourceLab starts for native Lore. A missing or incompatible binary can prevent startup."},
	{Key: "lore.data_root", Label: "Lore data directory", Description: "Directory for managed Lore state, stores and internal TLS material.", Default: ".data/lore", ContainerDefault: "/data/lore", Env: []string{"SOURCELAB_LORE_DATA_ROOT", "SOURCELAB_LORE_SERVER_DATA_ROOT"}, Restart: true, DeploymentReason: "This points to the native Lore store. Changing it switches stores; it does not move repository data.", Validate: validateNotEmpty},
	{Key: "lore.environment", Label: "Lore configuration environment", Description: "Name of the generated Lore environment overlay.", Constraints: "ASCII letters, digits, underscores and hyphens only.", Default: loreserver.DefaultEnvironment, Env: []string{"SOURCELAB_LORE_ENV"}, Restart: true, DeploymentReason: "This selects the native Lore server environment and must match how the service is deployed.", Validate: validateLoreEnvironment},
	{Key: "lore.public_url", Label: "Public Lore URL", Description: "Advertised native repository endpoint. Use lores:// for native transport TLS. Empty derives a URL from the public web host and native Lore port.", Constraints: "A lore://, lores://, http:// or https:// URL, or empty.", Default: "", ContainerDefault: "lores://localhost:41337", Env: []string{"SOURCELAB_LORE_PUBLIC_URL"}, Restart: true, Editable: true, Validate: validateLoreURL},
	{Key: "lore.bind_host", Label: "Lore listen host", Description: "Listen host for the supervised Lore server. Public listeners still require SourceLab authorization.", Constraints: "An IP address or DNS hostname, not a URL or a host:port pair.", Default: "127.0.0.1", ContainerDefault: "0.0.0.0", Env: []string{"SOURCELAB_LORE_BIND_HOST"}, Restart: true, Editable: true, Validate: validateBindHost},
	{Key: "lore.port", Label: "Lore native port", Description: "Native Lore TCP (gRPC) and UDP (QUIC) port.", Constraints: "1–65535", Default: int64(loreserver.DefaultPort), Env: []string{"SOURCELAB_LORE_PORT"}, Restart: true, Editable: true, Validate: integerRange(1, 65535)},
	{Key: "lore.health_port", Label: "Lore health port", Description: "TCP listener for the upstream Lore health endpoint.", Constraints: "1–65535", Default: int64(loreserver.DefaultHealthPort), Env: []string{"SOURCELAB_LORE_HEALTH_PORT"}, Restart: true, Editable: true, Validate: integerRange(1, 65535)},
	{Key: "lore.expected_version", Label: "Expected Lore version", Description: "Version the official Lore server must report. Empty follows the official version pinned by the running SourceLab build across upgrades.", Default: "", Env: []string{"SOURCELAB_LORE_EXPECTED_VERSION"}, Restart: true, DeploymentReason: "This is checked against the installed Lore binary at startup. Set it alongside upgrades to the binary."},
	{Key: "lore.shutdown_grace_seconds", Label: "Lore shutdown grace period", Description: "Maximum wait for graceful Lore shutdown before forcing termination. Zero derives a 35-second budget from the shutdown stages.", Constraints: "0–2147483647 seconds.", Default: int64(0), Env: []string{"SOURCELAB_LORE_SHUTDOWN_GRACE_SECONDS"}, Restart: true, Editable: true, Validate: integerRange(0, 2147483647)},

	{Key: "security.allowed_origins", Label: "Allowed web origins", Description: "Origins permitted for state-changing browser requests. Empty uses the public web URL. Keep this list restricted to trusted SourceLab frontends.", Constraints: "Array of HTTP(S) URLs with no path, query, fragment, or credentials.", Default: []string{}, Env: []string{"SOURCELAB_ALLOWED_ORIGINS"}, Restart: true, DeploymentReason: "These origins control which browser sites can make changes. A wrong list can block sign-in and saves, including recovery through this page.", Validate: validateOrigins},
	{Key: "security.signing_key_directory", Label: "Signing key directory", Description: "Directory for the generated Lore signing key if no explicit signing key path is configured. Existing Docker paths stay at /data.", Default: ".data", ContainerDefault: "/data", Env: []string{"SOURCELAB_DATA_DIR"}, Restart: true, DeploymentReason: "This locates the key used to sign Lore credentials. Pointing it at a different directory can invalidate existing credentials.", Validate: validateNotEmpty},
	{Key: "security.signing_key_file", Label: "Lore signing key path", Description: "Persistent RSA key path. When no inline or mounted secret is configured, SourceLab loads this file or creates it if absent. Empty uses signing_key_directory/lore-signing-key.pem.", Default: "", ContainerDefault: "/data/lore-signing-key.pem", Env: []string{"SOURCELAB_LORE_SIGNING_KEY_FILE"}, Restart: true, Sensitive: true},
	{Key: "security.totp_encryption_key", Label: "Browser TOTP encryption key", Description: "Stable independent key for browser authenticator secrets. Empty disables new enrollments, not existing second-factor checks.", Constraints: "64 hexadecimal characters, or empty.", Default: "", Env: []string{"SOURCELAB_TOTP_ENCRYPTION_KEY"}, Sensitive: true, Restart: true, SecretFileKey: "security.totp_encryption_key_file", Validate: validateTOTPEncryptionKey},
	{Key: "security.totp_encryption_key_file", Label: "Browser TOTP encryption key file", Description: "Read-only mounted TOTP encryption key. Preserve across restores and share with serving replicas.", Default: "", Sensitive: true, Restart: true},
	{Key: "security.signing_key_pem", Label: "Lore private signing key", Description: "RSA private key in PEM form. Empty uses the persistent key path; prefer a read-only mounted secret over inline PEM.", Default: "", Env: []string{"SOURCELAB_LORE_SIGNING_KEY"}, Restart: true, Sensitive: true, SecretFileKey: "security.signing_key_secret_file", Validate: validateSigningPEM},
	{Key: "security.signing_key_secret_file", Label: "Private key secret file", Description: "Optional externally managed, read-only PEM file. Unlike signing_key_file, SourceLab never creates this file.", Default: "", Env: []string{"SOURCELAB_LORE_SIGNING_KEY_SECRET_FILE"}, Restart: true, Sensitive: true},
	{Key: "security.legacy_jwt_secret", Label: "Legacy Lore token secret", Description: "Signing secret for the legacy token format. Empty generates a temporary per-process secret.", Default: "", Env: []string{"SOURCELAB_LORE_JWT_SECRET"}, Restart: true, Sensitive: true, SecretFileKey: "security.legacy_jwt_secret_file"},
	{Key: "security.legacy_jwt_secret_file", Label: "Legacy token secret file", Description: "Optional mounted file containing the legacy Lore token secret.", Default: "", Restart: true, Sensitive: true},

	{Key: "security.lore_tls_cert_file", Label: "Lore transport certificate", Description: "Operator-provided certificate for Lore TCP/QUIC TLS. Must be supplied together with the matching private key.", Default: "", Env: []string{"SOURCELAB_LORE_TLS_CERT_FILE"}, Restart: true, DeploymentReason: "The certificate must match a private key mounted on the server. A mismatch can prevent native Lore connections."},
	{Key: "security.lore_tls_key_file", Label: "Lore transport private key", Description: "Mounted private-key file for the Lore transport certificate.", Default: "", Env: []string{"SOURCELAB_LORE_TLS_KEY_FILE"}, Restart: true, Sensitive: true},
	{Key: "security.lore_tls_chain_file", Label: "Lore certificate chain", Description: "Optional certificate chain file associated with the Lore transport certificate.", Default: "", Env: []string{"SOURCELAB_LORE_TLS_CHAIN_FILE"}, Restart: true, DeploymentReason: "The chain must match the deployed Lore certificate. An incomplete or incorrect chain can prevent clients from trusting it."},
	{Key: "security.lore_tls_directory", Label: "Generated Lore TLS directory", Description: "Stores generated native Lore transport certificates. Empty uses the tls subdirectory under lore.data_root.", Default: "", ContainerDefault: "/data/lore/tls", Env: []string{"SOURCELAB_LORE_TLS_DIR"}, Restart: true, DeploymentReason: "This is where SourceLab stores generated Lore certificates. Configure it alongside the deployment’s persistent storage."},
	{Key: "security.lore_tls_generate", Label: "Generate Lore TLS certificates", Description: "Controls generation of a native Lore transport certificate if no operator certificate was supplied. Auto generates for a lores:// endpoint.", Constraints: "auto, true, or false (quoted strings).", Default: "auto", ContainerDefault: "true", Env: []string{"SOURCELAB_LORE_TLS_GENERATE"}, Restart: true, DeploymentReason: "Changing certificate generation can change how native Lore clients establish trust. Configure it together with the native endpoint and certificates.", Validate: oneOf("auto", "true", "false"), ParseEnv: parseTLSMode},
	{Key: "security.lore_tls_insecure", Label: "Allow insecure Lore transport", Description: "Development-only opt-in for advertising lores:// with no certificate. Explicit certificate validation is still required when a certificate is used.", Default: false, Env: []string{"SOURCELAB_LORE_TLS_INSECURE"}, Restart: true, DeploymentReason: "This development-only setting changes native transport protection and must be enabled explicitly on the host."},
	{Key: "security.internal_tls_mode", Label: "Internal TLS mode", Description: "Use managed certificates for loopback HTTPS Lore authentication, or provide cert, key and CA files in manual mode.", Constraints: "auto or manual.", Default: "auto", Env: []string{"SOURCELAB_INTERNAL_TLS_MODE"}, Restart: true, DeploymentReason: "This changes how the supervised Lore process trusts the internal authentication endpoint. A mismatch can break native sign-in.", Validate: oneOf("auto", "manual")},
	{Key: "security.internal_tls_cert_file", Label: "Internal TLS certificate", Description: "Certificate file for manual internal TLS mode.", Default: "", Env: []string{"SOURCELAB_INTERNAL_TLS_CERT_FILE"}, Restart: true, DeploymentReason: "This certificate must match the mounted internal private key and the name being served. A mismatch can break native sign-in."},
	{Key: "security.internal_tls_key_file", Label: "Internal TLS private key", Description: "Mounted private-key file for manual internal TLS mode.", Default: "", Env: []string{"SOURCELAB_INTERNAL_TLS_KEY_FILE"}, Restart: true, Sensitive: true},
	{Key: "security.internal_tls_ca_file", Label: "Internal TLS trust anchor", Description: "Mounted CA certificate file for manual internal TLS mode.", Default: "", Env: []string{"SOURCELAB_INTERNAL_TLS_CA_FILE"}, Restart: true, DeploymentReason: "This certificate authority determines which internal authentication certificate Lore trusts. The wrong trust anchor can break native sign-in."},
	{Key: "security.system_ca_file", Label: "System CA bundle", Description: "System trust bundle combined with the internal TLS trust anchor for the supervised Lore process.", Default: "/etc/ssl/certs/ca-certificates.crt", Env: []string{"SSL_CERT_FILE"}, Restart: true, DeploymentReason: "This file supplies the supervised Lore process’s system trust roots. Manage it alongside the host or container’s certificates.", Validate: validateNotEmpty},

	{Key: "authentication.allow_public_registration", Label: "Public registration", Description: "Allow self-service accounts to register. Keep enabled until the first administrator account is created.", Default: true, Env: []string{"SOURCELAB_ALLOW_PUBLIC_REGISTRATION"}, Editable: true},
	minimumPasswordLengthSetting(),
	registrationWelcomeSetting(),
	{Key: AllowInvitationRegistrationKey, Label: "Registration invitations", Description: "Allow administrators to issue single-use account invitations. Disable Public registration to require an invitation for every new self-service account. Existing accounts, external sign-in, and Team invitations are unaffected.", Default: false, Env: []string{"SOURCELAB_ALLOW_INVITATION_REGISTRATION"}, Editable: true},
	{Key: RegistrationInvitationLifetimeKey, Label: "Registration invitation lifetime",
		Description: "Time before a new account registration code expires. Existing codes keep their original expiry. Team and access group invitations are configured separately.",
		Constraints: "1–720 hours (up to 30 days).", Default: defaultRegistrationInvitationHours, Env: []string{"SOURCELAB_REGISTRATION_INVITATION_LIFETIME_HOURS"},
		Editable: true, Validate: integerRange(1, maxInvitationLifetimeHours)},
	{Key: "authentication.require_authentication", Label: "Require authentication", Description: "Require a session to browse the instance. Sign-in, registration, health and native Lore authentication endpoints stay reachable.", Default: false, Env: []string{"SOURCELAB_REQUIRE_AUTHENTICATION"}, Editable: true},
	webSessionLifetimeSetting(),
	{Key: WebPasskeysEnabledKey, Label: "Browser passkeys", Description: "Allow local accounts to enroll and sign in with verified WebAuthn passkeys on the configured HTTPS public URL. Existing authenticator requirements remain in effect. Does not change native Lore or external identity provider login.", Default: false, Editable: true, Env: []string{"SOURCELAB_WEB_PASSKEYS_ENABLED"}},
	{Key: "authentication.login_trusted_proxies", Label: "Trusted login proxies", Description: "Use forwarded client addresses for login throttling only when the direct connection comes from one of these trusted reverse proxies. Empty trusts only the connection address.", Constraints: "Up to 16 literal proxy IP addresses; no hostnames, ports, or CIDR ranges.", Default: []string{}, Env: []string{"SOURCELAB_LOGIN_TRUSTED_PROXIES"}, Restart: true, DeploymentReason: "A trusted proxy can set the client address used for login rate limiting. Only configure proxies you control that replace or safely append the forwarding header.", Validate: func(v any) error { _, err := clientip.TrustedProxies(v.([]string)); return err }},
	{Key: "authentication.lore_discovery_issuer", Label: "Lore discovery issuer", Description: "Reachable URL for native OIDC discovery. Empty uses the public web URL.", Constraints: "An HTTP(S) URL or empty.", Default: "", Env: []string{"SOURCELAB_LORE_AUTH_DISCOVERY_ISSUER"}, Restart: true, DeploymentReason: "The advertised issuer must match your native clients and identity setup. A mismatch can break Lore sign-in.", Validate: validateHTTPURL},
	{Key: "authentication.lore_signing_issuer", Label: "Lore token issuer", Description: "Issuer claim written to SourceLab-issued Lore tokens and accepted alongside discovery. Empty uses the public web URL.", Constraints: "An HTTP(S) URL or empty.", Default: "", Env: []string{"SOURCELAB_LORE_AUTH_ISSUER", "SOURCELAB_LORE_JWT_ISSUER"}, Restart: true, DeploymentReason: "This controls the issuer on Lore credentials. Changing it can invalidate credentials or cause Lore to reject them.", Validate: validateHTTPURL},
	{Key: "authentication.lore_auth_url", Label: "Lore authorization URL", Description: "Advertised SourceLab URL for Lore permission callbacks. Empty uses the public web URL.", Constraints: "An HTTP(S) URL or empty.", Default: "", Env: []string{"SOURCELAB_LORE_AUTH_URL"}, Restart: true, DeploymentReason: "Native clients use this endpoint to authenticate. It must match the reachable authentication service and its certificate.", Validate: validateHTTPURL},
	{Key: "authentication.lore_jwks_url", Label: "Lore signing-key endpoint", Description: "Public JWKS endpoint the Lore server uses to verify SourceLab tokens. Empty uses the standard path on the public web URL.", Constraints: "An HTTP(S) URL or empty.", Default: "", Env: []string{"SOURCELAB_LORE_AUTH_JWKS_URL", "SOURCELAB_LORE_JWKS_URL"}, Restart: true, DeploymentReason: "Lore uses this URL to fetch the public keys that verify credentials. An unreachable or mismatched endpoint can break sign-in.", Validate: validateHTTPURL},
	{Key: AllowLoreDeviceApprovalKey, Label: "Allow Lore device sign-in", Description: "Allow new native Lore browser-approved sign-ins, including starting, approving, and redeeming requests. Already-issued credentials are not revoked when disabled.", Default: true, Editable: true, Env: []string{"SOURCELAB_ALLOW_LORE_DEVICE_APPROVAL"}},
	loreDeviceCredentialLifetimeSetting(),
	{Key: RepositoryTokenMaxDaysKey, Label: "Maximum repository Lore token lifetime", Description: "Maximum lifetime in days for newly issued repository-scoped read and mirror-write Lore access tokens. Existing tokens and other credential types are unchanged.", Constraints: "1–365 days.", Default: DefaultRepositoryTokenMaxDays, Env: []string{"SOURCELAB_REPOSITORY_TOKEN_MAX_DAYS"}, Editable: true, Validate: integerRange(1, DefaultRepositoryTokenMaxDays)},
	{Key: "authentication.lore_oidc_client_id", Label: "Lore OIDC client ID", Description: "OIDC client identifier advertised in the SourceLab discovery document and managed Lore server.", Default: "sourcelab", Env: []string{"SOURCELAB_LORE_AUTH_OIDC_CLIENT_ID"}, Restart: true, DeploymentReason: "This identifier must match the registered application at your identity provider.", Validate: validateNotEmpty},
	{Key: "authentication.lore_audience", Label: "Lore token audiences", Description: "JWT audiences minted and accepted for native Lore authentication.", Constraints: "Non-empty array of non-empty strings.", Default: []string{"lore"}, Env: []string{"SOURCELAB_LORE_AUTH_AUDIENCE", "SOURCELAB_LORE_JWT_AUDIENCE"}, Restart: true, DeploymentReason: "The audience must agree between SourceLab’s issued credentials and Lore’s verifier. A mismatch can make credentials unusable.", Validate: validateAudiences},

	{Key: "repositories.root", Label: "Workspace repository directory", Description: "Persistent root for SourceLab-managed repository content. Pointing it elsewhere does not move existing repositories.", Default: DefaultRepositoryRoot, ContainerDefault: "/data/repos", Env: []string{"SOURCELAB_LORE_REPO_ROOT", "SOURCELAB_REPOSITORY_ROOT"}, NativeEnv: []string{"SOURCELAB_LORE_DATA_ROOT"}, Restart: true, DeploymentReason: "This locates the managed workspaces. Changing it does not move them, and a wrong path can make repository content unavailable.", Validate: validateNotEmpty},
	{Key: AllowUserAccessGroupCreationKey, Label: "Allow users to create access groups", Description: "Allow eligible team owners to create access groups inside their teams. When disabled, only instance administrators who also own the team can create access groups. Existing access groups and their management are unaffected.", Default: true, Editable: true, Env: []string{"SOURCELAB_ALLOW_USER_ACCESS_GROUP_CREATION", "SOURCELAB_ALLOW_USER_TEAM_CREATION"}},
	{Key: AllowUserTeamCreationKey, Label: "Allow users to create teams", Description: "Allow users to create top-level teams. When disabled, only instance administrators can create teams. Existing teams, personal workspaces and creation of access groups inside teams are unaffected.", Default: true, Editable: true, Env: []string{"SOURCELAB_ALLOW_USER_TOP_LEVEL_TEAM_CREATION"}},
	{Key: TeamInvitationLifetimeKey, Label: "Team invitation lifetime",
		Description: "Time after sending before a new Team or access group invitation expires. Saved invitations keep their original expiry. This does not change account registration invitations.",
		Constraints: "1–720 hours (up to 30 days).", Default: defaultTeamInvitationHours, Env: []string{"SOURCELAB_TEAM_INVITATION_LIFETIME_HOURS"},
		Editable: true, Validate: integerRange(1, maxInvitationLifetimeHours)},
	{Key: MarkdownEmbedsEnabledKey, Label: "Enable embedded content", Description: "Allow users to embed content from selected providers in Markdown. Each viewer must choose to load it. Third-party providers may run scripts in isolated frames and collect visitor data.", Default: false, Editable: true, Env: []string{"SOURCELAB_MARKDOWN_EMBEDS_ENABLED"}},
	{Key: MarkdownYouTubeEnabledKey, Label: "YouTube", Description: "Allow embedded videos from YouTube’s privacy-enhanced player. YouTube receives the visitor’s IP address and the instance origin when a viewer chooses to load a video.", Default: false, Editable: true, Env: []string{"SOURCELAB_MARKDOWN_YOUTUBE_ENABLED"}},
	{Key: MarkdownFigmaEnabledKey, Label: "Figma", Description: "Allow sandboxed Figma designs, boards and prototypes. Figma receives the visitor’s IP address when a viewer chooses to load a file. Existing Figma sharing permissions still apply.", Default: false, Editable: true, Env: []string{"SOURCELAB_MARKDOWN_FIGMA_ENABLED"}},
	{Key: AllowUserRepositoryCreationKey, Label: "Allow users to create repositories", Description: "Allow eligible users to create repositories through SourceLab and native Lore. When disabled, only instance administrators can create them; existing access and project permissions still apply. Existing repositories are unaffected.", Default: true, Editable: true, Env: []string{"SOURCELAB_ALLOW_USER_REPOSITORY_CREATION"}},
	{Key: AllowManagedRepositoryDeletionKey, Label: "Allow repository deletion through SourceLab", Description: "Allow authorized repository administrators to delete repositories through SourceLab’s website and API. When disabled, those deletion requests are blocked. Archiving and native Lore administrative commands are unchanged.", Default: true, Editable: true, Env: []string{"SOURCELAB_ALLOW_MANAGED_REPOSITORY_DELETION"}},
	{Key: AllowUserPublicVisibilityKey, Label: "Allow users to make repositories public", Description: "When disabled, only instance administrators can create a public repository or change a private repository to public. Existing public repositories are unchanged.", Default: true, Editable: true, Env: []string{"SOURCELAB_ALLOW_USER_PUBLIC_VISIBILITY"}},
	repositoryWorkItemsPerPageSetting(),
	{Key: "repositories.default_visibility", Label: "Default repository visibility", Description: "Initial visibility for newly created repositories; existing repositories are unchanged.", Constraints: "public or private.", Default: "private", Env: []string{"SOURCELAB_DEFAULT_REPOSITORY_VISIBILITY"}, Editable: true, Choices: repositoryVisibilityChoices, Validate: oneOf(repositoryVisibilityChoices...)},
	{Key: DefaultRepositoryIssuesEnabledKey, Label: "Enable issues in new repositories",
		Description: "Choose whether new SourceLab-managed repositories start with issue tracking enabled. Existing repositories are unchanged, and repository administrators can still enable or disable issues in repository settings.",
		Default:     true, Editable: true, Env: []string{"SOURCELAB_DEFAULT_REPOSITORY_ISSUES_ENABLED"}},

	{Key: AllowNewIssuesKey, Label: "Allow new issues", Description: "Allow eligible users to submit new issues. Disabling this pauses intake across the instance without changing access to existing issues, comments or issue boards.", Default: true, Editable: true, Env: []string{"SOURCELAB_ALLOW_NEW_ISSUES"}},

	{Key: TeamRepositoryLimitKey, Label: "Managed repositories per Team", Description: "Limit new managed repositories across each shared Team. Team owners can set a stricter limit. Archived repositories and active reservations count; personal repositories, Team profiles and Wiki companions do not. Existing repositories are not removed.", Default: int64(0), Constraints: "0–100000 repositories per Team; 0 sets no instance limit.", Env: []string{"SOURCELAB_TEAM_REPOSITORY_LIMIT"}, Editable: true, Validate: integerRange(0, MaxTeamRepositoryLimit)},
	{Key: UserOwnedRepositoryLimitKey, Label: "User-owned managed repository limit", Description: "Limit how many SourceLab-managed repositories each account can own. Repositories in ordinary Team projects count; team-governed repositories and reserved Team profile repositories do not. Archived repositories and in-progress reservations count. This does not limit storage or repositories created directly on Lore.", Default: int64(0), Constraints: "0–100000 repositories per user; 0 is unlimited.", Env: []string{"SOURCELAB_USER_OWNED_REPOSITORY_LIMIT"}, Editable: true, Validate: integerRange(0, MaxUserOwnedRepositoryLimit)},

	{Key: PullMaxCommitsKey, Label: "Maximum source-only commits per pull request", Description: "When enabled, reject new pull request pins that include more revisions reachable from the source than from the target. Counts both parents of merges and excludes commits already reachable from the target. If Lore ancestry cannot be verified within the safety budget, SourceLab does not change the pins.", Constraints: "0–1000 commits; 0 disables the policy and ancestry checks.", Default: int64(0), Env: []string{"SOURCELAB_PULL_MAX_COMMITS"}, Editable: true, Validate: integerRange(0, MaxPullCommitLimit)},
	{Key: PullMaxComparisonVersionsKey, Label: "Maximum diff versions per pull request", Description: "Prevent a pull request from recording a new comparison after it reaches this limit, including mirror resolution pull requests. Existing pins, reviews and versions remain intact. For pull requests created before version tracking, the one recorded baseline counts as one version.", Constraints: "0–100000 versions; 0 does not restrict updates.", Default: int64(0), Env: []string{"SOURCELAB_PULL_MAX_DIFF_VERSIONS"}, Editable: true, Validate: integerRange(0, MaxPullComparisonVersionLimit)},
	{Key: MinimumWebMergeApprovalsKey, Label: "Minimum approvals for SourceLab merges", Description: "Instance-wide floor for independent approvals on web and queued pull request merges. Teams and repositories may increase it, but cannot lower it. Native Lore pushes are governed separately by native branch protection.", Constraints: "0–20 approvals; 0 sets no instance-wide floor.", Default: int64(0), Env: []string{"SOURCELAB_MINIMUM_WEB_MERGE_APPROVALS"}, Editable: true, Validate: integerRange(0, MaxWebMergeApprovals)},
	{Key: RequiredWebMergeChecksKey, Label: "Required external checks for SourceLab merges", Description: "Every named check must report success for the pinned source revision. Team and repository policies can add requirements but cannot remove these. Direct native Lore pushes are governed separately.", Constraints: "Up to 20 unique lowercase revision status contexts.", Default: []string{}, Editable: true, Env: []string{"SOURCELAB_REQUIRED_WEB_MERGE_CHECKS"}, Validate: validateRequiredWebMergeChecks},
	{Key: RequireMergeHeadRevisionKey, Label: "Require expected source revision for pull request merges", Description: "Require direct pull request merge requests to send the exact reviewed Lore source revision. Stale revisions are always rejected when supplied. The browser and background merge queue already send revision pins. Native Lore operations are unchanged.", Default: false, Editable: true, Env: []string{"SOURCELAB_REQUIRE_MERGE_HEAD_REVISION"}},
	{Key: RequireRefreshedSourceApprovalKey, Label: "Require fresh approval after source revision changes", Description: "After a pull request source revision is refreshed, require approvals to match the reviewed revision. Teams and repositories cannot waive this requirement. Does not require approvals when the configured minimum is zero, or affect direct native Lore pushes.", Default: false, Editable: true, Env: []string{"SOURCELAB_REQUIRE_REFRESHED_SOURCE_APPROVAL"}},
	{Key: RequireResolvedMergeThreadsKey, Label: "Require resolved pull request discussions", Description: "Block SourceLab merges until every published inline review discussion is resolved. Teams and repositories cannot opt out. Native Lore operations are unchanged.", Default: false, Editable: true, Env: []string{"SOURCELAB_REQUIRE_RESOLVED_MERGE_THREADS"}},
	{Key: RetainMergeSourceBranchKey, Label: "Keep source branches after pull request merges", Description: "Disallow the optional source branch deletion attached to a SourceLab merge. Teams and repositories cannot waive this rule. Manually archiving a branch remains a separate action.", Default: false, Editable: true, Env: []string{"SOURCELAB_RETAIN_MERGE_SOURCE_BRANCH"}},
	{Key: RequireCodeOwnerApprovalKey, Label: "Require Code Owner approvals", Description: "Require a current Code Owner approval for every applicable rule before SourceLab publishes a pull request merge. Teams and repositories cannot opt out. Native Lore operations are unchanged.", Default: false, Editable: true, Env: []string{"SOURCELAB_REQUIRE_CODE_OWNER_APPROVAL"}},

	{Key: DiffMaxPatchBytesKey, Label: "Maximum web diff patch bytes per file", Description: "Omit the text patch when a file exceeds this UTF-8 byte limit; its name and change counts remain visible. Applies to comparisons, pull request Changes and commit diffs, not native Lore operations.", Default: int64(0), Constraints: "0–16777216 bytes; 0 adds no display limit.", Env: []string{"SOURCELAB_DIFF_MAX_PATCH_BYTES"}, Editable: true, Validate: integerRange(0, MaxDiffDisplayLimit)},
	{Key: DiffMaxFilesKey, Label: "Maximum files shown per web diff", Description: "Limit files shown in comparisons, pull request Changes and commit diffs. Overall counts still cover the entire comparison. Does not limit what a branch or merge can change.", Default: int64(0), Constraints: "0–16777216 files; 0 adds no display limit.", Env: []string{"SOURCELAB_DIFF_MAX_FILES"}, Editable: true, Validate: integerRange(0, MaxDiffDisplayLimit)},
	{Key: DiffMaxLinesKey, Label: "Maximum text patch lines per web diff", Description: "Budget for text patch lines across files shown in comparisons, pull request Changes and commit diffs, including patch headers and context. Omit complete text patches that do not fit the remaining budget.", Default: int64(0), Constraints: "0–16777216 lines; 0 adds no display limit.", Env: []string{"SOURCELAB_DIFF_MAX_LINES"}, Editable: true, Validate: integerRange(0, MaxDiffDisplayLimit)},
	{Key: SnapshotMaxBytesKey, Label: "ZIP snapshot tracked bytes", Description: "Maximum tracked file bytes in a pinned branch or release ZIP. Raising this does not change repository storage or native downloads.", Constraints: "1–68719476736 bytes (64 GiB).", Default: DefaultSnapshotMaxBytes, Env: []string{"SOURCELAB_SNAPSHOT_MAX_BYTES"}, Editable: true, Validate: integerRange(1, 64<<30)},
	{Key: SnapshotMaxPathsKey, Label: "ZIP snapshot paths", Description: "Maximum file and directory paths in a pinned branch or release ZIP, including implicit directories.", Constraints: "1–262144 paths.", Default: DefaultSnapshotMaxPaths, Env: []string{"SOURCELAB_SNAPSHOT_MAX_PATHS"}, Editable: true, Validate: integerRange(1, 256<<10)},
	{Key: SnapshotTimeoutKey, Label: "ZIP snapshot preparation timeout", Description: "Time budget to read, verify, and stage a pinned branch or release ZIP before sending it. Configure the reverse proxy to allow this preparation time.", Constraints: "30–3600 seconds.", Default: DefaultSnapshotTimeout, Env: []string{"SOURCELAB_SNAPSHOT_TIMEOUT_SECONDS"}, Editable: true, Validate: integerRange(30, 3600)},

	{Key: MirrorCommitReplayKey, Label: "Mirror commit replay",
		Description: "Experimental. Allow repository admins to replay up to 64 pending linear commits on one-way Git mappings. Replay is slower and uses more network, CPU and temporary disk than snapshot sync. Start with matching files in Git and Lore; Lore-to-Git can also start from an empty Git branch.",
		Default:     false, Editable: true, Env: []string{"SOURCELAB_LABS_MIRROR_COMMIT_REPLAY"}},

	{Key: CIRunnerClaimsEnabledKey, Label: "Allow runners to claim new CI work", Description: "Pause new assignments for SourceLab-managed pipelines and revision checks. Queued work is retained and existing leases can finish or be cancelled. External integrations and native Lore are unaffected.", Default: true, Editable: true, Env: []string{"SOURCELAB_CI_RUNNER_CLAIMS_ENABLED"}},

	{Key: WebhookDeliveryEnabledKey, Label: "Allow outbound webhook delivery", Description: "Pause sending repository, Team and system webhooks without deleting destinations or saved attempts. Events can still be queued within existing limits. Requests already started may finish.", Default: true, Editable: true, Env: []string{"SOURCELAB_WEBHOOK_DELIVERY_ENABLED"}},

	{Key: ManagedMirrorsEnabledKey, Label: "Allow managed repository mirroring", Description: "Allow SourceLab to schedule and run managed Git and Lore mirrors in either direction. Turning this off pauses schedules without deleting mappings, credentials or pending work. Native pushes and external mirror services are unaffected.", Default: true, Editable: true, Env: []string{"SOURCELAB_MANAGED_MIRRORS_ENABLED"}},
	{Key: "mirroring.peer_manifest", Label: "Repository mirror peer manifest",
		Description: "Optional catalogue of approved Git and Lore peers. Save a TOML filename from the mirror-manifests folder next to the instance configuration to switch catalogues without restarting. Leave blank if you only use destinations set up under Repository settings → Mirrors.",
		Constraints: "In the browser: a .toml filename or blank. Absolute paths can only be set on the host.",
		Default:     "", Env: []string{"SOURCELAB_MIRROR_PEER_MANIFEST"}, Editable: true,
		Validate: func(v any) error { return mirrorconfig.ValidateSelection(v.(string)) },
		ValidateEdit: func(configPath string, v any) error {
			return mirrorconfig.ValidateWebSelection(configPath, v.(string))
		}},

	{Key: mirrorconfig.TrustedLoreOriginsKey, Label: "Trusted Lore mirror origins",
		Description: "Allow repository administrators to add Lore mirror destinations on these instances without separate approval. Only list instances whose advertised Lore services and network routes you trust. Removing an origin pauses self-service mirrors using it. Public Git HTTPS mirrors do not use this list.",
		Constraints: "One lores://host:port origin per entry, with no repository path or credentials.",
		Default:     []string{}, Editable: true, Validate: func(v any) error {
			return mirrorconfig.ValidateTrustedLoreOrigins(v.([]string))
		}},

	{Key: mirrorconfig.TrustedGitOriginsKey, Label: "Trusted private Git mirror origins",
		Description: "Allow repository administrators to use these exact Git or Git LFS HTTPS origins when they resolve to private network addresses. Enter only instances you trust. Changes apply immediately. Public destinations do not need to be listed.",
		Constraints: "One https://host or https://host:port origin per entry, with no repository path or credentials.",
		Default:     []string{}, Editable: true, Validate: func(v any) error {
			return mirrorconfig.ValidateTrustedGitOrigins(v.([]string))
		}},

	{Key: "features.background_pull_merges", Label: "Background pull request merges", Description: "Queue ordinary native Lore pull request merges so they can continue after the browser disconnects. Disabling stops new queue requests; existing jobs finish or reconcile without automatically repeating an uncertain push.", Default: false, Editable: true, Env: []string{"SOURCELAB_BACKGROUND_PULL_MERGES"}},

	{Key: OverviewTrafficRepositoriesKey, Label: "Repository overview traffic", Description: "Record aggregate web overview responses for selected repositories only. Empty disables recording.", Constraints: "Up to 128 lowercase SourceLab repository UUIDs. A restart is required.", Default: []string{}, Env: []string{"SOURCELAB_OVERVIEW_TRAFFIC_REPOSITORIES"}, Restart: true, DeploymentReason: "Select exact repositories in the instance configuration and restart every replica together.", Validate: func(v any) error { return overviewtraffic.ValidateRepositories(v.([]string)) }},
	{Key: "metrics.bind_address", Label: "Prometheus listen address", Description: "Private HTTP listener for GET /metrics. Empty disables metrics. A separate bearer token is required when enabled.", Constraints: "Literal loopback IP and TCP port, e.g. 127.0.0.1:9091 or [::1]:9091, or empty.", Default: "", Env: []string{"SOURCELAB_METRICS_BIND_ADDRESS"}, Restart: true, DeploymentReason: "The host and scraper must agree on the dedicated loopback listener. It is never exposed through the public web port.", Validate: func(v any) error { return metrics.ValidateBind(v.(string)) }},
	{Key: "metrics.bearer_token", Label: "Prometheus bearer token", Description: "Dedicated scrape credential with no SourceLab account permissions. Prefer a read-only mounted secret. Reload configuration after rotation.", Constraints: "32–128 ASCII letters, digits, hyphens, or underscores.", Default: "", Env: []string{"SOURCELAB_METRICS_TOKEN"}, Sensitive: true, SecretFileKey: "metrics.bearer_token_file", Validate: func(v any) error { return metrics.ValidateToken(v.(string)) }},
	{Key: "metrics.bearer_token_file", Label: "Prometheus bearer token file", Description: "Optional mounted file containing the dedicated scrape token. Reload configuration after changing the mounted secret.", Default: "", Sensitive: true},

	{Key: "logging.lore_otlp_endpoint", Label: "Lore telemetry collector", Description: "Optional OTLP endpoint for exporting Lore telemetry. Empty disables exporting; use a trusted collector.", Constraints: "An HTTP(S) URL or empty.", Default: "", Env: []string{"SOURCELAB_LORE_OTLP_ENDPOINT"}, Restart: true, DeploymentReason: "This forwards Lore telemetry to an external collector. Configure and verify the destination as part of the deployment.", Validate: validateHTTPURL},
	{Key: "logging.format", Label: "Operational log format", Description: "Output SourceLab lifecycle, backup, and mirror worker events as human-readable text or structured JSON. Lore and other command output are unchanged.", Constraints: "text or json.", Default: "text", Env: []string{"SOURCELAB_LOG_FORMAT"}, Editable: true, Choices: operationalLogFormats, Validate: oneOf(operationalLogFormats...)},
	{Key: ConfigurationAuditRetentionDaysKey, Label: "Configuration change history retention", Description: "Permanently deletes confirmed configuration history entries older than this many days. Zero keeps all entries. Pending and unconfirmed writes and all other logs are untouched.", Constraints: "0–3650 days; 0 retains history indefinitely.", Default: int64(0), Env: []string{"SOURCELAB_CONFIGURATION_AUDIT_RETENTION_DAYS"}, Editable: true, Validate: integerRange(0, 3650)},
	{Key: RepositoryAuditRetentionDaysKey, Label: "Repository audit history retention", Description: "Permanently deletes repository audit events older than this many days. Zero keeps all events. Configuration history, operational logs, and backup copies are not affected.", Constraints: "0–3650 days; 0 retains history indefinitely.", Default: int64(0), Env: []string{"SOURCELAB_REPOSITORY_AUDIT_RETENTION_DAYS"}, Editable: true, Validate: integerRange(0, 3650)},
	{Key: "logging.lore_otlp_queue_size", Label: "Lore telemetry queue size", Description: "Number of records allowed in the Lore telemetry export queue.", Constraints: "1–2147483647 records.", Default: int64(2048), Env: []string{"SOURCELAB_LORE_OTLP_QUEUE_SIZE"}, Restart: true, Editable: true, Validate: integerRange(1, 2147483647)},
	{Key: "logging.lore_otlp_timeout_millis", Label: "Lore telemetry timeout", Description: "Maximum wait for a single telemetry export attempt.", Constraints: "1–2147483647 milliseconds.", Default: int64(10000), Env: []string{"SOURCELAB_LORE_OTLP_TIMEOUT_MILLIS"}, Restart: true, Editable: true, Validate: integerRange(1, 2147483647)},
}, sharedLorePortSettings, loreStorageSettings, backupSettings, databaseBackupSettings, packageSettings, ciArtifactSettings(), registrySettings, previewPluginSettings(),
	webOIDCSettings(), smtpSettings(), registrationEmailSettings, webPolicySettings())

var dnsHost = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// schemaMigrations is the production registry of versioned file changes.
// Version 1 imports legacy database policy separately at server startup; no
// prior TOML version shipped. Add subsequent rename/removal steps here.
var schemaMigrations = []Migration{{
	Version: 2,
	Renames: map[string]string{
		"organisations.allow_user_team_creation": AllowUserAccessGroupCreationKey,
	},
	RetiredSections: []string{"organisations"},
}}

// DefaultValue returns one native schema default for legacy embedded adapters.
func DefaultValue(key string) any {
	for _, setting := range Schema {
		if setting.Key == key {
			return cloneValue(setting.Default)
		}
	}
	panic("unknown built-in configuration key: " + key)
}

var loreEnvironment = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func validateNotEmpty(v any) error {
	if strings.TrimSpace(v.(string)) == "" {
		return errors.New("must not be empty")
	}
	return nil
}

func validateInstanceName(v any) error {
	name := v.(string)
	if strings.TrimSpace(name) == "" || len(name) > 120 || strings.ContainsAny(name, "\r\n") {
		return errors.New("must be a single line of 1–120 UTF-8 bytes")
	}
	return nil
}

func validateLoreEnvironment(v any) error {
	if !loreEnvironment.MatchString(v.(string)) {
		return errors.New("must contain only letters, digits, underscores or hyphens")
	}
	return nil
}

func integerRange(low, high int64) func(any) error {
	return func(v any) error {
		n := v.(int64)
		if n < low || n > high {
			return fmt.Errorf("must be between %d and %d", low, high)
		}
		return nil
	}
}

func oneOf(values ...string) func(any) error {
	return func(v any) error {
		for _, value := range values {
			if value == v.(string) {
				return nil
			}
		}
		return fmt.Errorf("must be one of: %s", strings.Join(values, ", "))
	}
}

func validateBind(v any) error {
	host, port, err := net.SplitHostPort(v.(string))
	n, parseErr := strconv.Atoi(port)
	if err != nil || parseErr != nil || n < 0 || n > 65535 {
		return errors.New("must be a host and TCP port between 0 and 65535")
	}
	if host != "" {
		return validateBindHost(host)
	}
	return nil
}

func validateBindHost(v any) error {
	host := v.(string)
	if net.ParseIP(strings.Trim(host, "[]")) != nil {
		return nil
	}
	if host == "" || !dnsHost.MatchString(host) {
		return errors.New("must be an IP address or hostname without a port")
	}
	return nil
}

func validURL(s string, schemes ...string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	for _, scheme := range schemes {
		if u.Scheme == scheme {
			return true
		}
	}
	return false
}

func validateHTTPURL(v any) error {
	if s := v.(string); s != "" && !validURL(s, "http", "https") {
		return errors.New("must be an HTTP(S) URL without credentials, query or fragment")
	}
	return nil
}

func validateLoreURL(v any) error {
	if s := v.(string); s != "" && !validURL(s, "lore", "lores", "http", "https") {
		return errors.New("must be a Lore or HTTP(S) URL without credentials, query or fragment")
	}
	return nil
}

func validateOrigins(v any) error {
	for _, origin := range v.([]string) {
		u, err := url.Parse(origin)
		if !validURL(origin, "http", "https") || err != nil || (u.Path != "" && u.Path != "/") {
			return errors.New("must contain complete HTTP(S) origins")
		}
	}
	return nil
}

func validateAudiences(v any) error {
	values := v.([]string)
	if len(values) == 0 {
		return errors.New("must contain at least one audience")
	}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return errors.New("must not contain empty audiences")
		}
	}
	return nil
}

func validateDatabaseURL(v any) error {
	s := v.(string)
	if strings.TrimSpace(s) == "" {
		return errors.New("database URL is empty")
	}
	if _, _, err := store.DatabaseLocation(s); err != nil {
		return errors.New("invalid SQLite, PostgreSQL, MySQL or MariaDB URL")
	}
	return nil
}

func parseTLSMode(raw string) (any, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "auto":
		return "auto", nil
	case "1", "true", "yes", "on":
		return "true", nil
	case "0", "false", "no", "off", "":
		return "false", nil
	default:
		return nil, errors.New("must be auto, true or false")
	}
}

func validateSigningPEM(v any) error {
	source := v.(string)
	if source == "" {
		return nil
	}
	block, _ := pem.Decode([]byte(source))
	if block != nil {
		switch block.Type {
		case "RSA PRIVATE KEY":
			if _, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
				return nil
			}
		case "PRIVATE KEY":
			if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
				if _, ok := key.(*rsa.PrivateKey); ok {
					return nil
				}
			}
		}
	}
	return errors.New("must contain an RSA private key in PEM format")
}

// ValidateRuntime verifies cross-field invariants without touching the network
// or opening certificate files. Startup components still check that the paths
// and external addresses really work when bringing up the service.
func ValidateRuntime(values map[string]any) error {
	if _, err := LoreSharedPort(values); err != nil {
		return err
	}
	if err := validateLoreStorage(values); err != nil {
		return err
	}
	if err := validateSMTP(values); err != nil {
		return err
	}
	if err := validateWebOIDC(values); err != nil {
		return err
	}
	if err := validatePackageSettings(values); err != nil {
		return err
	}
	if err := validateCIArtifactSettings(values); err != nil {
		return err
	}
	if err := validateRegistrySettings(values); err != nil {
		return err
	}
	str := func(k string) string { v, _ := values[k].(string); return v }
	number := func(k string) int64 { v, _ := values[k].(int64); return v }
	if public, health := number("lore.port"), number("lore.health_port"); public != 0 && public == health {
		return errors.New("lore.port and lore.health_port must be different")
	}
	cert, key := str("security.lore_tls_cert_file"), str("security.lore_tls_key_file")
	if (cert == "") != (key == "") {
		return errors.New("security.lore_tls_cert_file and security.lore_tls_key_file must be configured together")
	}
	if url, err := url.Parse(str("lore.public_url")); err == nil && url.Scheme == "lores" && cert == "" {
		insecure, _ := values["security.lore_tls_insecure"].(bool)
		if str("security.lore_tls_generate") == "false" && !insecure {
			return errors.New("a lores:// endpoint requires a certificate or TLS generation")
		}
	}
	if str("security.internal_tls_mode") == "manual" &&
		(str("security.internal_tls_cert_file") == "" ||
			str("security.internal_tls_key_file") == "" ||
			str("security.internal_tls_ca_file") == "") {
		return errors.New("manual internal TLS requires its certificate, private key and CA files")
	}
	if str("metrics.bind_address") != "" && str("metrics.bearer_token") == "" {
		return errors.New("metrics.bind_address requires a dedicated metrics bearer token")
	}
	if err := validateBackupResticB2(values); err != nil {
		return err
	}
	return validateDatabaseBackupSettings(values)
}
