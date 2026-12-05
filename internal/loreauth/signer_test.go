package loreauth

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"testing"
)

func TestLoadSignerPEM(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	block := &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}
	data := pem.EncodeToMemory(block)

	signer, err := LoadSignerPEM("pem-kid", data)
	if err != nil {
		t.Fatalf("LoadSignerPEM: %v", err)
	}
	token, err := signer.SignPayload([]byte(`{"sub":"alice"}`))
	if err != nil {
		t.Fatalf("SignPayload: %v", err)
	}
	if _, err := signer.VerifyToken(token); err != nil {
		t.Fatalf("VerifyToken: %v", err)
	}
	if signer.JWKS().Keys[0].KeyID != "pem-kid" {
		t.Fatalf("unexpected kid: %q", signer.JWKS().Keys[0].KeyID)
	}

	if _, err := LoadSignerPEM("bad", []byte("not pem")); err == nil {
		t.Fatal("invalid PEM should fail")
	}
}

func TestNewAcceptsPEMSigningKey(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	service, err := New(Options{SigningKeyPEM: data, KeyID: "pem-kid"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if service.Signer().KeyID() != "pem-kid" {
		t.Fatalf("key id = %q", service.Signer().KeyID())
	}
}
