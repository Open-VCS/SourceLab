// Package uuidutil validates UUID text without widening the formats accepted
// by each API surface.
package uuidutil

import "encoding/hex"

// ValidHyphenated reports whether value has the canonical 8-4-4-4-12 form with
// hexadecimal digits in either case.
func ValidHyphenated(value string) bool {
	return validCanonical(value)
}

// Valid reports whether value is either a 32-character compact UUID or a
// canonical hyphenated UUID with hexadecimal digits in either case.
func Valid(value string) bool {
	if len(value) == 32 {
		value = value[0:8] + "-" + value[8:12] + "-" + value[12:16] + "-" + value[16:20] + "-" + value[20:32]
	}
	return validCanonical(value)
}

// validCanonical reports whether value is a 36-character 8-4-4-4-12 UUID made
// of hexadecimal digits.
func validCanonical(value string) bool {
	if len(value) != 36 {
		return false
	}
	if value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	_, err := hex.DecodeString(value[0:8] + value[9:13] + value[14:18] + value[19:23] + value[24:36])
	return err == nil
}
