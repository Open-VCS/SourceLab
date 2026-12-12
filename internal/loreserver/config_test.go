package loreserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewAppliesLoopbackDefaults(t *testing.T) {
	s, err := New(Config{DataRoot: t.TempDir(), ReadinessProbe: nil})
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Config()
	if cfg.Public() {
		t.Fatal("default bind host must not be public")
	}
	if cfg.PublicPort != DefaultPort || cfg.HealthPort != DefaultHealthPort {
		t.Fatalf("ports = %d/%d", cfg.PublicPort, cfg.HealthPort)
	}
	if cfg.ExpectedVersion != DefaultExpectedVersion {
		t.Fatalf("expected version = %q", cfg.ExpectedVersion)
	}
	if got := s.ShutdownTimeout(); got != 35*time.Second {
		t.Fatalf("shutdown timeout = %s, want 35s", got)
	}
	if got := cfg.HealthURL(); got != "http://127.0.0.1:41339/health_check" {
		t.Fatalf("health URL = %q", got)
	}
}

func TestPublicRequiresExplicitAuthAndProbe(t *testing.T) {
	base := Config{DataRoot: t.TempDir(), BindHost: "0.0.0.0"}
	if _, err := New(base); !errors.Is(err, ErrPublicAuthRequired) {
		t.Fatalf("public without auth error = %v", err)
	}

	base.Auth = AuthConfig{
		Issuers:  []string{"https://versionlab.example/oidc"},
		Audience: []string{"lore"},
	}
	if _, err := New(base); !errors.Is(err, ErrPublicAuthRequired) {
		t.Fatalf("public with auth but no per-repo grants error = %v", err)
	}

	base.Auth.ResourceClaim = "resources"
	base.Auth.OIDC = &OIDCConfig{
		ClientID:         "lore",
		ResourceTemplate: "https://versionlab.example/partitions/{id}",
	}
	if _, err := New(base); !errors.Is(err, ErrPublicAuthRequired) {
		t.Fatalf("public without readiness probe error = %v", err)
	}

	base.ReadinessProbe = ReadinessProbeFunc(func(ctx context.Context, target ReadinessTarget) error {
		return nil
	})
	s, err := New(base)
	if err != nil {
		t.Fatalf("valid public config: %v", err)
	}
	body := renderConfig(s.Config())
	for _, want := range []string{
		"[server.auth]",
		`jwt_issuer = "https://versionlab.example/oidc"`,
		`jwt_audience = ["lore"]`,
		`resource_claim = "resources"`,
		"[server.auth.oidc]",
		`resource_template = "https://versionlab.example/partitions/{id}"`,
		`host = "0.0.0.0"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rendered config missing %q:\n%s", want, body)
		}
	}
}

func TestPublicRequiresToolingGrantsWithoutPerRepositoryAuth(t *testing.T) {
	cfg := Config{
		DataRoot: t.TempDir(),
		BindHost: "0.0.0.0",
		ReadinessProbe: ReadinessProbeFunc(func(ctx context.Context, target ReadinessTarget) error {
			return nil
		}),
		Auth: AuthConfig{
			Issuers:  []string{"https://versionlab.example/oidc"},
			Audience: []string{"lore"},
			OIDC:     &OIDCConfig{ClientID: "lore"},
		},
	}
	if _, err := New(cfg); !errors.Is(err, ErrPublicAuthRequired) {
		t.Fatalf("global-grants public error = %v", err)
	}
	cfg.AllowUnscopedPublicGrants = true
	if _, err := New(cfg); err != nil {
		t.Fatalf("explicit unscoped opt-in: %v", err)
	}
}

func TestAuthURLDisablesImplicitActions(t *testing.T) {
	cfg := Config{
		DataRoot: t.TempDir(),
		BindHost: "0.0.0.0",
		ReadinessProbe: ReadinessProbeFunc(func(ctx context.Context, target ReadinessTarget) error {
			return nil
		}),
		Auth: AuthConfig{
			Issuers:         []string{"https://versionlab.example/oidc"},
			Audience:        []string{"lore"},
			JWKSEndpoint:    "https://versionlab.example/jwks",
			AuthURL:         "https://versionlab.example/grpc",
			ImplicitActions: []string{"write"},
		},
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("implicit actions with auth_url must fail")
	}
	cfg.Auth.ImplicitActions = nil
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if body := renderConfig(s.Config()); strings.Contains(body, "implicit_actions") {
		t.Fatalf("auth_url config must omit implicit_actions:\n%s", body)
	}
}

func TestRenderConfigStoresAndTimeouts(t *testing.T) {
	cfg, err := (Config{
		DataRoot:               filepath.Join(t.TempDir(), `data "quoted"`),
		BindHost:               "127.0.0.1",
		ConnectionCloseTimeout: 7 * time.Second,
		RuntimeShutdownTimeout: 29 * time.Second,
	}).normalized()
	if err != nil {
		t.Fatal(err)
	}
	body := renderConfig(cfg)
	for _, want := range []string{
		"connection_close_timeout_seconds = 7",
		"runtime_shutdown_timeout_seconds = 29",
		"health_only = true",
		`[immutable_store.local]`,
		`path = ` + tomlString(filepath.Join(cfg.DataRoot, "stores", "immutable")),
		"verify_client_certs = false",
		`provider = "none"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rendered config missing %q:\n%s", want, body)
		}
	}
}

func TestConfigFromEnvLegacyNames(t *testing.T) {
	t.Setenv("VERSIONLAB_LORE_SERVER_BINARY", "/opt/lore/loreserver")
	t.Setenv("VERSIONLAB_LORE_DATA_ROOT", filepath.Join(t.TempDir(), "lore"))
	t.Setenv("VERSIONLAB_LORE_PORT", "4444")
	t.Setenv("VERSIONLAB_LORE_HEALTH_PORT", "4445")
	t.Setenv("VERSIONLAB_LORE_BIND_HOST", "127.0.0.1")
	cfg, err := ConfigFromEnv().normalized()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Binary != "/opt/lore/loreserver" || cfg.PublicPort != 4444 || cfg.HealthPort != 4445 {
		t.Fatalf("config = %+v", cfg)
	}
}

func TestRenderConfigRendersCompleteOTLPExporter(t *testing.T) {
	cfg, err := (Config{
		DataRoot: t.TempDir(),
		OTLP: OTLPConfig{
			Endpoint:  "http://collector:4317",
			QueueSize: 4096,
			Timeout:   2500 * time.Millisecond,
		},
	}).normalized()
	if err != nil {
		t.Fatal(err)
	}
	body := renderConfig(cfg)
	want := "[telemetry.exporter]\n" +
		"endpoint = \"http://collector:4317\"\n" +
		"queue_size = 4096\n" +
		"timeout = 2500\n"
	if !strings.Contains(body, want) {
		t.Fatalf("rendered config missing exporter table %q:\n%s", want, body)
	}
	if !strings.Contains(body, "[telemetry.logger]\nformat = \"json\"\noutput = \"stdout\"") {
		t.Fatalf("logger table changed:\n%s", body)
	}
}

func TestRenderConfigOmitsOTLPExporterByDefault(t *testing.T) {
	cfg, err := (Config{DataRoot: t.TempDir()}).normalized()
	if err != nil {
		t.Fatal(err)
	}
	if body := renderConfig(cfg); strings.Contains(body, "[telemetry.exporter]") {
		t.Fatalf("default config must not enable an exporter:\n%s", body)
	}
	if cfg.OTLP.Configured() {
		t.Fatalf("default OTLP config reported configured: %+v", cfg.OTLP)
	}
	if cfg.OTLP.QueueSize != defaultOTLPQueueSize || cfg.OTLP.Timeout != defaultOTLPTimeout {
		t.Fatalf("OTLP defaults = %+v", cfg.OTLP)
	}
}

func TestConfigFromEnvOTLPExporter(t *testing.T) {
	t.Setenv("VERSIONLAB_LORE_DATA_ROOT", filepath.Join(t.TempDir(), "lore"))
	t.Setenv("VERSIONLAB_LORE_OTLP_ENDPOINT", "https://collector.example:4317")
	t.Setenv("VERSIONLAB_LORE_OTLP_QUEUE_SIZE", "1024")
	t.Setenv("VERSIONLAB_LORE_OTLP_TIMEOUT_MILLIS", "7500")
	cfg, err := ConfigFromEnv().normalized()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.OTLP.Configured() {
		t.Fatal("endpoint environment variable was not applied")
	}
	if cfg.OTLP.Endpoint != "https://collector.example:4317" ||
		cfg.OTLP.QueueSize != 1024 ||
		cfg.OTLP.Timeout != 7500*time.Millisecond {
		t.Fatalf("OTLP config = %+v", cfg.OTLP)
	}
	body := renderConfig(cfg)
	for _, want := range []string{
		`endpoint = "https://collector.example:4317"`,
		"queue_size = 1024",
		"timeout = 7500",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rendered config missing %q:\n%s", want, body)
		}
	}
}

func TestManagedEnvironmentStripsOverrideInjection(t *testing.T) {
	got := managedEnvironment([]string{
		"PATH=/usr/bin",
		"RUST_LOG=info",
		"LORE_CONFIG_PATH=/attacker",
		"LORE_ENV=other",
		"LORE_UDS_SOCKET=/tmp/socket",
		"LORE__SERVER__AUTH__JWT_ISSUER=https://attacker",
		"LORE_CORE_TIMER=shared",
	})
	joined := strings.Join(got, "\n")
	for _, want := range []string{"PATH=/usr/bin", "RUST_LOG=info", "LORE_CORE_TIMER=shared"} {
		if !strings.Contains(joined, want) {
			t.Errorf("environment missing %q: %v", want, got)
		}
	}
	for _, unwanted := range []string{"LORE_CONFIG_PATH", "LORE_ENV=", "LORE_UDS_SOCKET", "LORE__"} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("environment contains %q: %v", unwanted, got)
		}
	}
}

func TestParseVersionRejectsUnexpectedOutput(t *testing.T) {
	if version, err := parseVersion("loreserver 0.15.0\n"); err != nil || version != "0.15.0" {
		t.Fatalf("parse = %q, %v", version, err)
	}
	if _, err := parseVersion("lore 0.15.0"); err == nil {
		t.Fatal("CLI version must not be accepted as loreserver")
	}
}

func TestPrepareDirectoriesUsesPrivateFreshConfig(t *testing.T) {
	root := t.TempDir()
	cfg, err := (Config{DataRoot: root}).normalized()
	if err != nil {
		t.Fatal(err)
	}
	first, err := prepareDirectories(cfg)
	if err != nil {
		t.Fatal(err)
	}
	second, err := prepareDirectories(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("config directories must be fresh per start")
	}
	info, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("config dir mode = %o", info.Mode().Perm())
	}
	for _, dir := range []string{"stores/immutable", "stores/mutable"} {
		if _, err := os.Stat(filepath.Join(root, dir)); err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
	}
}
