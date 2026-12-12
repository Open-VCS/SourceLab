package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/repometadata"
)

func TestNoToolArgumentCanSelectAuthority(t *testing.T) {
	for _, raw := range []string{"null", "[]", `{"repository_id":"elsewhere"}`, `{"token":"fixture secret"}`, `{"origin":"https://example.test"}`} {
		if noArguments(json.RawMessage(raw)) {
			t.Errorf("accepted arbitrary tool arguments: %s", raw)
		}
	}
	for _, raw := range []string{"", "{}", "{ \n \t }"} {
		if !noArguments(json.RawMessage(raw)) {
			t.Error("empty tool arguments were rejected")
		}
	}
}

func TestTokenFileMustBePrivateAndCredentialErrorsDoNotEcho(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metadata")
	_, token, _, err := repometadata.Issue()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := loadToken(path); err != nil || got != token {
		t.Fatal("private metadata token could not be loaded")
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := loadToken(path); err == nil || got != "" || strings.Contains(err.Error(), token) {
		t.Fatal("world-readable token file was not rejected safely")
	}
	if _, err := parseOptions([]string{"-token", token}); err == nil || strings.Contains(err.Error(), token) {
		t.Fatal("CLI accepted or echoed a token from arguments")
	}
}
