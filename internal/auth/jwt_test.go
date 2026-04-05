package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/hozyain/avito-room-booking/internal/domain"
)

func TestJWTManagerIssueAndParse(t *testing.T) {
	t.Parallel()

	manager := NewJWTManager("secret", time.Hour)
	now := time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)

	token, err := manager.Issue("user-1", domain.RoleUser, now)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	claims, err := manager.Parse(token, now.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("parse token: %v", err)
	}

	if claims.UserID != "user-1" || claims.Role != domain.RoleUser {
		t.Fatalf("unexpected claims: %#v", claims)
	}
}

func TestJWTManagerRejectsExpiredToken(t *testing.T) {
	t.Parallel()

	manager := NewJWTManager("secret", time.Hour)
	now := time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)

	token, err := manager.Issue("user-1", domain.RoleUser, now)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	if _, err := manager.Parse(token, now.Add(2*time.Hour)); err == nil {
		t.Fatalf("expected expired token error, got nil")
	}
}

func TestJWTManagerRejectsModifiedSignature(t *testing.T) {
	t.Parallel()

	manager := NewJWTManager("secret", time.Hour)
	now := time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)

	token, err := manager.Issue("user-1", domain.RoleUser, now)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	tampered := token[:strings.LastIndex(token, ".")+1] + "broken-signature"
	if _, err := manager.Parse(tampered, now.Add(30*time.Minute)); err == nil {
		t.Fatalf("expected invalid signature error, got nil")
	}
}
