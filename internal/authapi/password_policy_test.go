package authapi

import (
	"errors"
	"strings"
	"testing"
)

func TestNewPasswordInputBoundsDoNotAlterExistingVerification(t *testing.T) {
	for _, value := range []string{"12345678901", strings.Repeat("🙂", 11), "disposable\x00invalid", string([]byte{0xFF}), strings.Repeat("x", 1025)} {
		if _, err := ValidateNewPassword(value, 12); !errors.Is(err, ErrPasswordPolicy) {
			t.Fatal("accepted invalid new credential")
		}
	}
	for _, value := range []string{strings.Repeat("🙂", 12), strings.Repeat("x", 1024), "  embedded space  "} {
		if _, err := ValidateNewPassword(value, 12); err != nil {
			t.Fatalf("rejected valid new credential: %v", err)
		}
	}
	digest, err := HashPassword("legacy")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := verifyPassword("legacy", digest); !ok || err != nil {
		t.Fatalf("legacy verification changed: %v", err)
	}
}
