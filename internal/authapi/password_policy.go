package authapi

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const maxLocalPasswordBytes = 1024

var ErrPasswordPolicy = errors.New("local password policy")

// ValidateNewPassword validates only writes. Existing credentials are always
// verified against their original bytes, not today's minimum.
func ValidateNewPassword(password string, minimum int64) (int, error) {
	if !utf8.ValidString(password) || len(password) > maxLocalPasswordBytes || strings.ContainsRune(password, 0) {
		return 0, fmt.Errorf("%w: use valid UTF-8 without NUL characters, up to %d bytes", ErrPasswordPolicy, maxLocalPasswordBytes)
	}
	length := utf8.RuneCountInString(password)
	return length, ValidatePasswordLength(length, minimum)
}

// ValidatePasswordLength can recheck live policy while writing a pre-hashed
// credential without keeping another plaintext copy in the transaction.
func ValidatePasswordLength(length int, minimum int64) error {
	if int64(length) < minimum {
		return fmt.Errorf("%w: use at least %d characters", ErrPasswordPolicy, minimum)
	}
	return nil
}
