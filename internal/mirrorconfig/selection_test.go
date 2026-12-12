package mirrorconfig

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogueSelectionIsScopedAndRevalidated(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, "versionlab.toml")
	spool := filepath.Join(root, "spool")
	catalogues := filepath.Join(root, "mirror-manifests")
	for _, dir := range []string{spool, catalogues} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	valid := fmt.Sprintf(`workspace_root = %q
[[peers]]
id = "git"
label = "Git"
kind = "git"
repository_id = "c0ae38d9-92ac-4fce-98a4-dc106b98f256"
url = "https://git.example.test/repo.git"
allowed_origin = "https://git.example.test"
branch = "main"
`, spool)
	good := filepath.Join(catalogues, "approved.toml")
	legacy := filepath.Join(root, "legacy.toml")
	write(good, valid)
	write(legacy, valid)
	write(filepath.Join(catalogues, "invalid.toml"), "not-permitted = 'never reveal me'")
	write(filepath.Join(catalogues, "oversized.toml"), strings.Repeat(" ", maxManifest+1))
	if err := os.Symlink(legacy, filepath.Join(catalogues, "alias.toml")); err != nil {
		t.Fatal(err)
	}
	if err := ValidateWebSelection(config, "approved.toml"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../legacy.toml", legacy, "sub/approved.toml", "missing.toml", "invalid.toml", "oversized.toml", "alias.toml"} {
		if err := ValidateWebSelection(config, name); err == nil || strings.Contains(err.Error(), "never reveal me") {
			t.Errorf("unsafe selection or diagnostic for %q: %v", name, err)
		}
	}
	if _, err := LoadSelection(config, legacy); err != nil {
		t.Fatalf("legacy absolute path stopped working: %v", err)
	}
	if err := os.Remove(good); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(legacy, good); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSelection(config, "approved.toml"); err == nil {
		t.Fatal("accepted changed selection outside the dedicated directory")
	}
	if err := os.Rename(catalogues, filepath.Join(root, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, catalogues); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSelection(config, "legacy.toml"); err == nil {
		t.Fatal("followed symlink replacing the dedicated directory")
	}
}
