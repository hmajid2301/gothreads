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

	tests := []struct {
		name     string
		category string
		wantErr  error
	}{
		{name: "clears the draft flag", category: "Tops"},
		{name: "empty category is invalid", category: "", wantErr: service.ErrInvalidItem},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _, _, _ := newTestItemService(t)
			expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID, Category: tt.category, IsDraft: true}, nil)
			if tt.wantErr == nil {
				store.EXPECT().SetItemDraft(mock.Anything, db.SetItemDraftParams{ID: itemID, IsDraft: false}).Return(db.Item{ID: itemID}, nil)
			}

			err := svc.PublishItem(t.Context(), itemID)

			assert.ErrorIs(t, err, tt.wantErr)
		})
	}
}
