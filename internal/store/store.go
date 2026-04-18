package store

import (
	"context"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/store/db"
)

type ItemStore struct {
	queries *db.Queries
}

func NewItemStore(queries *db.Queries) *ItemStore {
	return &ItemStore{queries: queries}
}

func (s *ItemStore) CreateItem(ctx context.Context, params db.CreateItemParams) (db.Item, error) {
	return s.queries.CreateItem(ctx, params)
}

func (s *ItemStore) GetItem(ctx context.Context, itemID, userID uuid.UUID) (db.Item, error) {
	return s.queries.GetItem(ctx, db.GetItemParams{
		ID:     itemID,
		UserID: userID,
	})
}

func (s *ItemStore) ListItemsByUser(ctx context.Context, userID uuid.UUID) ([]db.Item, error) {
	return s.queries.ListItemByUser(ctx, userID)
}

func (s *ItemStore) UpdateItem(ctx context.Context, params db.UpdateItemParams) (db.Item, error) {
	return s.queries.UpdateItem(ctx, params)
}

func (s *ItemStore) DeleteItem(ctx context.Context, itemID, userID uuid.UUID) error {
	return s.queries.DeleteItem(ctx, db.DeleteItemParams{
		ID:     itemID,
		UserID: userID,
	})
}

type UserStore struct {
	queries *db.Queries
}

func NewUserStore(queries *db.Queries) *UserStore {
	return &UserStore{queries: queries}
}

func (s *UserStore) GetUserByOAuthSub(ctx context.Context, oauthSubject string) (db.User, error) {
	return s.queries.GetUserByOAuthSub(ctx, pgtype.Text{String: oauthSubject, Valid: oauthSubject != ""})
}

func (s *UserStore) GetUserByEmail(ctx context.Context, email string) (db.User, error) {
	return s.queries.GetUserByEmail(ctx, email)
}

func (s *UserStore) UpsertUser(ctx context.Context, email, name, oauthSubject string) (db.User, error) {
	return s.queries.UpsertUser(ctx, db.UpsertUserParams{
		Email:         email,
		Name:          name,
		OauthSubject:  pgtype.Text{String: oauthSubject, Valid: oauthSubject != ""},
		OauthProvider: pgtype.Text{String: "authentik", Valid: true},
		IsApproved:    true,
		IsAdmin:       false,
	})
}
