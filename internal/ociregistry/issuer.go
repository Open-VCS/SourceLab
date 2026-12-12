package ociregistry

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	IssuerName = "sourcelab-oci"
	tokenTTL   = 2 * time.Minute
	maxScopes  = 12
)

// Issuer exchanges already-verified registry principals for short-lived,
// audience-specific Distribution tokens. Its signing identity is separate
// from the Lore and web session signing identities.
type Issuer struct {
	db      *gorm.DB
	service string
	key     *ecdsa.PrivateKey
	cert    *x509.Certificate
	certDER string
}

type tokenResponse struct {
	Token     string    `json:"token"`
	ExpiresIn int64     `json:"expires_in"`
	IssuedAt  time.Time `json:"issued_at"`
}

type claims struct {
	jwt.RegisteredClaims
	Access []access `json:"access"`
}

// ValidateOrigin accepts the public registry's exact HTTPS audience.
func ValidateOrigin(service string) error {
	origin, err := url.Parse(service)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil ||
		origin.Path != "" || service != "https://"+origin.Host {
		return errors.New("registry service must be an HTTPS origin without a path")
	}
	return nil
}

func (i *Issuer) Origin() string { return i.service }

func NewIssuer(db *gorm.DB, service string, certDER []byte, key *ecdsa.PrivateKey) (*Issuer, error) {
	if err := ValidateOrigin(service); err != nil {
		return nil, err
	}
	if db == nil || key == nil || key.Curve != elliptic.P256() {
		return nil, errors.New("registry issuer requires a database and dedicated P-256 signing key")
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil || cert.KeyUsage&x509.KeyUsageDigitalSignature == 0 || !key.PublicKey.Equal(cert.PublicKey) {
		return nil, errors.New("registry signing certificate must permit signatures and match the key")
	}
	return &Issuer{db: db, service: service, key: key, cert: cert, certDER: base64.StdEncoding.EncodeToString(certDER)}, nil
}

func (i *Issuer) issue(ctx context.Context, p Principal, scopes []string, now time.Time) (tokenResponse, error) {
	if len(scopes) > maxScopes {
		return tokenResponse{}, errors.New("too many requested registry scopes")
	}
	now = now.UTC().Truncate(time.Second)
	expires := now.Add(tokenTTL)
	if now.Before(i.cert.NotBefore) || expires.After(i.cert.NotAfter) {
		return tokenResponse{}, errors.New("registry signing certificate is outside its validity period")
	}
	access, err := resolveAccess(ctx, i.db, p, scopes)
	if err != nil {
		return tokenResponse{}, err
	}
	token := jwt.NewWithClaims(jwt.SigningMethodES256, claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer: IssuerName, Subject: p.UserID, Audience: jwt.ClaimStrings{i.service},
			ID: uuid.NewString(), IssuedAt: jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(expires),
		},
		Access: access,
	})
	token.Header["x5c"] = []string{i.certDER}
	raw, err := token.SignedString(i.key)
	return tokenResponse{Token: raw, ExpiresIn: int64(tokenTTL / time.Second), IssuedAt: now}, err
}

func parseRequestedScopes(raw []string) ([]string, bool) {
	var scopes []string
	for _, field := range raw {
		for _, item := range strings.Fields(field) {
			if len(item) > 320 || len(scopes) == maxScopes {
				return nil, false
			}
			scopes = append(scopes, item)
		}
	}
	return scopes, true
}
