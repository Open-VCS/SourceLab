package instanceconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCIArtifactS3ConfigurationIsolation(t *testing.T) {
	settings := ciArtifactSettings()
	if len(settings) == 0 {
		t.Fatal("empty schema")
	}
	for _, setting := range settings {
		if !setting.Restart {
			t.Fatalf("startup setting %s is live-editable", setting.Key)
		}
		if setting.Key == "ci_artifacts.s3_secret_key" && (!setting.Sensitive || setting.SecretFileKey != "ci_artifacts.s3_secret_key_file") {
			t.Fatal("artifact S3 secret is not configured as a mounted secret")
		}
	}
	values := map[string]any{
		"ci_artifacts.s3_bucket": "fixture", "ci_artifacts.s3_region": "us-east-1",
		"ci_artifacts.s3_prefix": "scope/ci", "ci_artifacts.s3_access_key": "fixture-key", "ci_artifacts.s3_secret_key": "fixture-secret",
		"packages.s3_bucket": "fixture", "packages.s3_prefix": "scope",
	}
	if err := validateCIArtifactSettings(values); err == nil {
		t.Fatal("an artifact prefix nested under package storage was allowed")
	}
	values["packages.s3_prefix"] = "scope/other"
	if err := validateCIArtifactSettings(values); err != nil {
		t.Fatal(err)
	}
	values["ci_artifacts.s3_endpoint"] = "http://localhost"
	if err := validateCIArtifactSettings(values); err == nil {
		t.Fatal("unencrypted object storage accepted")
	}
}

func TestCIArtifactMountedSecretIsPrivate(t *testing.T) {
	root := t.TempDir()
	secretFile := filepath.Join(root, "private-fixture")
	const secret = "fixture-private-artifact-secret"
	if err := os.WriteFile(secretFile, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"SOURCELAB_CI_ARTIFACT_S3_BUCKET":          "ci-artifacts-fixture",
		"SOURCELAB_CI_ARTIFACT_S3_PREFIX":          "source-ci",
		"SOURCELAB_CI_ARTIFACT_S3_ACCESS_KEY":      "fixture-artifact-access",
		"SOURCELAB_CI_ARTIFACT_S3_SECRET_KEY_FILE": secretFile,
		"SOURCELAB_CI_ARTIFACT_S3_PATH_STYLE":      "true",
	}
	path := filepath.Join(root, "sourcelab.toml")
	manager, err := Open(path, Options{Validate: ValidateRuntime, Getenv: func(k string) (string, bool) {
		value, ok := env[k]
		return value, ok
	}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := CIArtifactS3Config(manager.Values())
	if !cfg.Enabled() || cfg.SecretKey != secret || cfg.AccessKey != env["SOURCELAB_CI_ARTIFACT_S3_ACCESS_KEY"] || !cfg.PathStyle || PackageS3Config(manager.Values()).Enabled() {
		t.Fatal("mounted artifact credentials did not resolve independently")
	}
	debug, err := json.Marshal(manager.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{secret, secretFile, cfg.AccessKey} {
		if strings.Contains(string(debug), private) || strings.Contains(string(file), private) {
			t.Fatal("artifact storage credential escaped into configuration output")
		}
	}
}
