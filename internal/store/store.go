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

func (s *ItemStore) GetItem(ctx context.Context, itemID uuid.UUID) (db.Item, error) {
	return s.queries.GetItem(ctx, itemID)
}

func (s *ItemStore) ListItems(ctx context.Context) ([]db.Item, error) {
	return s.queries.ListItems(ctx)
}

func (s *ItemStore) UpdateItem(ctx context.Context, params db.UpdateItemParams) (db.Item, error) {
	return s.queries.UpdateItem(ctx, params)
}

func (s *ItemStore) DeleteItem(ctx context.Context, itemID uuid.UUID) error {
	return s.queries.DeleteItem(ctx, itemID)
}

func (s *ItemStore) CreateJob(ctx context.Context, params db.CreateJobParams) (db.Job, error) {
	return s.queries.CreateJob(ctx, params)
}

func (s *ItemStore) SetJobQueued(ctx context.Context, params db.SetJobQueuedParams) (db.Job, error) {
	return s.queries.SetJobQueued(ctx, params)
}

func (s *ItemStore) MarkJobProcessing(ctx context.Context, jobID uuid.UUID) (db.Job, error) {
	return s.queries.MarkJobProcessing(ctx, jobID)
}

func (s *ItemStore) MarkJobCompleted(ctx context.Context, params db.MarkJobCompletedParams) (db.Job, error) {
	return s.queries.MarkJobCompleted(ctx, params)
}

func (s *ItemStore) MarkJobFailed(ctx context.Context, params db.MarkJobFailedParams) (db.Job, error) {
	return s.queries.MarkJobFailed(ctx, params)
}

func (s *ItemStore) ListRecentJobsByKind(ctx context.Context, params db.ListRecentJobsByKindParams) ([]db.ListRecentJobsByKindRow, error) {
	return s.queries.ListRecentJobsByKind(ctx, params)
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
