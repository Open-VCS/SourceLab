package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func TestMetricsConfigurationRedactsAndReloadsMountedCredential(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "versionlab.toml")
	tokenPath := filepath.Join(root, "metric-token")
	const first, second = "metrics_test_secret_first_111111111", "metrics_test_secret_second_11111111"
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, "[metrics]\nbind_address = \"127.0.0.1:9091\"\n")
	env := map[string]string{"VERSIONLAB_METRICS_TOKEN_FILE": tokenPath}
	opts := instanceconfig.Options{Getenv: func(key string) (string, bool) { v, ok := env[key]; return v, ok }, Validate: instanceconfig.ValidateRuntime}
	if _, err := instanceconfig.Open(path, opts); err == nil {
		t.Fatal("accepted unreadable secret")
	}
	write(tokenPath, first+"\n")
	manager, err := instanceconfig.Open(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	if manager.Value("metrics.bearer_token") != first {
		t.Fatal("did not load mounted secret")
	}
	data, err := json.Marshal(manager.Snapshot())
	if err != nil || strings.Contains(string(data), first) || strings.Contains(string(data), tokenPath) {
		t.Fatal("secret value or path in browser snapshot")
	}
	write(tokenPath, second+"\n")
	if _, err := manager.Reload(); err != nil {
		t.Fatal(err)
	}
	if manager.Value("metrics.bearer_token") != second {
		t.Fatal("valid rotation did not take effect")
	}
	write(tokenPath, "too-short")
	if _, err := manager.Reload(); err == nil || manager.Value("metrics.bearer_token") != second {
		t.Fatal("invalid rotation was accepted")
	}
}
