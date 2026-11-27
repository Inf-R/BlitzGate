package crypto_test

import (
	"testing"

	"github.com/Inf-R/blitzgate/pkg/crypto"
)

func TestPasswordHashing(t *testing.T) {
	hash, err := crypto.HashPassword("SuperSecret123!")
	if err != nil {
		t.Fatalf("unexpected error hashing password: %v", err)
	}
	if !crypto.VerifyPassword(hash, "SuperSecret123!") {
		t.Fatal("expected password verification to succeed")
	}
	if crypto.VerifyPassword(hash, "WrongPassword") {
		t.Fatal("expected password verification to fail for wrong password")
	}
}

func TestHMACSigning(t *testing.T) {
	payload := []byte(`{"event":"order.paid","order_id":"123"}`)
	secret := "whsec_test_secret"

	sig := crypto.SignHMACSHA256(payload, secret)
	if sig == "" {
		t.Fatal("expected non-empty signature")
	}
	if !crypto.VerifyHMACSHA256(payload, secret, sig) {
		t.Fatal("expected valid signature to verify")
	}
	if crypto.VerifyHMACSHA256(payload, "wrong_secret", sig) {
		t.Fatal("expected verification to fail with wrong secret")
	}
	if crypto.VerifyHMACSHA256([]byte(`{"tampered":true}`), secret, sig) {
		t.Fatal("expected verification to fail with tampered payload")
	}
}
