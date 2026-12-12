package loreserver

import (
	"strings"
	"testing"
)

func TestAuthConfigRequiresAtLeastOneIssuer(t *testing.T) {
	cfg := Config{
		DataRoot: t.TempDir(),
		Auth: AuthConfig{
			Audience: []string{"lore"},
		},
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("auth without jwt_issuer must fail")
	}
}

func TestOIDCRequiresFirstIssuerURL(t *testing.T) {
	cfg := Config{
		DataRoot: t.TempDir(),
		Auth: AuthConfig{
			Issuers:      []string{"versionlab"},
			Audience:     []string{"lore"},
			JWKSEndpoint: "https://versionlab.example/jwks",
			OIDC:         &OIDCConfig{ClientID: "lore"},
		},
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("OIDC with a non-URL first issuer must fail")
	}
}

func TestRenderMultipleIssuersPreservesOrder(t *testing.T) {
	cfg := Config{
		DataRoot: t.TempDir(),
		Auth: AuthConfig{
			Issuers:  []string{"http://127.0.0.1:41338", "https://code.example.com"},
			Audience: []string{"lore"},
			OIDC:     &OIDCConfig{ClientID: "lore", Preferred: true},
		},
	}
	body := renderConfig(cfg)
	want := `jwt_issuer = ["http://127.0.0.1:41338", "https://code.example.com"]`
	if !strings.Contains(body, want) {
		t.Fatalf("rendered config missing %q:\n%s", want, body)
	}
}
