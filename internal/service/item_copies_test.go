package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestUnitItemService_CreateItemQuantity(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	firstID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		quantity  int
		setup     func(*itemTestPersistence)
		wantCount int
		wantErr   error
	}{
		{
			name:     "one inserts a single item",
			quantity: 1,
			setup: func(p *itemTestPersistence) {
				p.EXPECT().CreateItem(mock.Anything, mock.MatchedBy(func(in db.CreateItemParams) bool { return !in.GroupID.Valid })).Return(db.Item{ID: firstID, Name: "Navy socks"}, nil)
			},
		},
		{
			name:     "four creates one group with the same name",
			quantity: 4,
			setup: func(p *itemTestPersistence) {
				p.transactions.EXPECT().CreateCopies(mock.Anything, mock.MatchedBy(func(in service.CreateCopiesInput) bool {
					if in.GroupID != uuid.Nil || len(in.Items) != 4 {
						return false
					}
					for _, item := range in.Items {
						if item.Name != "Navy socks" || item.GroupID != nil {
							return false
						}
					}
					return true
				})).Return([]service.Item{{ID: firstID, Name: "Navy socks"}, {}, {}, {}}, nil)
			},
			wantCount: 4,
		},
		{
			name:     "more than twelve is refused",
			quantity: 13,
			setup:    func(*itemTestPersistence) {},
			wantErr:  service.ErrTooManyCopies,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			tt.setup(&store)

			got, err := svc.CreateItem(t.Context(), userID, service.CreateItemInput{Name: "Navy socks", Category: "Accessories", Quantity: tt.quantity})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, firstID, got.ID)
			assert.Equal(t, tt.wantCount, got.CopyCount)
		})
	}
}

func TestUnitItemService_SetCopyCount(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	groupID := uuid.Must(uuid.NewV7())
	second := uuid.Must(uuid.NewV7())
	third := uuid.Must(uuid.NewV7())
	stranger := uuid.Must(uuid.NewV7())
	group := uuid.NullUUID{UUID: groupID, Valid: true}
	anchor := db.Item{ID: groupID, Name: "Oxford", Category: "Tops", GroupID: group}
	copies := []db.ListCopiesRow{
		{Item: anchor},
		{Item: db.Item{ID: second, Name: "Oxford", Category: "Tops", GroupID: group}},
		{Item: db.Item{ID: third, Name: "Oxford", Category: "Tops", GroupID: group}},
	}

	tests := []struct {
		name         string
		count        int
		archive      []uuid.UUID
		setup        func(*itemTestPersistence)
		wantAdded    int
		wantArchived []uuid.UUID
		wantErr      error
	}{
		{
			name:  "same count changes nothing",
			count: 3,
			setup: func(p *itemTestPersistence) {
				expectItemWithPhotos(p.MockItemQueries, anchor, nil)
				p.EXPECT().ListCopies(mock.Anything, groupID).Return(copies, nil)
			},
		},
		{
			name:  "raising adds the difference",
			count: 5,
			setup: func(p *itemTestPersistence) {
				expectItemWithPhotos(p.MockItemQueries, anchor, nil)
				p.EXPECT().ListCopies(mock.Anything, groupID).Return(copies, nil)
				expectItemWithPhotos(p.MockItemQueries, anchor, nil)
				p.transactions.EXPECT().CreateCopies(mock.Anything, mock.MatchedBy(func(in service.CreateCopiesInput) bool {
					return in.GroupID == groupID && !in.LinkSource && len(in.Items) == 2
				})).Return([]service.Item{{ID: uuid.Must(uuid.NewV7())}, {ID: uuid.Must(uuid.NewV7())}}, nil)
			},
			wantAdded: 2,
		},
		{
			name:    "lowering archives the chosen copy",
			count:   2,
			archive: []uuid.UUID{third},
			setup: func(p *itemTestPersistence) {
				expectItemWithPhotos(p.MockItemQueries, anchor, nil)
				p.EXPECT().ListCopies(mock.Anything, groupID).Return(copies, nil)
				p.transactions.EXPECT().ArchiveCopies(mock.Anything, mock.MatchedBy(func(in service.ArchiveCopiesInput) bool { return in.GroupID == groupID && assert.ObjectsAreEqual([]uuid.UUID{third}, in.ItemIDs) })).Return(nil)
			},
			wantArchived: []uuid.UUID{third},
		},
		{
			name:  "lowering without a choice archives nothing",
			count: 2,
			setup: func(p *itemTestPersistence) {
				expectItemWithPhotos(p.MockItemQueries, anchor, nil)
				p.EXPECT().ListCopies(mock.Anything, groupID).Return(copies, nil)
			},
			wantErr: service.ErrCopySelection,
		},
		{
			name:    "a copy from another group is refused by the store",
			count:   2,
			archive: []uuid.UUID{stranger},
			setup: func(p *itemTestPersistence) {
				expectItemWithPhotos(p.MockItemQueries, anchor, nil)
				p.EXPECT().ListCopies(mock.Anything, groupID).Return(copies, nil)
				p.transactions.EXPECT().ArchiveCopies(mock.Anything, mock.MatchedBy(func(in service.ArchiveCopiesInput) bool { return in.GroupID == groupID && assert.ObjectsAreEqual([]uuid.UUID{stranger}, in.ItemIDs) })).Return(service.ErrCopySelection)
			},
			wantErr: service.ErrCopySelection,
		},
		{
			name:    "zero is invalid",
			count:   0,
			setup:   func(*itemTestPersistence) {},
			wantErr: service.ErrInvalidItem,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			tt.setup(&store)

			got, err := svc.SetCopyCount(t.Context(), service.SetCopyCountInput{UserID: userID, ItemID: groupID, Count: tt.count, ArchiveIDs: tt.archive})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Len(t, got.Added, tt.wantAdded)
			assert.Equal(t, tt.wantArchived, got.Archived)
		})
	}
}

func TestUnitCopyName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "plain name stays", in: "Navy socks", want: "Navy socks"},
		{name: "bracketed count goes", in: "Navy socks (1 of 4)", want: "Navy socks"},
		{name: "en dash count goes", in: "White oxford – 2 of 2", want: "White oxford"},
		{name: "hyphen count goes", in: "White oxford - 2 of 2", want: "White oxford"},
		{name: "count in the middle stays", in: "Pack (2 of 3) socks", want: "Pack (2 of 3) socks"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.CopyName(tt.in))
		})
	}
}
