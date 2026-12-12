package loreauth

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestOfficialLoreCLIExchangesLegacyToken exercises the gRPC boundary with the
// real official Lore v0.15.0 client. It is skipped unless the binary is named:
//
//	VERSIONLAB_TEST_LORE=/absolute/path/to/lore \
//	go test ./internal/loreauth -run TestOfficialLoreCLIExchangesLegacyToken -v
func TestOfficialLoreCLIExchangesLegacyToken(t *testing.T) {
	lore := os.Getenv("VERSIONLAB_TEST_LORE")
	if lore == "" {
		t.Skip("set VERSIONLAB_TEST_LORE to the official v0.15.0 CLI")
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	address := listener.Addr().String()
	authURL := "http://" + address

	now := time.Now().UTC()
	store := fakeTokenStore{records: map[string]PersistedToken{
		"jti-official": persistedToken(now, "alice", "jti-official", "lore:read"),
	}}
	key, err := GenerateSigner("official-test")
	if err != nil {
		t.Fatalf("generate signer: %v", err)
	}
	service, err := New(Options{
		Issuer:       authURL,
		Audience:     []string{"lore"},
		SigningKey:   key.private,
		KeyID:        key.KeyID(),
		LegacySecret: legacySecret,
		Tokens:       store,
		Users:        fakeUsers{infos: map[string]UserInfo{"alice": {UserID: "alice", DisplayName: "Alice"}}},
		Now:          func() time.Time { return now },
		PublicURL:    authURL,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	server := NewHTTPServer(address, service)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	})

	legacy := signLegacy(t, legacyClaims(now, "alice", "jti-official", "lore:read"))
	home := t.TempDir()
	command := exec.Command(lore,
		"auth", "login",
		"lore://"+address+"/test",
		"--token", legacy,
		"--token-type", "api-key",
		"--auth-url", authURL,
		"--no-browser",
		"--non-interactive",
	)
	command.Env = append(os.Environ(),
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
	)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("official Lore CLI exchange failed: %v\n%s", err, output)
	}

	list := exec.Command(lore, "auth", "list")
	list.Env = command.Env
	output, err := list.CombinedOutput()
	if err != nil {
		t.Fatalf("official Lore CLI auth list failed: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "alice") {
		t.Fatalf("stored identity not listed after exchange:\n%s", output)
	}
}
