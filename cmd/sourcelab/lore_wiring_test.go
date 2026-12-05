package main

import (
	"io"
	"reflect"
	"testing"
)

func TestAcceptedIssuersDiscoveryFirstAndSigningExact(t *testing.T) {
	got := acceptedIssuers("http://127.0.0.1:41338/", "https://code.example.com")
	want := []string{"http://127.0.0.1:41338", "https://code.example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("acceptedIssuers = %v, want %v", got, want)
	}

	// The signing issuer is the JWT `iss`, so trailing punctuation must be
	// preserved rather than normalised like the discovery URL.
	signing := "https://code.example.com/"
	got = acceptedIssuers("http://127.0.0.1:41338", signing)
	if len(got) != 2 || got[0] != "http://127.0.0.1:41338" || got[1] != signing {
		t.Fatalf("acceptedIssuers preserved signing issuer = %v", got)
	}

	got = acceptedIssuers("http://127.0.0.1:41338", "http://127.0.0.1:41338")
	if len(got) != 1 {
		t.Fatalf("duplicate issuers = %v", got)
	}
}

func TestSupervisorConfigUsesPreferredOIDCWithoutTemplates(t *testing.T) {
	cfg := config{loreAudience: []string{"lore"}, loreOIDCClientID: "sourcelab"}
	endpoints := loreEndpoints{
		Discovery: "http://127.0.0.1:41338",
		Signing:   "https://code.example.com",
		Auth:      "http://127.0.0.1:41338",
		JWKS:      "http://127.0.0.1:41338/.well-known/jwks.json",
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
	if loreConfig.Auth.OIDC == nil || !loreConfig.Auth.OIDC.Preferred || loreConfig.Auth.OIDC.ClientID != "sourcelab" {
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
		LorePublicURL: "lore://lore.example.com:41337",
	})
	want := []string{"code.example.com", "lore.example.com"}
	if !reflect.DeepEqual(store.rootDomains, want) {
		t.Fatalf("root domains = %v, want %v", store.rootDomains, want)
	}
}
