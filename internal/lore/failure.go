package lore

import (
	"bytes"
	"strings"
)

// Lore can print endpoint URLs, paths, and developer-provided values in errors.
// Only expose a fixed class and never the subprocess stream.
func loreFailureKind(stdout, stderr []byte) string {
	raw := strings.ToLower(string(stdout) + "\n" + string(stderr))
	classes := []struct {
		label    string
		messages []string
	}{
		{"TLS verification failed", []string{"unknownissuer", "unknown issuer", "invalid peer certificate", "certificate verify failed", "unknown certificate", "certificate not trusted"}},
		{"access denied", []string{"unauthenticated", "permissiondenied", "permission denied", "access is denied", "not authorized", "authorization failed", "missing credentials"}},
		{"network connection failed", []string{"connection refused", "failed to connect", "actively refused", "network is unreachable", "dns error", "could not resolve"}},
		{"network timeout", []string{"timed out", "timeout", "deadline exceeded"}},
		{"filesystem path unavailable", []string{"path specified", "file not found", "no such file", "invalid path", "directory not found"}},
	}
	for _, c := range classes {
		for _, msg := range c.messages {
			if strings.Contains(raw, msg) {
				return c.label
			}
		}
	}
	return ""
}

// Bound diagnostic capture without interrupting or changing command execution.
type loreFailureOutput struct{ bytes.Buffer }

func (b *loreFailureOutput) Write(p []byte) (int, error) {
	const limit = 32 << 10
	if remaining := limit - b.Len(); remaining > 0 {
		_, _ = b.Buffer.Write(p[:min(remaining, len(p))])
	}
	return len(p), nil
}
