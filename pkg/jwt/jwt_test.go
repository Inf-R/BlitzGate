package jwt_test

import (
	"testing"
	"time"

	"github.com/Inf-R/blitzgate/pkg/jwt"
)

func TestJWTGenerateAndVerify(t *testing.T) {
	mgr := jwt.NewManager("super-secret-signing-key-for-tests", time.Hour)

	token, exp, err := mgr.Generate("user-123", "buyer@example.com", "USER")
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	if time.Until(exp) <= 0 {
		t.Fatal("expected expiration in the future")
	}

	claims, err := mgr.Verify(token)
	if err != nil {
		t.Fatalf("verify token: %v", err)
	}
	if claims.UserID != "user-123" || claims.Email != "buyer@example.com" || claims.Role != "USER" {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	otherMgr := jwt.NewManager("different-secret-key-for-tests", time.Hour)
	if _, err := otherMgr.Verify(token); err == nil {
		t.Fatal("expected token verification with wrong secret to fail")
	}
}
