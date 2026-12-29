package service_test

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitOutfitDrafts(t *testing.T) {
	t.Parallel()

	outfitID, userID := uuid.UUID{1}, uuid.UUID{2}
	tee := service.Item{ID: uuid.UUID{3}, Name: "Tee", Category: "Tops"}
	jeans := service.Item{ID: uuid.UUID{4}, Name: "Jeans", Category: "Bottoms"}
	draft := db.Outfit{ID: outfitID, IsDraft: true}

	tests := []struct {
		name    string
		setup   func(draftTestDeps)
		run     func(context.Context, *service.OutfitService) (service.Outfit, error)
		wantErr error
		check   func(t *testing.T, got service.Outfit)
	}{
		{
			name: "create draft allows empty name and no items",
			setup: func(deps draftTestDeps) {
				deps.queries.EXPECT().CreateOutfit(mock.Anything, db.CreateOutfitParams{
					UserID: userID, IsDraft: true, Tags: []string{}, Seasons: []string{},
				}).Return(db.CreateOutfitRow(draft), nil).Once()
				deps.queries.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return(nil, nil).Once()
				deps.queries.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil).Once()
			},
			run: func(ctx context.Context, svc *service.OutfitService) (service.Outfit, error) {
				return svc.CreateDraft(ctx, userID, service.CreateOutfitInput{Name: "  "})
			},
			check: func(t *testing.T, got service.Outfit) {
				assert.True(t, got.IsDraft)
				assert.Empty(t, got.Items)
			},
		},
		{
			name: "save draft on finished outfit fails",
			setup: func(deps draftTestDeps) {
				deps.queries.EXPECT().GetOutfit(mock.Anything, outfitID).Return(db.Outfit{ID: outfitID}, nil).Once()
			},
			run: func(ctx context.Context, svc *service.OutfitService) (service.Outfit, error) {
				return svc.SaveDraft(ctx, outfitID, service.CreateOutfitInput{ItemIDs: []uuid.UUID{tee.ID}})
			},
			wantErr: service.ErrOutfitNotDraft,
		},
		{
			name: "save draft keeps empty name and the draft flag",
			setup: func(deps draftTestDeps) {
				deps.queries.EXPECT().GetOutfit(mock.Anything, outfitID).Return(draft, nil).Once()
				deps.writer.EXPECT().UpdateOutfitDraft(mock.Anything, db.UpdateOutfitParams{
					ID: outfitID, OnlyDraft: true, ItemIds: []uuid.UUID{tee.ID}, Positions: []int32{0}, Tags: []string{}, Seasons: []string{},
				}).Return(db.UpdateOutfitRow(draft), nil).Once()
				deps.queries.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return([]db.GetOutfitItemsRow{{Item: db.Item{ID: tee.ID, Name: tee.Name, Category: tee.Category}}}, nil).Once()
				deps.queries.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil).Once()
			},
			run: func(ctx context.Context, svc *service.OutfitService) (service.Outfit, error) {
				return svc.SaveDraft(ctx, outfitID, service.CreateOutfitInput{ItemIDs: []uuid.UUID{tee.ID}})
			},
			check: func(t *testing.T, got service.Outfit) {
				assert.True(t, got.IsDraft)
				require.Len(t, got.Items, 1)
				assert.Equal(t, tee.ID, got.Items[0].ID)
			},
		},
		{
			name: "publish draft without items fails",
			setup: func(deps draftTestDeps) {
				deps.queries.EXPECT().GetOutfit(mock.Anything, outfitID).Return(draft, nil).Once()
			},
			run: func(ctx context.Context, svc *service.OutfitService) (service.Outfit, error) {
				return svc.PublishDraft(ctx, outfitID, service.CreateOutfitInput{})
			},
			wantErr: service.ErrInvalidOutfit,
		},
		{
			name: "publish finished outfit fails",
			setup: func(deps draftTestDeps) {
				deps.queries.EXPECT().GetOutfit(mock.Anything, outfitID).Return(db.Outfit{ID: outfitID}, nil).Once()
			},
			run: func(ctx context.Context, svc *service.OutfitService) (service.Outfit, error) {
				return svc.PublishDraft(ctx, outfitID, service.CreateOutfitInput{ItemIDs: []uuid.UUID{tee.ID}})
			},
			wantErr: service.ErrOutfitNotDraft,
		},
		{
			name: "publish draft with empty name applies default name and clears flag",
			setup: func(deps draftTestDeps) {
				deps.queries.EXPECT().GetOutfit(mock.Anything, outfitID).Return(draft, nil).Once()
				deps.lister.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{jeans.ID, tee.ID}).Return([]service.Item{jeans, tee}, nil).Once()
				deps.queries.EXPECT().FindOutfitWithItems(mock.Anything, mock.Anything).Return(db.Outfit{}, pgx.ErrNoRows).Once()
				deps.writer.EXPECT().UpdateOutfitDraft(mock.Anything, db.UpdateOutfitParams{
					ID: outfitID, OnlyDraft: true, Publish: true, Name: "Tee + Jeans",
					ItemIds: []uuid.UUID{jeans.ID, tee.ID}, Positions: []int32{0, 1}, Tags: []string{}, Seasons: []string{},
				}).Return(db.UpdateOutfitRow{ID: outfitID, Name: "Tee + Jeans"}, nil).Once()
				deps.queries.EXPECT().GetOutfitItems(mock.Anything, outfitID).Return([]db.GetOutfitItemsRow{{Item: db.Item{ID: jeans.ID, Name: jeans.Name, Category: jeans.Category}}, {Item: db.Item{ID: tee.ID, Name: tee.Name, Category: tee.Category}}}, nil).Once()
				deps.queries.EXPECT().ListItemPhotosByOutfit(mock.Anything, outfitID).Return(nil, nil).Once()
			},
			run: func(ctx context.Context, svc *service.OutfitService) (service.Outfit, error) {
				return svc.PublishDraft(ctx, outfitID, service.CreateOutfitInput{ItemIDs: []uuid.UUID{jeans.ID, tee.ID}})
			},
			check: func(t *testing.T, got service.Outfit) {
				assert.Equal(t, "Tee + Jeans", got.Name)
				assert.False(t, got.IsDraft)
			},
		},
		{
			name: "missing draft is not found",
			setup: func(deps draftTestDeps) {
				deps.queries.EXPECT().GetOutfit(mock.Anything, outfitID).Return(db.Outfit{}, pgx.ErrNoRows).Once()
			},
			run: func(ctx context.Context, svc *service.OutfitService) (service.Outfit, error) {
				return svc.SaveDraft(ctx, outfitID, service.CreateOutfitInput{})
			},
			wantErr: service.ErrOutfitNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, queries, lister, _, _ := newTestOutfitService(t)
			writer := mocks.NewMockOutfitDraftWriter(t)
			svc.WithDraftWriter(writer)
			tt.setup(draftTestDeps{queries: queries, lister: lister, writer: writer})

			got, err := tt.run(t.Context(), svc)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			tt.check(t, got)
		})
	}
}

func TestUnitOutfitService_DeleteDraft(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		deleted  int64
		queryErr error
		wantErr  error
	}{
		{name: "deletes draft", deleted: 1},
		{name: "finished or missing outfit is not found", wantErr: service.ErrOutfitNotFound},
		{name: "propagates query error", queryErr: assert.AnError, wantErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, queries, _, _, _ := newTestOutfitService(t)
			id := uuid.UUID{1}
			queries.EXPECT().DeleteOutfitDraft(mock.Anything, id).Return(tt.deleted, tt.queryErr).Once()

			err := svc.DeleteDraft(t.Context(), id)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

type draftTestDeps struct {
	queries *mocks.MockOutfitQueries
	lister  *mocks.MockItemLister
	writer  *mocks.MockOutfitDraftWriter
}
