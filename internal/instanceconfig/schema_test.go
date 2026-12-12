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

func TestSnapshotExplainsEveryReadOnlySettingWithoutRevealingSecrets(t *testing.T) {
	for _, setting := range Schema {
		if !setting.Editable && !setting.Sensitive && setting.DeploymentReason == "" {
			t.Errorf("deployment-managed setting %s needs an operator explanation", setting.Key)
		}
	}

	const secret = "redact-this-fixture-value"
	env := func(key string) (string, bool) {
		switch key {
		case "SOURCELAB_GO_ADDR":
			return "0.0.0.0:8080", true
		case "SOURCELAB_ALLOWED_ORIGINS":
			return "https://forge.example.test", true
		case "SOURCELAB_LORE_JWT_SECRET":
			return secret, true
		default:
			return "", false
		}
	}
	cfg, err := Open(filepath.Join(t.TempDir(), "sourcelab.toml"), Options{Getenv: env})
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range cfg.Snapshot().Settings {
		if setting.Editable == (setting.ReadOnlyReason != "") {
			t.Errorf("%s: editable=%v, explanation=%q", setting.Key, setting.Editable, setting.ReadOnlyReason)
		}
		if setting.Sensitive && (setting.Value != nil || setting.Default != nil || strings.Contains(setting.ReadOnlyReason, secret)) {
			t.Errorf("%s did not redact its secret", setting.Key)
		}
		switch setting.Key {
		case "security.allowed_origins":
			if !strings.Contains(setting.ReadOnlyReason, "SOURCELAB_ALLOWED_ORIGINS overrides the TOML value") ||
				!strings.Contains(setting.ReadOnlyReason, "can block sign-in and saves") ||
				strings.Contains(setting.ReadOnlyReason, "edit it here") {
				t.Errorf("unexpected reason for an overridden deployment-only setting: %q", setting.ReadOnlyReason)
			}
		case "server.bind_address":
			if !strings.Contains(setting.ReadOnlyReason, "SOURCELAB_GO_ADDR overrides the TOML value") ||
				!strings.Contains(setting.ReadOnlyReason, "edit it here") {
				t.Errorf("unexpected reason for overridden editable setting: %q", setting.ReadOnlyReason)
			}
		case "server.web_directory":
			if !strings.Contains(setting.ReadOnlyReason, "can take the web interface offline") {
				t.Errorf("unexpected TOML-only explanation: %q", setting.ReadOnlyReason)
			}
		}
	}
}

func TestAWSLoreStorageSettings(t *testing.T) {
	values := map[string]any{"lore_storage.backend": "aws"}
	if err := ValidateRuntime(values); err == nil || !strings.Contains(err.Error(), "s3_bucket") {
		t.Fatalf("incomplete AWS settings: %v", err)
	}
	for k, v := range map[string]string{
		"s3_bucket": "lore-fixtures", "s3_region": "us-east-1", "dynamodb_region": "us-east-1",
		"fragments_table": "lore-fragments", "fragment_state_table": "lore-state",
		"mutable_table": "lore-mutable", "locks_table": "lore-locks",
	} {
		values["lore_storage."+k] = v
	}
	if err := ValidateRuntime(values); err != nil {
		t.Fatal(err)
	}
	values["backups.enabled"] = true
	values["backups.scope"] = "full"
	if err := ValidateRuntime(values); err == nil || !strings.Contains(err.Error(), "full scheduled backups") {
		t.Fatalf("incompatible backup schedule: %v", err)
	}
	values["backups.scope"] = "database"
	if err := ValidateRuntime(values); err != nil {
		t.Fatal(err)
	}
}
