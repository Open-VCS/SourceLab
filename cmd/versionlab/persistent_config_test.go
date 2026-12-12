package main

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func TestPersistentConfigControlsRuntimeAndRedirect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	t.Setenv("VERSIONLAB_CONFIG_FILE", path)
	t.Setenv("VERSIONLAB_CONTAINER_DEFAULTS", "")
	for _, name := range []string{"VERSIONLAB_PUBLIC_URL", "VERSIONLAB_GO_ADDR", "VERSIONLAB_LORE_PORT", "VERSIONLAB_LORE_HEALTH_PORT", "VERSIONLAB_REPOSITORY_ROOT", "VERSIONLAB_LORE_REPO_ROOT", "VERSIONLAB_LORE_DATA_ROOT"} {
		t.Setenv(name, "")
	}
	input := `# operator note
[server]
bind_address = "127.0.0.1:9000"
public_url = "https://source.example.test"

[lore]
port = 41400
health_port = 41401

[repositories]
root = "/existing/workspaces"
`
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	settings, err := loadPersistentConfig()
	if err != nil {
		t.Fatal(err)
	}
	if settings.bindAddress != "127.0.0.1:9000" || settings.repoRoot != "/existing/workspaces" {
		t.Fatalf("startup ignored TOML: listen %q, root %q", settings.bindAddress, settings.repoRoot)
	}
	lore := managedLoreConfig(settings.configuration)
	if lore.PublicPort != 41400 || lore.HealthPort != 41401 {
		t.Fatalf("supervised Lore ignored configured ports: %d / %d", lore.PublicPort, lore.HealthPort)
	}
	request, _ := http.NewRequest("GET", "http://127.0.0.1:9000/dashboard", nil)
	if got := uiRedirectTarget(request, settings.configuration); got != "https://source.example.test/dashboard" {
		t.Fatalf("API-only redirect = %q", got)
	}
	unchanged, err := os.ReadFile(path)
	if err != nil || string(unchanged) != input {
		t.Fatal("preflight read should not reconcile or rewrite")
	}
}

func TestManagedContainerKeepsExistingPaths(t *testing.T) {
	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{
		Getenv: func(key string) (string, bool) {
			legacyDocker := map[string]string{"VERSIONLAB_CONTAINER_DEFAULTS": "1", "VERSIONLAB_LORE_DATA_ROOT": "/external/lore-data"}
			v, ok := legacyDocker[key]
			return v, ok
		},
		Validate: instanceconfig.ValidateRuntime,
	})
	if err != nil {
		t.Fatal(err)
	}
	settings := configFromManager(manager, "")
	lore := managedLoreConfig(manager)
	if settings.repoRoot != "/data/repos" || settings.loreDataRoot != "/external/lore-data" ||
		settings.databaseURL != "sqlite:///data/versionlab.db?mode=rwc" ||
		settings.loreSigningKeyFile != "/data/lore-signing-key.pem" || !lore.TLS.Generate {
		t.Fatalf("container profile changed persistent path or TLS default: repo=%q data=%q database=%q signing=%q",
			settings.repoRoot, settings.loreDataRoot, settings.databaseURL, settings.loreSigningKeyFile)
	}
}

func TestHealthcheckReadyUsesConfiguredPortAndLoopback(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ready" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(200)
	})}
	defer server.Close()
	go server.Serve(listener)
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if err := cmdHealthcheck(context.Background(), config{bindAddress: "0.0.0.0:" + port}, &out, &stderr, true); err != nil {
		t.Fatalf("healthcheck: %v (%s)", err, stderr.String())
	}
	if !strings.Contains(out.String(), "healthy") {
		t.Fatalf("healthcheck output = %s", out.String())
	}
}

func TestConfigExampleIgnoresLiveConfigAndSecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.toml")
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VERSIONLAB_CONFIG_FILE", path)
	t.Setenv("VERSIONLAB_LORE_JWT_SECRET", "temporary-secret-value-for-test")
	var stdout, stderr bytes.Buffer
	if err := run(context.Background(), []string{"config-example", "--container"}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "sqlite:///data/versionlab.db") || strings.Contains(stdout.String(), "temporary-secret-value-for-test") {
		t.Fatal("example missing packaged default or leaked process environment")
	}
}
