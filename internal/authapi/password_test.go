package authapi

import (
	"strings"
	"testing"
)

func TestHashPasswordProducesArgon2idPHC(t *testing.T) {
	hash, err := hashPassword("secure_password_123")
	if err != nil {
		t.Fatalf("hashPassword: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("unexpected PHC prefix: %q", hash)
	}

	ok, err := verifyPassword("secure_password_123", hash)
	if err != nil || !ok {
		t.Fatalf("verify correct password = %v, %v", ok, err)
	}
	ok, err = verifyPassword("wrong_password", hash)
	if err != nil {
		t.Fatalf("verify wrong password: %v", err)
	}
	if ok {
		t.Fatal("wrong password verified")
	}
}

func TestHashPasswordUsesFreshSalt(t *testing.T) {
	first, err := hashPassword("same_password")
	if err != nil {
		t.Fatal(err)
	}
	second, err := hashPassword("same_password")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("expected distinct salts to produce distinct hashes")
	}
	for _, hash := range []string{first, second} {
		if ok, err := verifyPassword("same_password", hash); err != nil || !ok {
			t.Fatalf("verify %q = %v, %v", hash, ok, err)
		}
	}
}

func TestVerifyPasswordRejectsMalformedHash(t *testing.T) {
	if _, err := verifyPassword("password", "not-a-phc-hash"); err == nil {
		t.Fatal("expected malformed hash to error")
	}
	if _, err := verifyPassword("password", "$argon2id$v=19$m=1,t=1$salt$hash"); err == nil {
		t.Fatal("expected missing parameter to error")
	}
}
