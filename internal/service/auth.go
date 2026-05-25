package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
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
	user, err := s.store.GetUserByOAuthSub(ctx, subject)
	if err != nil {
		return User{}, err
	}

	return toUser(user), nil
}

func (s *AuthService) UpsertUserFromOAuth(ctx context.Context, subject, email, name string) (User, error) {
	user, err := s.store.GetUserByOAuthSub(ctx, subject)
	if err == nil {
		return toUser(user), nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return User{}, fmt.Errorf("%w: %w", ErrGetUserByOAuthSub, err)
	}

	_, err = s.store.GetUserByEmail(ctx, email)
	if err == nil {
		user, err = s.store.UpsertUser(ctx, email, name, subject)
		if err != nil {
			return User{}, fmt.Errorf("%w: %w", ErrCreateUser, err)
		}
		return toUser(user), nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return User{}, fmt.Errorf("%w: %w", ErrGetUserByOAuthSub, err)
	}

	user, err = s.store.UpsertUser(ctx, email, name, subject)
	if err != nil {
		return User{}, fmt.Errorf("%w: %w", ErrCreateUser, err)
	}

	return toUser(user), nil
}

func toUser(user db.User) User {
	return User{
		ID:           user.ID,
		Email:        user.Email,
		Name:         user.Name,
		OAuthSubject: ptrToString(user.OauthSubject),
	}
}
