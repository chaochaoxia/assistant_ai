package auth

import (
	"testing"
	"time"
)

func TestSaltedMD5Password(t *testing.T) {
	salt1, err := GenerateSalt()
	if err != nil {
		t.Fatalf("GenerateSalt failed: %v", err)
	}
	salt2, err := GenerateSalt()
	if err != nil {
		t.Fatalf("GenerateSalt failed: %v", err)
	}
	if len(salt1) != 32 || salt1 == salt2 {
		t.Fatalf("expected distinct 32-char salts, got %q and %q", salt1, salt2)
	}

	hash1 := HashPassword("secret123", salt1)
	hash2 := HashPassword("secret123", salt2)
	if len(hash1) != 32 || hash1 == hash2 {
		t.Fatalf("salted md5 hashes should be 32 chars and distinct: %q vs %q", hash1, hash2)
	}
	if !VerifyPassword("secret123", salt1, hash1) {
		t.Error("VerifyPassword failed for valid password")
	}
	if VerifyPassword("wrongpass", salt1, hash1) {
		t.Error("VerifyPassword succeeded for wrong password")
	}
}

func TestJWTGenerateAndParse(t *testing.T) {
	mgr, err := NewJWTManager("unit-test-secret", time.Hour)
	if err != nil {
		t.Fatalf("NewJWTManager failed: %v", err)
	}

	token, exp, err := mgr.GenerateToken("user-1", "alice")
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	if time.Until(exp) <= 0 {
		t.Error("expected future expiration time")
	}

	claims, err := mgr.ParseToken(token)
	if err != nil {
		t.Fatalf("ParseToken failed: %v", err)
	}
	if claims.UserID != "user-1" || claims.Username != "alice" {
		t.Errorf("unexpected claims: %+v", claims)
	}

	if _, err := mgr.ParseToken("invalid.token.here"); err == nil {
		t.Error("expected error for invalid token")
	}
}
