package services

import (
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func TestAuthService_HashPassword(t *testing.T) {
	svc := NewAuthService("secret")
	password := "password123"

	hash, err := svc.HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}

	if len(hash) < 20 {
		t.Errorf("Hash too short: %s", hash)
	}

	// Check bcrypt prefix
	if hash[:4] != "$2a$" && hash[:4] != "$2b$" {
		t.Errorf("Hash does not start with $2a$ or $2b$: %s", hash)
	}

	// Check different salt
	hash2, _ := svc.HashPassword(password)
	if hash == hash2 {
		t.Errorf("Hashes are identical, salt not working")
	}

	// Check password verification
	if !svc.CheckPasswordHash(password, hash) {
		t.Errorf("CheckPasswordHash failed for correct password")
	}

	if svc.CheckPasswordHash("wrong", hash) {
		t.Errorf("CheckPasswordHash passed for wrong password")
	}
}

func TestAuthService_GenerateAndVerifyToken(t *testing.T) {
	secret := "super-secret-key"
	svc := NewAuthService(secret)
	userID := uint(123)
	username := "testuser"
	role := "admin"
	orgID := uint(456)

	token, err := svc.GenerateToken(userID, username, role, orgID)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	if token == "" {
		t.Fatalf("Token is empty")
	}

	claims, err := svc.VerifyToken(token)
	if err != nil {
		t.Fatalf("VerifyToken failed: %v", err)
	}

	if uint(claims["user_id"].(float64)) != userID {
		t.Errorf("user_id mismatch: want %d, got %v", userID, claims["user_id"])
	}
	if claims["username"] != username {
		t.Errorf("username mismatch: want %s, got %v", username, claims["username"])
	}
	if claims["role"] != role {
		t.Errorf("role mismatch: want %s, got %v", role, claims["role"])
	}
	if uint(claims["org_id"].(float64)) != orgID {
		t.Errorf("org_id mismatch: want %d, got %v", orgID, claims["org_id"])
	}
}

func TestAuthService_VerifyToken_Errors(t *testing.T) {
	secret := "secret"
	svc := NewAuthService(secret)

	t.Run("WrongSecret", func(t *testing.T) {
		otherSvc := NewAuthService("wrong-secret")
		token, _ := svc.GenerateToken(1, "u", "r", 1)
		_, err := otherSvc.VerifyToken(token)
		if err == nil {
			t.Errorf("VerifyToken should fail with wrong secret")
		}
	})

	t.Run("TamperedToken", func(t *testing.T) {
		token, _ := svc.GenerateToken(1, "u", "r", 1)
		// Tamper with signature (last part)
		tampered := token[:len(token)-5] + "aaaaa"
		_, err := svc.VerifyToken(tampered)
		if err == nil {
			t.Errorf("VerifyToken should fail with tampered token")
		}
	})

	t.Run("GarbageToken", func(t *testing.T) {
		_, err := svc.VerifyToken("garbage")
		if err == nil {
			t.Errorf("VerifyToken should fail with garbage token")
		}
	})

	t.Run("NoneAlgorithm", func(t *testing.T) {
		// Craft a token with 'none' algorithm
		token := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{
			"user_id": 1,
		})
		tokenString, _ := token.SignedString(jwt.UnsafeAllowNoneSignatureType)
		_, err := svc.VerifyToken(tokenString)
		if err == nil {
			t.Errorf("VerifyToken should fail with none algorithm")
		}
	})
}
