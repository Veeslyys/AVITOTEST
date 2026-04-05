package service

import (
	"context"
	"strings"

	"github.com/hozyain/avito-room-booking/internal/auth"
	"github.com/hozyain/avito-room-booking/internal/clock"
	"github.com/hozyain/avito-room-booking/internal/domain"
)

const (
	DummyAdminID    = "00000000-0000-0000-0000-000000000001"
	DummyAdminEmail = "admin@example.com"
	DummyUserID     = "00000000-0000-0000-0000-000000000002"
	DummyUserEmail  = "user@example.com"
)

type AuthService struct {
	users domain.UserStore
	clock clock.Clock
	jwt   *auth.JWTManager
}

type LoginResult struct {
	AccessToken string
	User        domain.User
}

func NewAuthService(users domain.UserStore, clk clock.Clock, jwtManager *auth.JWTManager) *AuthService {
	return &AuthService{
		users: users,
		clock: clk,
		jwt:   jwtManager,
	}
}

func (s *AuthService) DummyLogin(ctx context.Context, role string) (LoginResult, error) {
	normalizedRole := domain.Role(strings.ToLower(strings.TrimSpace(role)))
	now := s.clock.Now().UTC()

	var user domain.User
	switch normalizedRole {
	case domain.RoleAdmin:
		user = domain.User{
			ID:           DummyAdminID,
			Email:        DummyAdminEmail,
			Role:         domain.RoleAdmin,
			RegisteredAt: now,
		}
	case domain.RoleUser:
		user = domain.User{
			ID:           DummyUserID,
			Email:        DummyUserEmail,
			Role:         domain.RoleUser,
			RegisteredAt: now,
		}
	default:
		return LoginResult{}, domain.NewBadRequest("role must be either admin or user")
	}

	if err := s.users.UpsertUser(ctx, user); err != nil {
		return LoginResult{}, domain.WrapInternal("upsert dummy user", err)
	}

	token, err := s.jwt.Issue(user.ID, user.Role, now)
	if err != nil {
		return LoginResult{}, domain.WrapInternal("issue jwt", err)
	}

	return LoginResult{
		AccessToken: token,
		User:        user,
	}, nil
}
