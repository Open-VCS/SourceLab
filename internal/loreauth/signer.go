// Package loreauth implements VersionLab's side of Lore's official auth
// boundaries: the epic_urc.UrcAuthApi and ucs.auth.RebacApi gRPC services, the
// JWKS document an official loreserver fetches, and the token translation
// between VersionLab's legacy HS256 managed tokens and the asymmetric,
// resource-free JWT the supervised Lore server verifies.
//
// The package deliberately depends only on the standard library and
// internal/authapi. It speaks gRPC over HTTP/2 using net/http's unencrypted
// HTTP/2 server support, so it adds no module dependency. The daemon owns the
// listener, loreserver process, and configuration; this package owns protocol,
// token, and authorization decisions.
package loreauth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"github.com/Open-VCS/VersionLab/internal/brandmigration"
	"math/big"
	"strings"
)

const (
	// AlgorithmRS256 is the only asymmetric algorithm VersionLab signs Lore
	// tokens with. Official Lore v0.15.0 infers RS256 for RSA JWKs that omit
	// "alg", and RS256 is the OpenID Connect mandatory-to-implement algorithm.
	AlgorithmRS256 = "RS256"
	// AlgorithmHS256 is the legacy VersionLab managed-token algorithm.
	AlgorithmHS256 = "HS256"
	// DefaultKeyID is the identifier for newly issued Lore credentials.
	DefaultKeyID = "versionlab"
)

// Signer owns the RSA key that signs VersionLab-issued asymmetric Lore tokens.
// The private key never leaves the process; only the public half is served by
// JWKS.
type Signer struct {
	keyID   string
	private *rsa.PrivateKey
}

// NewSigner wraps an existing RSA private key.
func NewSigner(keyID string, key *rsa.PrivateKey) (*Signer, error) {
	if key == nil {
		return nil, errors.New("loreauth: nil RSA private key")
	}
	if key.N == nil || key.N.Sign() <= 0 || key.E < 3 {
		return nil, errors.New("loreauth: invalid RSA private key")
	}
	if keyID == "" {
		keyID = DefaultKeyID
	}
	return &Signer{keyID: keyID, private: key}, nil
}

// GenerateSigner creates an ephemeral 2048-bit RSA signer. Tokens do not
// survive a restart unless the daemon loads a persistent key with
// LoadSignerPEM.
func GenerateSigner(keyID string) (*Signer, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("loreauth: generate RSA key: %w", err)
	}
	return NewSigner(keyID, key)
}

// LoadSignerPEM loads a PKCS#1 or PKCS#8 RSA private key from PEM. PKCS#8
// covers the "PRIVATE KEY" form emitted by modern tooling; PKCS#1 covers
// "RSA PRIVATE KEY".
func LoadSignerPEM(keyID string, data []byte) (*Signer, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("loreauth: signing key PEM contains no block")
	}

	var key *rsa.PrivateKey
	switch block.Type {
	case "RSA PRIVATE KEY":
		parsed, err := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("loreauth: parse PKCS#1 RSA key: %w", err)
		}
		key = parsed
	case "PRIVATE KEY":
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("loreauth: parse PKCS#8 key: %w", err)
		}
		typed, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("loreauth: signing key is %T, want *rsa.PrivateKey", parsed)
		}
		key = typed
	default:
		return nil, fmt.Errorf("loreauth: unsupported PEM block %q", block.Type)
	}
	return NewSigner(keyID, key)
}

// KeyID is the JWT header and JWKS key identifier.
func (s *Signer) KeyID() string { return s.keyID }

// PublicKey returns the verification half of the signing key.
func (s *Signer) PublicKey() *rsa.PublicKey { return &s.private.PublicKey }

type jwtHeader struct {
	Algorithm string `json:"alg"`
	Type      string `json:"typ"`
	KeyID     string `json:"kid"`
}

// SignPayload emits an RS256 compact JWT around an already-marshalled claims
// object. Callers are responsible for assembling exact claim semantics; the
// signer only fixes the header algorithm and key identifier.
func (s *Signer) SignPayload(payload []byte) (string, error) {
	header, err := json.Marshal(jwtHeader{Algorithm: AlgorithmRS256, Type: "JWT", KeyID: s.keyID})
	if err != nil {
		return "", fmt.Errorf("loreauth: marshal JWT header: %w", err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(payload)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, s.private, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("loreauth: sign JWT: %w", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

// VerifyToken verifies an RS256 signature and the header's kid, and returns
// the raw JSON payload. It does not validate claims or expiry; the token
// authenticator does that after binding the token to persisted state.
func (s *Signer) VerifyToken(token string) ([]byte, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("loreauth: invalid JWT structure")
	}

	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("loreauth: invalid JWT header encoding")
	}
	var header jwtHeader
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return nil, errors.New("loreauth: invalid JWT header")
	}
	if header.Algorithm != AlgorithmRS256 {
		return nil, fmt.Errorf("loreauth: unexpected JWT algorithm %q", header.Algorithm)
	}
	if header.KeyID != s.keyID && !(s.keyID == DefaultKeyID && header.KeyID == brandmigration.LoreSigningKeyID) {
		return nil, fmt.Errorf("loreauth: unknown JWT key id %q", header.KeyID)
	}

	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("loreauth: invalid JWT signature encoding")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(&s.private.PublicKey, crypto.SHA256, digest[:], signature); err != nil {
		return nil, errors.New("loreauth: invalid JWT signature")
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("loreauth: invalid JWT payload encoding")
	}
	return payload, nil
}

// JWK is the public subset of an RSA key used by RFC 7517 and Lore's JWKS
// fetcher.
type JWK struct {
	KeyType   string `json:"kty"`
	KeyID     string `json:"kid"`
	Use       string `json:"use"`
	Algorithm string `json:"alg"`
	Modulus   string `json:"n"`
	Exponent  string `json:"e"`
}

// JWKS is the JSON Web Key Set document Lore fetches at startup and on an
// unknown key id.
type JWKS struct {
	Keys []JWK `json:"keys"`
}

// PublicJWK renders the verification key in the form official Lore accepts.
func (s *Signer) PublicJWK() JWK {
	return JWK{
		KeyType:   "RSA",
		KeyID:     s.keyID,
		Use:       "sig",
		Algorithm: AlgorithmRS256,
		Modulus:   base64.RawURLEncoding.EncodeToString(s.private.PublicKey.N.Bytes()),
		Exponent:  base64.RawURLEncoding.EncodeToString(big.NewInt(int64(s.private.PublicKey.E)).Bytes()),
	}
}

// JWKS retains the previous identifier for the same signing key during upgrades.
func (s *Signer) JWKS() JWKS {
	k := s.PublicJWK()
	keys := []JWK{k}
	if s.keyID == DefaultKeyID {
		k.KeyID = brandmigration.LoreSigningKeyID
		keys = append(keys, k)
	}
	return JWKS{Keys: keys}
}
