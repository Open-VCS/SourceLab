package loreauth

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestRootDomainsKeepsExplicitOrderAndAddsURLHosts(t *testing.T) {
	got := RootDomains(
		[]string{"explicit.example", ".duplicate.example", "explicit.example"},
		"https://public.example:8443/path",
		"https://public.example",
		"not a url",
	)
	want := []string{"explicit.example", "duplicate.example", "public.example"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RootDomains = %v, want %v", got, want)
	}
}

func TestConfiguredRootDomainsAddsLorePublicHost(t *testing.T) {
	got := configuredRootDomains(Options{
		PublicURL:     "https://code.example.com",
		Issuer:        "https://code.example.com",
		LorePublicURL: "lore://lore.example.com:41337",
		Audience:      []string{"lore", "audience.example"},
	})
	want := []string{"code.example.com", "lore.example.com", "audience.example"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("configuredRootDomains = %v, want %v", got, want)
	}
}

func TestConfiguredRootDomainsExplicitOverrideWins(t *testing.T) {
	got := configuredRootDomains(Options{
		RootDomains:   []string{"only.example"},
		PublicURL:     "https://code.example.com",
		LorePublicURL: "lore://lore.example.com:41337",
	})
	if want := []string{"only.example"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("configuredRootDomains = %v, want %v", got, want)
	}
}

func TestDiscoveryIssuerIgnoresRequestHost(t *testing.T) {
	service, err := New(Options{
		Issuer:          "https://code.example.com",
		DiscoveryIssuer: "http://127.0.0.1:41338",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", DiscoveryPath, nil)
	request.Host = "attacker.example"
	recorder := httptest.NewRecorder()
	service.ServeDiscovery(recorder, request)

	var document struct {
		Issuer  string `json:"issuer"`
		JWKSURI string `json:"jwks_uri"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document.Issuer != "http://127.0.0.1:41338" {
		t.Fatalf("discovery issuer = %q", document.Issuer)
	}
	if document.JWKSURI != "http://127.0.0.1:41338"+JWKSPath {
		t.Fatalf("jwks_uri = %q", document.JWKSURI)
	}
}
