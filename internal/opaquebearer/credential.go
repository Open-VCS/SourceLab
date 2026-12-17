// Package opaquebearer handles the common encoding of independently scoped API
// secrets. Callers must use different prefixes and enforce their own policies.
package opaquebearer

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"strings"

	"github.com/google/uuid"
)

func ValidID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u != uuid.Nil && u.String() == id
}

func Issue(prefix string) (id, secret, digest string, err error) {
	id = uuid.NewString()
	var entropy [32]byte
	if _, err = rand.Read(entropy[:]); err != nil {
		return "", "", "", err
	}
	secret = prefix + id + "." + base64.RawURLEncoding.EncodeToString(entropy[:])
	sum := sha256.Sum256([]byte(secret))
	return id, secret, hex.EncodeToString(sum[:]), nil
}

func Parse(prefix, raw string) (id string, ok bool) {
	if len(raw) != len(prefix)+36+1+43 || !strings.HasPrefix(raw, prefix) {
		return "", false
	}
	id, encoded, found := strings.Cut(raw[len(prefix):], ".")
	entropy, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	return id, found && ValidID(id) && err == nil && len(entropy) == 32
}

func Matches(secret, digest string) bool {
	want := sha256.Sum256([]byte(secret))
	got, err := hex.DecodeString(digest)
	return err == nil && subtle.ConstantTimeCompare(got, want[:]) == 1
}
