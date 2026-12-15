package auth

import (
	"testing"
	"time"
)

func TestUnsaltedMD5Password(t *testing.T) {
	hash1 := HashPassword("secret123")
	hash2 := HashPassword("secret123")
	// md5("secret123") = 721a9b52bfceacc503c056e3b9b93cfa
	if len(hash1) != 32 || hash1 != hash2 {
		t.Fatalf("unsalted md5 hashes should be 32 chars and deterministic: %q vs %q", hash1, hash2)
	}
	if !VerifyPassword("secret123", hash1) {
		t.Error("VerifyPassword failed for valid password")
	}
	if VerifyPassword("wrongpass", hash1) {
		t.Error("VerifyPassword succeeded for wrong password")
	}
}

func TestJWTGenerateAndParse(t *testing.T) {
	mgr, err := NewJWTManager("unit-test-secret", time.Hour)
	if err != nil {
		t.Fatalf("NewJWTManager failed: %v", err)
	}

	token, exp, err := mgr.GenerateToken("user-1", "alice", "admin")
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
	if claims.UserID != "user-1" || claims.Username != "alice" || claims.Role != "admin" {
		t.Errorf("unexpected claims: %+v", claims)
	}

	// 不传 role 时默认 user
	tokenDefault, _, err := mgr.GenerateToken("user-2", "bob")
	if err != nil {
		t.Fatalf("GenerateToken default role failed: %v", err)
	}
	claimsDefault, err := mgr.ParseToken(tokenDefault)
	if err != nil || claimsDefault.Role != "user" {
		t.Errorf("expected default role=user, got claims=%+v err=%v", claimsDefault, err)
	}

	if _, err := mgr.ParseToken("invalid.token.here"); err == nil {
		t.Error("expected error for invalid token")
	}
}
