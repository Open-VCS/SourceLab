package authapi

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters matching Rust's argon2::Argon2::default() so hashes
// written by the existing VersionLab auth crate verify unchanged.
const (
	argonMemory      uint32 = 19456 // KiB (19 MiB)
	argonTime        uint32 = 2
	argonParallelism uint8  = 1
	argonSaltLength         = 16
	argonKeyLength   uint32 = 32
)

// hashPassword hashes a plaintext password using Argon2id and returns a
// PHC-encoded string ($argon2id$v=19$m=...,t=...,p=...$salt$hash).
func hashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("read argon2 salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonParallelism, argonKeyLength)
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonTime,
		argonParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

// HashPassword is the exported form used by administrative account creation.
// It uses the same Argon2id parameters as registration so every stored hash is
// verifiable by the normal sign-in path.
func HashPassword(password string) (string, error) {
	return hashPassword(password)
}

// verifyPassword checks a plaintext password against a PHC-encoded Argon2id
// hash. A malformed or unsupported hash is an error, matching the existing
// crate's distinction between a mismatch (false) and a bad hash (error).
func verifyPassword(password, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	// ["", "argon2id", "v=19", "m=...,t=...,p=...", salt, hash]
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false, fmt.Errorf("unsupported password hash")
	}

	version, err := parseParam(parts[2], "v")
	if err != nil {
		return false, err
	}
	if version != argon2.Version {
		return false, fmt.Errorf("unsupported argon2 version %d", version)
	}

	params, err := parseArgonParams(parts[3])
	if err != nil {
		return false, err
	}
	if params.memory > 1<<20 || params.time > 64 || params.parallelism == 0 || params.parallelism > 255 {
		return false, fmt.Errorf("invalid argon2 parameters")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, fmt.Errorf("decode argon2 salt: %w", err)
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, fmt.Errorf("decode argon2 hash: %w", err)
	}
	if len(want) == 0 {
		return false, fmt.Errorf("empty argon2 hash")
	}

	got := argon2.IDKey(
		[]byte(password),
		salt,
		uint32(params.time),
		uint32(params.memory),
		uint8(params.parallelism),
		uint32(len(want)),
	)
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

type argonParams struct {
	memory      uint64
	time        uint64
	parallelism uint64
}

func parseArgonParams(value string) (argonParams, error) {
	var params argonParams
	for _, item := range strings.Split(value, ",") {
		switch {
		case strings.HasPrefix(item, "m="):
			parsed, err := parseUint(strings.TrimPrefix(item, "m="))
			if err != nil {
				return params, err
			}
			params.memory = parsed
		case strings.HasPrefix(item, "t="):
			parsed, err := parseUint(strings.TrimPrefix(item, "t="))
			if err != nil {
				return params, err
			}
			params.time = parsed
		case strings.HasPrefix(item, "p="):
			parsed, err := parseUint(strings.TrimPrefix(item, "p="))
			if err != nil {
				return params, err
			}
			params.parallelism = parsed
		default:
			return params, fmt.Errorf("unknown argon2 parameter %q", item)
		}
	}
	if params.memory == 0 || params.time == 0 || params.parallelism == 0 {
		return params, fmt.Errorf("missing argon2 parameters")
	}
	return params, nil
}

func parseParam(value, name string) (int, error) {
	prefix := name + "="
	if !strings.HasPrefix(value, prefix) {
		return 0, fmt.Errorf("invalid argon2 %s parameter %q", name, value)
	}
	parsed, err := strconv.Atoi(strings.TrimPrefix(value, prefix))
	if err != nil {
		return 0, fmt.Errorf("parse argon2 %s: %w", name, err)
	}
	return parsed, nil
}

func parseUint(value string) (uint64, error) {
	parsed, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("parse argon2 parameter %q: %w", value, err)
	}
	return parsed, nil
}
