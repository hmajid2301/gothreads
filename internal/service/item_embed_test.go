package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitItemService_MarkAsCopy(t *testing.T) {
	t.Parallel()

	owner := uuid.Must(uuid.NewV7())
	draftID, matchID, groupID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	draft := db.Item{ID: draftID, UserID: owner, Name: "AI tee", Category: "Tops", IsDraft: true}
	match := db.Item{ID: matchID, UserID: owner, Name: "Navy Crew Tee", Category: "Tops"}

	tests := []struct {
		name      string
		draft     db.Item
		match     db.Item
		wantLink  *service.LinkCopyInput
		wantMerge bool
		wantErr   error
	}{
		{
			name: "links the draft and the ungrouped match",
			draft: draft, match: match,
			wantLink: &service.LinkCopyInput{ItemID: draftID, GroupID: matchID, LinkSource: true},
		},
		{
			name: "joins the match's existing group",
			draft: draft, match: withGroup(match, groupID),
			wantLink: &service.LinkCopyInput{ItemID: draftID, GroupID: groupID},
		},
		{name: "already in the same group is a no-op", draft: withGroup(draft, groupID), match: withGroup(match, groupID)},
		{name: "merges its own copies into the match's group", draft: withGroup(draft, uuid.Must(uuid.NewV7())), match: match, wantMerge: true},
		{name: "another user's match", draft: draft, match: db.Item{ID: matchID, UserID: uuid.Must(uuid.NewV7())}, wantErr: service.ErrItemNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
			svc, store, _, _, _, _, _ := newTestItemService(t)
			expectItemWithPhotos(store.MockItemQueries, tt.draft, nil)
			expectItemWithPhotos(store.MockItemQueries, tt.match, nil)
			if tt.wantLink != nil {
				store.transactions.EXPECT().LinkCopy(mock.Anything, *tt.wantLink).Return(nil)
			}
			if tt.wantMerge {
				store.transactions.EXPECT().GroupCopies(mock.Anything, service.GroupCopiesInput{ItemIDs: []uuid.UUID{matchID, draftID}}).Return(matchID, nil)
			}
			if tt.wantErr == nil {
				store.EXPECT().ListCopies(mock.Anything, mock.Anything).Return([]db.ListCopiesRow{{Item: tt.match}, {Item: tt.draft}}, nil)
			}

			got, err := svc.MarkAsCopy(ctx, service.MarkAsCopyInput{ItemID: draftID, OfItemID: matchID})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, matchID, got.ID)
			assert.Equal(t, 2, got.CopyCount)
		})
	}
}

func TestUnitItemService_QueuesEmbedding(t *testing.T) {
	t.Parallel()

	owner := uuid.Must(uuid.NewV7())
	itemID, photoID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	tests := []struct {
		name   string
		embeds bool
		act    func(*service.ItemService, itemTestPersistence) error
	}{
		{
			name: "setting a photo as cover", embeds: true,
			act: func(svc *service.ItemService, store itemTestPersistence) error {
				store.EXPECT().SwapItemPhotoWithCover(mock.Anything, db.SwapItemPhotoWithCoverParams{ItemID: itemID, ID: photoID}).Return("/images/a.png", nil)
				return svc.SetItemPhotoAsCover(identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true}), itemID, photoID)
			},
		},
		{
			name: "publishing a draft", embeds: true,
			act: func(svc *service.ItemService, store itemTestPersistence) error {
				expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID, UserID: owner, Category: "Tops", IsDraft: true}, nil)
				store.EXPECT().SetItemDraft(mock.Anything, db.SetItemDraftParams{ID: itemID, IsDraft: false}).Return(db.Item{ID: itemID}, nil)
				return svc.PublishItem(identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true}), itemID)
			},
		},
		{
			name: "feature off enqueues nothing",
			act: func(svc *service.ItemService, store itemTestPersistence) error {
				store.EXPECT().SwapItemPhotoWithCover(mock.Anything, db.SwapItemPhotoWithCoverParams{ItemID: itemID, ID: photoID}).Return("/images/a.png", nil)
				return svc.SetItemPhotoAsCover(identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true}), itemID, photoID)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, store, _, _, _, _, _ := newTestItemService(t)
			if tt.embeds {
				embeds := mocks.NewMockItemEmbedEnqueuer(t)
				embeds.EXPECT().EnqueueItemEmbed(mock.Anything, service.EnqueueItemEmbedInput{UserID: owner, ItemID: itemID}).Return(nil).Once()
				svc.WithEmbeds(embeds)
			}

			err := tt.act(svc, store)

			require.NoError(t, err)
		})
	}
}

func withGroup(item db.Item, groupID uuid.UUID) db.Item {
	item.GroupID = uuid.NullUUID{UUID: groupID, Valid: true}
	return item
}
