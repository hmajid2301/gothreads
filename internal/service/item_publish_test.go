package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestUnitItemService_PublishItem(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	groupID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		category string
		group    uuid.NullUUID
		wantErr  error
	}{
		{name: "clears the draft flag", category: "Tops"},
		{name: "publishes the draft copies with it", category: "Tops", group: uuid.NullUUID{UUID: groupID, Valid: true}},
		{name: "empty category is invalid", category: "", wantErr: service.ErrInvalidItem},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID, Category: tt.category, IsDraft: true, GroupID: tt.group}, nil)
			if tt.wantErr == nil {
				store.EXPECT().SetItemDraft(mock.Anything, db.SetItemDraftParams{ID: itemID, IsDraft: false}).Return(db.Item{ID: itemID}, nil)
			}
			if tt.group.Valid {
				store.EXPECT().PublishDraftCopies(mock.Anything, groupID).Return([]uuid.UUID{uuid.Must(uuid.NewV7())}, nil)
			}

			err := svc.PublishItem(t.Context(), itemID)

			assert.ErrorIs(t, err, tt.wantErr)
		})
	}
}
