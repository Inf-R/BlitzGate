package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Inf-R/blitzgate/internal/domain"
	"github.com/Inf-R/blitzgate/pkg/crypto"
	"github.com/Inf-R/blitzgate/pkg/jwt"
)

type AuthService struct {
	users domain.UserRepository
	jwt   *jwt.Manager
}

func NewAuthService(users domain.UserRepository, jwtManager *jwt.Manager) *AuthService {
	return &AuthService{
		users: users,
		jwt:   jwtManager,
	}
}

func (s *AuthService) Register(ctx context.Context, input domain.RegisterInput) (*domain.AuthResponse, error) {
	email := strings.ToLower(strings.TrimSpace(input.Email))
	fullName := strings.TrimSpace(input.FullName)

	hashed, err := crypto.HashPassword(input.Password)
	if err != nil {
		return nil, err
	}

	user := &domain.User{
		Email:        email,
		FullName:     fullName,
		PasswordHash: hashed,
		Role:         domain.RoleUser,
	}

	if err := s.users.Create(ctx, user); err != nil {
		return nil, err
	}

	token, exp, err := s.jwt.Generate(user.ID, user.Email, user.Role)
	if err != nil {
		return nil, err
	}

	return &domain.AuthResponse{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresAt:   exp,
		User:        *user,
	}, nil
}

func (s *AuthService) Login(ctx context.Context, input domain.LoginInput) (*domain.AuthResponse, error) {
	email := strings.ToLower(strings.TrimSpace(input.Email))

	user, err := s.users.FindByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrInvalidCredentials
		}
		return nil, err
	}

	if !crypto.VerifyPassword(user.PasswordHash, input.Password) {
		return nil, domain.ErrInvalidCredentials
	}

	token, exp, err := s.jwt.Generate(user.ID, user.Email, user.Role)
	if err != nil {
		return nil, err
	}

	return &domain.AuthResponse{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresAt:   exp,
		User:        *user,
	}, nil
}

func (s *AuthService) EnsureSeedAdmin(ctx context.Context, email, password string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return nil
	}

	_, err := s.users.FindByEmail(ctx, email)
	if err == nil {
		return nil // already seeded
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("check seed admin: %w", err)
	}

	hashed, err := crypto.HashPassword(password)
	if err != nil {
		return err
	}

	admin := &domain.User{
		Email:        email,
		FullName:     "BlitzGate Admin",
		PasswordHash: hashed,
		Role:         domain.RoleAdmin,
	}
	if err := s.users.Create(ctx, admin); err != nil && !errors.Is(err, domain.ErrEmailAlreadyExists) {
		return fmt.Errorf("create seed admin: %w", err)
	}
	return nil
}
