package instanceconfig

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestRegistrationEmailLivePolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	readEnv := func(string) (string, bool) { return "", false }
	manager := open(t, path, Options{Getenv: readEnv})
	if !manager.AllowsRegistrationEmail("legacy login identifier") {
		t.Fatal("empty defaults changed legacy registration behavior")
	}
	changes := map[string]json.RawMessage{
		RegistrationEmailAllowDomainsKey: json.RawMessage(`["STUDIO.example", "subsidiary.example"]`),
		RegistrationEmailBlockDomainsKey: json.RawMessage(`["subsidiary.example"]`),
		RegistrationEmailPatternKey:      json.RawMessage(`"[a-z]+@studio\\.example"`),
	}
	if _, err := manager.Update(manager.Snapshot().Revision, changes); err != nil {
		t.Fatal(err)
	}
	for _, m := range []*Manager{manager, open(t, path, Options{Getenv: readEnv})} {
		for _, check := range []struct {
			address string
			allowed bool
		}{
			{"  PERSON@Studio.Example  ", true},
			{"person+alt@studio.example", false},
			{"person@subsidiary.example", false},
			{"person@evil-studio.example", false},
			{"person@sub.studio.example", false},
			{"person@studio.example.attacker.example", false},
			{"person@other.example", false},
			{"person@studio.example\ninjected@example.com", false},
			{"not an address", false},
		} {
			if got := m.AllowsRegistrationEmail(check.address); got != check.allowed {
				t.Fatalf("email policy for %q: got %t want %t", check.address, got, check.allowed)
			}
		}
	}
	overridden := open(t, path, Options{Getenv: func(name string) (string, bool) {
		if name == "VERSIONLAB_REGISTRATION_EMAIL_PATTERN" {
			return `.*`, true
		}
		return "", false
	}})
	if !overridden.AllowsRegistrationEmail("person+alt@studio.example") ||
		overridden.AllowsRegistrationEmail("person@subsidiary.example") {
		t.Fatal("environment pattern did not override TOML independently of domain guards")
	}
	if overridden.Configured(RegistrationEmailPatternKey) != `[a-z]+@studio\.example` {
		t.Fatal("saved pattern was replaced by live environment override")
	}
}

func TestRegistrationEmailRejectsMalformedPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	manager := open(t, path, Options{Getenv: func(string) (string, bool) { return "", false }})
	for _, test := range []struct{ key, literal string }{
		{RegistrationEmailAllowDomainsKey, `["*.example.com"]`},
		{RegistrationEmailAllowDomainsKey, `["https://example.com"]`},
		{RegistrationEmailAllowDomainsKey, `["one@studio.example"]`},
		{RegistrationEmailBlockDomainsKey, `["studio.example."]`},
		{RegistrationEmailPatternKey, `"(?=anything)"`},
		{RegistrationEmailPatternKey, `")|.*(?:"`},
		{RegistrationEmailPatternKey, `"` + strings.Repeat("x", 513) + `"`},
	} {
		before := manager.Snapshot().Revision
		if _, err := manager.Update(before, map[string]json.RawMessage{test.key: json.RawMessage(test.literal)}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid %s was accepted: %v", test.key, err)
		}
		if manager.Snapshot().Revision != before {
			t.Fatal("invalid policy changed the configuration revision")
		}
	}
	if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
		RegistrationEmailPatternKey: json.RawMessage(`"(?m)person@studio\\.example|other@studio\\.example"`),
	}); err != nil {
		t.Fatal(err)
	}
	if !manager.AllowsRegistrationEmail("other@studio.example") || manager.AllowsRegistrationEmail("notperson@studio.example") {
		t.Fatal("pattern failed absolute full-address matching")
	}
}
