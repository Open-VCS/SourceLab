package store

import (
	"fmt"
	"strings"
	"testing"
)

func TestRedactDatabaseErrorKeepsCauseWithoutCredentials(t *testing.T) {
	const endpoint = "postgres://operator:password%21%2F@example.test/db?access_token=sample-token"
	err := RedactDatabaseError(endpoint, fmt.Errorf("failed to connect: %s (password!/, password%%21%%2F, sample-token): network timeout", endpoint))
	for _, secret := range []string{endpoint, "password!/", "password%21%2F", "sample-token"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatal("driver error exposed credentials")
		}
	}
	if !strings.Contains(err.Error(), "network timeout") {
		t.Fatal("actionable driver cause was lost")
	}
}
