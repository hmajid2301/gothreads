package ogcard_test

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/ogcard"
	"gothreads/internal/service/ogcard/mocks"
)

func TestUnitServicePNG(t *testing.T) {
	t.Parallel()

	renderer := newTestRenderer(t)
	ownerID := uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-000000000001"))
	outfitID := uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-0000000000aa"))
	card := testCard()
	in := ogcard.PNGInput{OwnerID: ownerID, OutfitID: outfitID, Card: card}
	key := ogcard.Key(in)
	photo := encode(t, photoLike(400, 300))
	missing := errors.New("not found")

	tests := []struct {
		name      string
		setup     func(store *mocks.MockImageStore)
		wantBytes []byte
	}{
		{
			name: "cached card is served without rendering",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return([]byte("cached"), "image/png", nil)
			},
			wantBytes: []byte("cached"),
		},
		{
			name: "renders with the hero and caches it",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg").Return(photo, "image/png", nil)
				store.EXPECT().PutImage(mock.Anything, key, mock.Anything, "image/png").Return(nil)
			},
		},
		{
			name: "missing hero falls back to piece thumbnails then originals",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg").Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "items/u/blazer.png.thumb480").Return(photo, "image/png", nil)
				store.EXPECT().GetImage(mock.Anything, "items/u/chinos.png.thumb480").Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "items/u/chinos.png").Return(photo, "image/png", nil)
				store.EXPECT().GetImage(mock.Anything, "items/u/loafers.png.thumb480").Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "items/u/loafers.png").Return([]byte("not an image"), "image/png", nil)
				store.EXPECT().PutImage(mock.Anything, key, mock.Anything, "image/png").Return(nil)
			},
		},
		{
			name: "a failed cache write still returns the card",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg").Return(photo, "image/png", nil)
				store.EXPECT().PutImage(mock.Anything, key, mock.Anything, "image/png").Return(errors.New("bucket down"))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockImageStore(t)
			tt.setup(store)
			svc := ogcard.NewService(ogcard.NewServiceInput{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: store, Renderer: renderer})

			got, err := svc.PNG(t.Context(), in)

			require.NoError(t, err)
			if tt.wantBytes != nil {
				assert.Equal(t, tt.wantBytes, got)
				return
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(got))
			require.NoError(t, err)
			assert.Equal(t, image.Pt(ogcard.Width, ogcard.Height), image.Pt(cfg.Width, cfg.Height))
		})
	}
}

func TestUnitKey(t *testing.T) {
	t.Parallel()

	ownerID := uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-000000000001"))
	outfitID := uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-0000000000aa"))
	card := testCard()

	got := ogcard.Key(ogcard.PNGInput{OwnerID: ownerID, OutfitID: outfitID, Card: card})

	assert.Equal(t, fmt.Sprintf("og/0190a8a0-0000-7000-8000-000000000001/0190a8a0-0000-7000-8000-0000000000aa/%s.png", card.Version()), got)
}
