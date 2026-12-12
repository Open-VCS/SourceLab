package instanceconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSMTPSettingsUseLiveDeploymentSecretsWithoutExposingThem(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "versionlab.toml")
	certificate := filepath.Join(root, "relay-ca.pem")
	secret := filepath.Join(root, "relay-secret")
	if err := os.WriteFile(secret, []byte("private-fixture-passphrase\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"VERSIONLAB_SMTP_ADDRESS": "relay.example.test:465", "VERSIONLAB_SMTP_PASSWORD_FILE": secret}
	options := Options{
		Seed:   map[string]any{"smtp.tls": "implicit", "smtp.from": "forge@example.test", "smtp.username": "private-fixture-user", "smtp.ca_file": certificate},
		Getenv: func(key string) (string, bool) { v, ok := env[key]; return v, ok },
	}
	manager, err := Open(path, options)
	if err != nil {
		t.Fatal(err)
	}
	out := manager.SMTPSettings()
	if out.Address != "relay.example.test:465" || out.Secret != "private-fixture-passphrase" || out.TLSMode != "implicit" {
		t.Fatal("SMTP config did not resolve deployment overrides")
	}
	for _, row := range manager.Snapshot().Settings {
		if !strings.HasPrefix(row.Key, "smtp.") {
			continue
		}
		if row.Editable || row.RestartRequired {
			t.Errorf("SMTP setting is not deployment-only and live: %s", row.Key)
		}
		if row.Sensitive && (row.Value != nil || row.Default != nil) {
			t.Error("secret value leaked")
		}
	}
	if err := os.WriteFile(secret, []byte("rotated-fixture-passphrase"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Reload(); err != nil {
		t.Fatal(err)
	}
	if manager.SMTPSettings().Secret != "rotated-fixture-passphrase" {
		t.Fatal("SMTP secret was not reloaded")
	}
	// An unsafe live change must not replace the last working settings.
	env["VERSIONLAB_SMTP_TLS"] = "insecure"
	if _, err := manager.Reload(); err == nil {
		t.Fatal("invalid TLS setting accepted")
	}
	if manager.SMTPSettings().TLSMode != "implicit" {
		t.Fatal("failed reload changed running settings")
	}
}

func TestSMTPRejectsInvalidTransportAndIncompleteConfiguration(t *testing.T) {
	for _, seed := range []map[string]any{
		{"smtp.address": "https://relay.example.test:465", "smtp.from": "forge@example.test"},
		{"smtp.address": "relay.example.test:465"},
		{"smtp.address": "relay.example.test:465", "smtp.from": "forge@example.test", "smtp.username": "user"},
		{"smtp.address": "relay.example.test:465", "smtp.from": "forge@example.test\nBcc: redirected@example.test"},
		{"smtp.tls": "plaintext"},
	} {
		_, err := Open(filepath.Join(t.TempDir(), "versionlab.toml"), Options{Seed: seed})
		if err == nil {
			t.Fatalf("incomplete/insecure SMTP config accepted: %v", seed)
		}
	}
}
