// Package websession describes the at-rest encoding of browser credentials.
package websession

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

// Prefix identifies the digest representation, which cannot be mistaken for
// a browser token. The suffix is lowercase SHA-256 hex.
const Prefix = "sha256:"

func IDDigest(raw string) string   { return digest("web-session", raw) }
func CSRFDigest(raw string) string { return digest("web-session-csrf", raw) }

func digest(domain, raw string) string {
	sum := sha256.Sum256([]byte(domain + "\x00" + raw))
	return Prefix + hex.EncodeToString(sum[:])
}

// ValidRaw accepts the canonical 256-bit token issued by both Rust and Go
// VersionLab. A stored digest is not valid raw browser input.
func ValidRaw(raw string) bool {
	const bytes = 32
	if len(raw) != base64.RawURLEncoding.EncodedLen(bytes) {
		return false
	}
	var decoded [bytes]byte
	n, err := base64.RawURLEncoding.Strict().Decode(decoded[:], []byte(raw))
	return err == nil && n == bytes
}

func ValidDigest(value string) bool {
	suffix, hasPrefix := strings.CutPrefix(value, Prefix)
	if !hasPrefix || len(suffix) != sha256.Size*2 {
		return false
	}
	for _, c := range suffix {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
