package main

import (
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestAcceptedIssuersDiscoveryFirstAndSigningExact(t *testing.T) {
	got := acceptedIssuers("https://code.example.com/", "https://issuer.example.com")
	want := []string{"https://code.example.com", "https://issuer.example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("acceptedIssuers = %v, want %v", got, want)
	}

	// The signing issuer is the JWT `iss`, so trailing punctuation must be
	// preserved rather than normalised like the discovery URL.
	signing := "https://issuer.example.com/"
	got = acceptedIssuers("https://code.example.com", signing)
	if len(got) != 2 || got[0] != "https://code.example.com" || got[1] != signing {
		t.Fatalf("acceptedIssuers preserved signing issuer = %v", got)
	}

	got = acceptedIssuers("https://code.example.com", "https://code.example.com")
	if len(got) != 1 {
		t.Fatalf("duplicate issuers = %v", got)
	}
}

func TestResolveLoreEndpointsDefaultsToPublicURL(t *testing.T) {
	endpoints, warnings, err := resolveLoreEndpoints("https://code.example.com/", "http://127.0.0.1:41338")
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	want := loreEndpoints{
		Discovery: "https://code.example.com",
		Signing:   "https://code.example.com",
		Auth:      "https://code.example.com",
		JWKS:      "https://code.example.com/.well-known/jwks.json",
		Internal:  "http://127.0.0.1:41338",
	}
	if endpoints != want {
		t.Fatalf("endpoints = %+v, want %+v", endpoints, want)
	}
}

func TestResolveLoreEndpointsHonoursExplicitOverrides(t *testing.T) {
	t.Setenv("VERSIONLAB_LORE_AUTH_DISCOVERY_ISSUER", "https://login.example.com")
	t.Setenv("VERSIONLAB_LORE_AUTH_ISSUER", "https://issuer.example.com")
	t.Setenv("VERSIONLAB_LORE_AUTH_URL", "https://auth.example.com")
	t.Setenv("VERSIONLAB_LORE_AUTH_JWKS_URL", "https://keys.example.com/jwks")

	endpoints, warnings, err := resolveLoreEndpoints("https://code.example.com", "http://127.0.0.1:41338")
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if endpoints.Discovery != "https://login.example.com" {
		t.Fatalf("discovery = %q", endpoints.Discovery)
	}
	if endpoints.Signing != "https://issuer.example.com" {
		t.Fatalf("signing = %q", endpoints.Signing)
	}
	if endpoints.Auth != "https://auth.example.com" {
		t.Fatalf("auth = %q", endpoints.Auth)
	}
	if endpoints.JWKS != "https://keys.example.com/jwks" {
		t.Fatalf("jwks = %q", endpoints.JWKS)
	}
	if endpoints.Internal != "http://127.0.0.1:41338" {
		t.Fatalf("internal = %q", endpoints.Internal)
	}
}

func TestResolveLoreEndpointsRejectsLoopbackAdvertisedURL(t *testing.T) {
	t.Setenv("VERSIONLAB_LORE_AUTH_URL", "http://127.0.0.1:8080")
	_, _, err := resolveLoreEndpoints("https://code.example.com", "http://127.0.0.1:41338")
	if err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("loopback auth_url error = %v", err)
	}

	t.Setenv("VERSIONLAB_LORE_AUTH_URL", "")
	t.Setenv("VERSIONLAB_LORE_AUTH_DISCOVERY_ISSUER", "http://localhost:8080")
	_, _, err = resolveLoreEndpoints("https://code.example.com", "http://127.0.0.1:41338")
	if err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("loopback discovery issuer error = %v", err)
	}
}

func TestResolveLoreEndpointsAllowsLoopbackDevelopment(t *testing.T) {
	endpoints, warnings, err := resolveLoreEndpoints("http://localhost:8080", "http://127.0.0.1:41338")
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if endpoints.Discovery != "http://localhost:8080" || endpoints.Auth != "http://localhost:8080" {
		t.Fatalf("endpoints = %+v", endpoints)
	}
}

func TestResolveLoreEndpointsWithoutPublicURLWarnsAndUsesInternal(t *testing.T) {
	endpoints, warnings, err := resolveLoreEndpoints("", "http://127.0.0.1:41338")
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) == 0 {
		t.Fatal("missing public URL must warn that loopback is advertised")
	}
	if endpoints.Discovery != "http://127.0.0.1:41338" || endpoints.Auth != "http://127.0.0.1:41338" {
		t.Fatalf("endpoints = %+v", endpoints)
	}
}

func TestSupervisorConfigAdvertisesOIDCWithoutTemplates(t *testing.T) {
	cfg := config{loreAudience: []string{"lore"}, loreOIDCClientID: "versionlab"}
	endpoints := loreEndpoints{
		Discovery: "https://code.example.com",
		Signing:   "https://issuer.example.com",
		Auth:      "https://code.example.com",
		JWKS:      "https://code.example.com/.well-known/jwks.json",
		Internal:  "http://127.0.0.1:41338",
	}
	loreConfig, err := supervisorConfig(cfg, nil, endpoints, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{endpoints.Discovery, endpoints.Signing}; !reflect.DeepEqual(loreConfig.Auth.Issuers, want) {
		t.Fatalf("jwt issuers = %v, want %v", loreConfig.Auth.Issuers, want)
	}
	if loreConfig.Auth.AuthURL != endpoints.Auth {
		t.Fatalf("auth_url = %q, want %q", loreConfig.Auth.AuthURL, endpoints.Auth)
	}
	if loreConfig.Auth.OIDC == nil || loreConfig.Auth.OIDC.Preferred || loreConfig.Auth.OIDC.ClientID != "versionlab" {
		t.Fatalf("OIDC config = %+v", loreConfig.Auth.OIDC)
	}
	if loreConfig.Auth.OIDC.ResourceTemplate != "" || loreConfig.Auth.OIDC.ScopeTemplate != "" {
		t.Fatalf("OIDC templates must stay empty: %+v", loreConfig.Auth.OIDC)
	}
	if loreConfig.Auth.ResourceClaim != "" || loreConfig.Auth.ImplicitActions != nil {
		t.Fatalf("native tokens must keep online authorization: %+v", loreConfig.Auth)
	}
}

func TestManagedTokenRootDomainsIncludeDeploymentAndLoreHosts(t *testing.T) {
	store := newManagedTokenStore(managedTokenStoreOptions{
		Issuer:        "https://code.example.com",
		Audience:      []string{"lore"},
		PublicURL:     "https://code.example.com",
		LorePublicURL: "lores://lore.example.com:41337",
	})
	want := []string{"code.example.com", "lore.example.com"}
	if !reflect.DeepEqual(store.rootDomains, want) {
		t.Fatalf("root domains = %v, want %v", store.rootDomains, want)
	}
}
