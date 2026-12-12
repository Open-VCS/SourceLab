package mfa

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/brandmigration"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

const RecoveryCount = 10

func Key(value string) (cipher.AEAD, error) {
	if value == "" {
		return nil, nil
	}
	k, e := hex.DecodeString(value)
	if e != nil || len(k) != 32 {
		return nil, errors.New("use 64 hexadecimal characters for a 256-bit TOTP encryption key")
	}
	b, e := aes.NewCipher(k)
	clear(k)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCMWithRandomNonce(b)
}
func aad(id string) []byte { return []byte(brandmigration.TOTPEncryptionContext + id) }
func Seal(k cipher.AEAD, id, secret string) string {
	return "v1:" + base64.RawURLEncoding.EncodeToString(k.Seal(nil, nil, []byte(secret), aad(id)))
}
func Unseal(k cipher.AEAD, id, value string) (string, bool) {
	if k == nil || len(value) > 256 {
		return "", false
	}
	s, ok := strings.CutPrefix(value, "v1:")
	if !ok {
		return "", false
	}
	b, e := base64.RawURLEncoding.DecodeString(s)
	if e != nil {
		return "", false
	}
	p, e := k.Open(nil, nil, b, aad(id))
	defer clear(p)
	return string(p), e == nil
}
func Generate(account string) (*otp.Key, error) {
	return totp.Generate(totp.GenerateOpts{Issuer: "VersionLab", AccountName: account, Period: 30, SecretSize: 20, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
}
func VerifyStep(code, secret string, now time.Time, previous int64) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	current := now.Unix() / 30
	for _, step := range []int64{current, current - 1, current + 1} {
		if step <= previous || step < 0 {
			continue
		}
		valid, e := totp.ValidateCustom(code, secret, time.Unix(step*30, 0), totp.ValidateOpts{Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if e == nil && valid {
			return step, true
		}
	}
	return 0, false
}
func recoveryDigest(raw string) string {
	h := sha256.Sum256([]byte(brandmigration.TOTPRecoveryContext + raw))
	return hex.EncodeToString(h[:])
}
func RecoveryCodes() (codes, digests []string) {
	for range RecoveryCount {
		var b [16]byte
		_, _ = rand.Read(b[:])
		p := hex.EncodeToString(b[:])
		codes = append(codes, p[:8]+"-"+p[8:16]+"-"+p[16:24]+"-"+p[24:])
		digests = append(digests, recoveryDigest(p))
	}
	return
}
func RecoveryIndex(code string, digests []string) int {
	if len(digests) > RecoveryCount || (len(code) != 32 && len(code) != 35) {
		return -1
	}
	p := strings.ToLower(strings.ReplaceAll(code, "-", ""))
	if len(p) != 32 {
		return -1
	}
	if _, e := hex.DecodeString(p); e != nil {
		return -1
	}
	matched := -1
	for i, h := range digests {
		if subtle.ConstantTimeCompare([]byte(recoveryDigest(p)), []byte(h)) == 1 {
			matched = i
		}
	}
	return matched
}
