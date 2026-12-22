package service_test

import (
	"fmt"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/carelabel"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitItemService_SuggestCareIcons(t *testing.T) {
	t.Parallel()

	owner := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	coverKey := fmt.Sprintf("items/%s/cover.png", owner)
	cover := fmt.Sprintf("/images/%s", coverKey)
	item := db.Item{ID: itemID, UserID: owner, Name: "Merino Crew", Category: "Tops", ImageUrl: &cover, Materials: []byte(`[{"name":"Wool","percent":100}]`)}
	rows := []carelabel.Instruction{{Kind: carelabel.HandWash, Text: "Hand wash"}}

	tests := []struct {
		name      string
		in        service.SuggestCareIconsInput
		getErr    error
		readErr   error
		aiErr     error
		wantPhoto bool
		wantNotes string
		wantErr   error
	}{
		{name: "reads the notes", in: service.SuggestCareIconsInput{ItemID: itemID, Notes: "  Hand wash  "}, wantNotes: "Hand wash"},
		{name: "photo wins over notes", in: service.SuggestCareIconsInput{ItemID: itemID, Notes: "Hand wash", Photo: cover}, wantPhoto: true},
		{name: "nothing to read", in: service.SuggestCareIconsInput{ItemID: itemID, Notes: "   "}, wantErr: service.ErrCareIconsNoSource},
		{name: "photo not on this item", in: service.SuggestCareIconsInput{ItemID: itemID, Photo: "/images/items/other.png"}, wantErr: service.ErrItemNotFound},
		{name: "photo unreadable", in: service.SuggestCareIconsInput{ItemID: itemID, Photo: cover}, readErr: assert.AnError, wantErr: service.ErrCareUnavailable},
		{name: "ai finds nothing", in: service.SuggestCareIconsInput{ItemID: itemID, Notes: "Lovely"}, wantNotes: "Lovely", aiErr: ai.ErrNoCareInstructions, wantErr: service.ErrCareIconsNotFound},
		{name: "ai fails", in: service.SuggestCareIconsInput{ItemID: itemID, Notes: "Hand wash"}, wantNotes: "Hand wash", aiErr: assert.AnError, wantErr: service.ErrCareUnavailable},
		{name: "missing item", in: service.SuggestCareIconsInput{ItemID: itemID, Notes: "Hand wash"}, getErr: pgx.ErrNoRows, wantErr: service.ErrItemNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockItemQueries(t)
			photos := mocks.NewMockImageStorage(t)
			care := mocks.NewMockCareAdvisor(t)
			svc := service.NewItemService(service.NewItemServiceInput{
				Logger:  slog.New(slog.DiscardHandler),
				Queries: store,
				Images:  service.ItemImagePipeline{Storage: photos},
				AI:      service.ItemAI{Care: care},
			})
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
			switch {
			case tt.wantErr == service.ErrCareIconsNoSource:
			case tt.getErr != nil:
				store.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{}, tt.getErr)
			default:
				expectItemWithPhotos(store, item, nil)
			}
			if tt.wantPhoto || tt.readErr != nil {
				photos.EXPECT().GetImage(mock.Anything, coverKey).Return(testPNG, "image/png", tt.readErr)
			}
			if tt.wantPhoto || tt.wantNotes != "" {
				care.EXPECT().ReadCareIcons(mock.Anything, mock.MatchedBy(func(in ai.CareIconsInput) bool {
					if in.Item.Name != "Merino Crew" || len(in.Item.Materials) != 1 {
						return false
					}
					if tt.wantPhoto {
						return in.Photo != nil && in.Photo.Base64 != "" && in.Notes == ""
					}
					return in.Photo == nil && in.Notes == tt.wantNotes
				})).Return(rows, tt.aiErr)
			}

			got, err := svc.SuggestCareIcons(ctx, tt.in)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, rows, got)
		})
	}
}
