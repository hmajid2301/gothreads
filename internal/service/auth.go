package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
)

var (
	ErrGetUserByOAuthSub = errors.New("get user by oauth subject")
	ErrCreateUser        = errors.New("create user")
)

type UserStore interface {
	GetUserByOAuthSub(ctx context.Context, oauthSubject string) (User, error)
	GetUserByEmail(ctx context.Context, email string) (User, error)
	UpsertUser(ctx context.Context, email, name, oauthSubject string) (User, error)
}

type User struct {
	ID           uuid.UUID
	Email        string
	Name         string
	OAuthSubject string
}

type AuthService struct {
	store UserStore
}

func NewAuthService(store UserStore) *AuthService {
	return &AuthService{store: store}
}

func (s *AuthService) GetUserByOAuthSub(ctx context.Context, subject string) (User, error) {
	return s.store.GetUserByOAuthSub(ctx, subject)
}

func (s *AuthService) UpsertUserFromOAuth(ctx context.Context, subject, email, name string) (User, error) {
	user, err := s.store.GetUserByOAuthSub(ctx, subject)
	if err == nil {
		return user, nil
	}

	if !errors.Is(err, ErrNotFound) {
		return User{}, fmt.Errorf("%w: %w", ErrGetUserByOAuthSub, err)
	}

	_, err = s.store.GetUserByEmail(ctx, email)
	if err == nil {
		return s.upsert(ctx, email, name, subject)
	}

	if !errors.Is(err, ErrNotFound) {
		return User{}, fmt.Errorf("%w: %w", ErrGetUserByOAuthSub, err)
	}

	return s.upsert(ctx, email, name, subject)
}

func (s *AuthService) upsert(ctx context.Context, email, name, subject string) (User, error) {
	user, err := s.store.UpsertUser(ctx, email, name, subject)
	if err != nil {
		return User{}, fmt.Errorf("%w: %w", ErrCreateUser, err)
	}
	return user, nil
}
