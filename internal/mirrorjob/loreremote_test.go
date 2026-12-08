package mirrorjob

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
)

func TestLoreMirrorURLBindsImmutableIdentity(t *testing.T) {
	id := strings.Repeat("1", 32)
	for _, candidate := range []string{
		"lores://native.example:41337",
		"lores://native.example:41337/",
		"lores://NATIVE.example:41337/" + id,
	} {
		full, origin, err := loreURL(candidate, id)
		if err != nil || origin != "lores://native.example:41337" || full != origin+"/"+id {
			t.Errorf("valid origin not canonicalized: %q", candidate)
		}
	}
	for _, candidate := range []string{
		"https://native.example", "lore://native.example",
		"lores://wrong@native.example", "lores://native.example:99999",
		"lores://native.example/" + strings.Repeat("2", 32),
		"lores://native.example/%2e/" + id, "lores://native.example?next=elsewhere",
		"lores://native.example/#", "lores://native.example/" + id + "/",
	} {
		if _, _, err := loreURL(candidate, id); err == nil {
			t.Errorf("unsafe origin accepted: %q", candidate)
		}
	}
}

func TestLoreMirrorRejectsPersonalAndWrongHostCredentialsBeforeOpening(t *testing.T) {
	jwt := func(jti, domain string) string {
		return "e30." + base64.RawURLEncoding.EncodeToString([]byte(`{"jti":"`+jti+`","root_domains":["`+domain+`"]}`)) + ".e30"
	}
	for _, jti := range []string{"repo_disposable", "repow_disposable"} {
		if !scopedLoreToken(jwt(jti, "native.example"), "native.example") {
			t.Fatalf("scoped credential structure was not recognized: %s", jti)
		}
	}
	for _, token := range []string{jwt("personal", "native.example"), jwt("repow_disposable", "other.example"), "not-a-jwt"} {
		config := LoreRemote{URL: "lores://native.example", Branch: strings.Repeat("1", 32),
			RepositoryID: strings.Repeat("2", 32), Token: token}
		if _, _, err := OpenLoreEndpoint(context.Background(), t.TempDir(), "/nonexistent", config); err == nil ||
			!strings.Contains(err.Error(), "repository-scoped JWT issued for") || strings.Contains(err.Error(), token) {
			t.Fatal("credential was not rejected before opening the endpoint")
		}
	}
}
