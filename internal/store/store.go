package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type UserStore struct {
	queries *db.Queries
}

func NewUserStore(queries *db.Queries) *UserStore {
	return &UserStore{queries: queries}
}

func (s *UserStore) GetUserByOAuthSub(ctx context.Context, oauthSubject string) (service.User, error) {
	user, err := s.queries.GetUserByOAuthSub(ctx, &oauthSubject)
	if err != nil {
		return service.User{}, mapNotFound(err)
	}
	return toUser(user), nil
}

func (s *UserStore) GetUserByEmail(ctx context.Context, email string) (service.User, error) {
	user, err := s.queries.GetUserByEmail(ctx, email)
	if err != nil {
		return service.User{}, mapNotFound(err)
	}
	return toUser(user), nil
}

func (s *UserStore) UpsertUser(ctx context.Context, email, name, oauthSubject string) (service.User, error) {
	user, err := s.queries.UpsertUser(ctx, db.UpsertUserParams{
		Email:         email,
		Name:          name,
		OauthSubject:  &oauthSubject,
		OauthProvider: toPtr("authentik"),
		IsApproved:    true,
		IsAdmin:       false,
	})
	if err != nil {
		return service.User{}, err
	}
	return toUser(user), nil
}

func (s *UserStore) ListActiveUserIDs(ctx context.Context) ([]uuid.UUID, error) {
	ids, err := s.queries.ListActiveUserIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list active user IDs: %w", err)
	}
	return ids, nil
}
