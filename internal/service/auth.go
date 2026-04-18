package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"gothreads/internal/store/db"
)

var (
	ErrGetUserByOAuthSub = errors.New("get user by oauth subject")
	ErrCreateUser        = errors.New("create user")
)

type UserStore interface {
	GetUserByOAuthSub(ctx context.Context, oauthSubject string) (db.User, error)
	GetUserByEmail(ctx context.Context, email string) (db.User, error)
	UpsertUser(ctx context.Context, email, name, oauthSubject string) (db.User, error)
}

type AuthService struct {
	store UserStore
}

func NewAuthService(store UserStore) *AuthService {
	return &AuthService{store: store}
}

func (s *AuthService) UpsertUserFromOAuth(ctx context.Context, subject, email, name string) (db.User, error) {
	user, err := s.store.GetUserByOAuthSub(ctx, subject)
	if err == nil {
		return user, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, fmt.Errorf("%w: %w", ErrGetUserByOAuthSub, err)
	}

	// User not found by oauth_subject, try by email
	_, err = s.store.GetUserByEmail(ctx, email)
	if err == nil {
		// User exists with different oauth_subject, update it
		return s.store.UpsertUser(ctx, email, name, subject)
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, fmt.Errorf("%w: %w", ErrGetUserByOAuthSub, err)
	}

	// New user
	user, err = s.store.UpsertUser(ctx, email, name, subject)
	if err != nil {
		return db.User{}, fmt.Errorf("%w: %w", ErrCreateUser, err)
	}

	return user, nil
}
