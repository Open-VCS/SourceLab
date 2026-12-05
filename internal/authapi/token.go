package authapi

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
)

const tokenBytes = 32

// newSessionToken returns a 256-bit URL-safe, unpadded base64 token.
func newSessionToken() (string, error) {
	return newURLSafeToken()
}

// newCSRFToken returns a 256-bit URL-safe, unpadded base64 token.
func newCSRFToken() (string, error) {
	return newURLSafeToken()
}

func newURLSafeToken() (string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("read random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}
