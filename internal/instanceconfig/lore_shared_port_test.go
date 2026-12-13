package instanceconfig

import (
	"strings"
	"testing"
)

func TestLoreSharedPortSettings(t *testing.T) {
	if config, err := LoreSharedPort(nil); err != nil || config != nil {
		t.Fatalf("disabled: %+v, %v", config, err)
	}
	valid := func() map[string]any {
		return map[string]any{
			LoreSharedPortEnabledKey: true,
			"server.public_url":      "https://web.example.test",
			"lore.port":              int64(41337), "lore.health_port": int64(41339), "lore.bind_host": "0.0.0.0",
			loreSharedGRPCPortKey: int64(41338),
			"lore.public_url":     "lores://Lore.example.test:41337", "authentication.lore_auth_url": "https://auth.example.test:41337",
			loreSharedAuthCertKey: "/certs/auth-fullchain.pem", loreSharedAuthKeyKey: "/certs/auth-key.pem",
		}
	}
	cfg, err := LoreSharedPort(valid())
	if err != nil || cfg.NativeHost != "lore.example.test" || cfg.AuthHost != "auth.example.test" ||
		cfg.PublicPort != 41337 || cfg.NativeTCPPort != 41338 || cfg.AuthTCPPort != 0 {
		t.Fatalf("valid: %+v, %v", cfg, err)
	}
	for _, tc := range []struct {
		name, key string
		value     any
		message   string
	}{
		{"legacy plaintext", "lore.public_url", "lore://lore.example.test:41337", "lores://"},
		{"numeric SNI", "lore.public_url", "lores://127.0.0.1:41337", "DNS origin"},
		{"implicit port", "authentication.lore_auth_url", "https://auth.example.test", "explicit port"},
		{"path", "authentication.lore_auth_url", "https://auth.example.test:41337/api", "DNS origin"},
		{"no HTTPS web origin", "server.public_url", "http://web.example.test", "HTTPS"},
		{"same SNI", "authentication.lore_auth_url", "https://lore.example.test:41337", "different"},
		{"privileged port", loreSharedAuthPortKey, int64(443), "unprivileged"},
		{"port collision", loreSharedAuthPortKey, int64(41338), "conflicts"},
		{"key missing", loreSharedAuthKeyKey, "", "private key"},
		{"insecure", "security.lore_tls_insecure", true, "verified"},
		{"no local bind", "lore.bind_host", "172.18.0.3", "loopback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := valid()
			values[tc.key] = tc.value
			if _, err := LoreSharedPort(values); err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("expected %q, got %v", tc.message, err)
			}
		})
	}
}
