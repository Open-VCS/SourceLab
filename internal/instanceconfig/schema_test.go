package instanceconfig

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeCrossValidation(t *testing.T) {
	values := func() map[string]any {
		result := make(map[string]any, len(Schema))
		for _, setting := range Schema {
			result[setting.Key] = setting.Default
		}
		return result
	}
	for _, tt := range []struct {
		name   string
		delta  map[string]any
		failed bool
	}{
		{"native defaults", nil, false},
		{"shared lore listener port", map[string]any{"lore.health_port": int64(41337)}, true},
		{"orphan TLS key", map[string]any{"security.lore_tls_key_file": "/mnt/secret/private.pem"}, true},
		{"operator certificate pair", map[string]any{"security.lore_tls_cert_file": "/mnt/secret/cert.pem", "security.lore_tls_key_file": "/mnt/secret/private.pem"}, false},
		{"secure URL without means to provision a certificate", map[string]any{"lore.public_url": "lores://example.test:41337", "security.lore_tls_generate": "false"}, true},
		{"local-development insecure opt-in", map[string]any{"lore.public_url": "lores://localhost:41337", "security.lore_tls_generate": "false", "security.lore_tls_insecure": true}, false},
		{"manual internal TLS without files", map[string]any{"security.internal_tls_mode": "manual"}, true},
		{"manual internal TLS", map[string]any{"security.internal_tls_mode": "manual", "security.internal_tls_ca_file": "/secrets/ca", "security.internal_tls_cert_file": "/secrets/cert", "security.internal_tls_key_file": "/secrets/key"}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v := values()
			for k, x := range tt.delta {
				v[k] = x
			}
			err := ValidateRuntime(v)
			if (err != nil) != tt.failed {
				t.Fatalf("validation = %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "/mnt/secret/") {
				t.Fatal("error disclosed a secret path")
			}
		})
	}
}

func TestLegacySigningKeyPathCanBeAbsentBeforeFirstStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new-key.pem")
	conf, err := Open(filepath.Join(t.TempDir(), "sourcelab.toml"), Options{Getenv: func(key string) (string, bool) {
		if key == "SOURCELAB_LORE_SIGNING_KEY_FILE" {
			return path, true
		}
		return "", false
	}, Validate: ValidateRuntime})
	if err != nil {
		t.Fatal(err)
	}
	if conf.Value("security.signing_key_file") != path || conf.Value("security.signing_key_pem") != "" {
		t.Fatal("legacy signing path was misinterpreted as a mandatory mounted secret")
	}
}

func TestNativeLoreDataRootStillAliasesRepositoryRoot(t *testing.T) {
	cfg, err := Open(filepath.Join(t.TempDir(), "sourcelab.toml"), Options{ReadOnly: true, Getenv: func(key string) (string, bool) {
		if key == "SOURCELAB_LORE_DATA_ROOT" {
			return "/legacy/native/root", true
		}
		return "", false
	}})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Value("repositories.root") != "/legacy/native/root" || cfg.Value("lore.data_root") != "/legacy/native/root" {
		t.Fatal("native legacy data root alias was not honored")
	}
}
