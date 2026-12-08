package repoapi

import (
	"strings"
	"testing"
)

func TestRevisionStatusValidationDoesNotAllowSecretBearingURLs(t *testing.T) {
	good := statusReportInput{Branch: strings.Repeat("a", 32), Revision: strings.Repeat("b", 64), State: "success", Description: "Build passed", TargetURL: "https://ci.example.test/build/123"}
	if !good.valid() {
		t.Fatal("valid status rejected")
	}
	for _, link := range []string{
		"http://ci.example.test/build/123", "/build/123", "https://ci.example.test/path?token=secret", "https://ci.example.test/path#token",
		"https://user:secret@ci.example.test/path", "https:///nohost", "https://ci.example.test/\r\n", "https://good.test\\host.test/",
	} {
		record := good
		record.TargetURL = link
		if record.valid() {
			t.Fatalf("invalid URL %q accepted", link)
		}
	}
	for _, desc := range []string{strings.Repeat("x", 513), "line one\nline two", "direction\u202econtrol"} {
		record := good
		record.Description = desc
		if record.valid() {
			t.Fatal("overlong or control-bearing description accepted")
		}
	}
	for _, state := range []string{"running", "pending", "success", "failure", "cancelled"} {
		record := good
		record.State = state
		if !record.valid() {
			t.Fatalf("valid state %q rejected", state)
		}
	}
	bad := good
	bad.State = "untrusted"
	if bad.valid() {
		t.Fatal("unrecognised state accepted")
	}
}
