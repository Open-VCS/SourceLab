package instanceconfig

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/brandmigration"
)

func TestBrandEnvironmentCompatibility(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instance.toml")
	file := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(file, []byte("sqlite:///legacy.db\n"), 0600); err != nil {
		t.Fatal(err)
	}
	database := brandmigration.EnvPrefix + "DATABASE_URL_FILE"
	current := map[string]string{brandmigration.EnvPrefix + "GO_ADDR": "127.0.0.1:9001", database: file}
	opts := Options{Getenv: func(key string) (string, bool) { value, ok := current[key]; return value, ok }}
	m, err := Open(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	if m.Value("server.bind_address") != "127.0.0.1:9001" || m.Value("database.url") != "sqlite:///legacy.db" {
		t.Fatal("legacy environment or secret-file value was ignored")
	}
	current["VERSIONLAB_API_BIND"] = "127.0.0.1:9002"
	current["VERSIONLAB_DATABASE_URL"] = "sqlite:///new.db"
	m, err = Open(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	if m.Value("server.bind_address") != "127.0.0.1:9002" || m.Value("database.url") != "sqlite:///new.db" {
		t.Fatal("canonical aliases must override legacy aliases")
	}
}

func TestCanonicalConfigPathOverridesLegacyAlias(t *testing.T) {
	t.Setenv("VERSIONLAB_CONFIG_FILE", "")
	t.Setenv("VERSIONLAB_CONFIG", "/new-config.toml")
	t.Setenv(brandmigration.EnvPrefix+"CONFIG_FILE", "/old-config.toml")
	if got := PathFromEnv(); got != "/new-config.toml" {
		t.Fatalf("config path = %q; want canonical configuration alias", got)
	}
	t.Setenv("VERSIONLAB_CONFIG", "")
	if got := PathFromEnv(); got != "/old-config.toml" {
		t.Fatalf("config path = %q; want legacy configuration alias", got)
	}
}
