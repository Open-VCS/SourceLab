package revisionstatus

import (
	"strings"
	"testing"
)

func TestDedicatedStatusSecretIsStrictAndHashed(t *testing.T) {
	id, secret, digest, err := Issue()
	if err != nil || id == "" || secret == "" || len(digest) != 64 || strings.Contains(digest, secret) {
		t.Fatal("failed to issue dedicated credential")
	}
	gotID, gotSecret, ok := ParseBearer("Bearer " + secret)
	if !ok || gotID != id || gotSecret != secret || !Matches(gotSecret, digest) {
		t.Fatal("valid secret did not verify")
	}
	_, another, _, err := Issue()
	if err != nil || Matches(another, digest) || Matches(secret, "not a hash") {
		t.Fatal("unrelated credential or malformed digest verified")
	}
	for _, raw := range []string{"", secret, "Bearer " + secret + "=", "Bearer  " + secret, "Basic " + secret, "Bearer eyJhb.abc.jwt"} {
		if _, _, ok := ParseBearer(raw); ok {
			t.Fatal("malformed or unrelated bearer accepted")
		}
	}
	for _, invalid := range []string{"CI/build", "", "/windows", "ci/results/", "ci//results", "ci with spaces", strings.Repeat("a", 81)} {
		if ValidContext(invalid) {
			t.Fatalf("invalid context %q accepted", invalid)
		}
	}
	if !ValidContext("ci/team-build_linux.v2") {
		t.Fatal("valid CI context rejected")
	}
}
