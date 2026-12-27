package service_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitPhotoLightBackfill(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())
	cover := service.PhotoLightCandidate{UserID: userID, ItemID: itemID, ImageURL: "/images/items/u/sock.png"}
	extra := service.PhotoLightCandidate{UserID: userID, ItemID: itemID, PhotoID: uuid.NullUUID{UUID: photoID, Valid: true}, ImageURL: "/images/items/u/back.png"}
	external := service.PhotoLightCandidate{UserID: userID, ItemID: itemID, ImageURL: "https://shop.example/sock.jpg"}
	white := lightnessPNG(t, color.NRGBA{R: 0xF7, G: 0xF7, B: 0xF5, A: 0xFF})
	navy := lightnessPNG(t, color.NRGBA{R: 0x1F, G: 0x2A, B: 0x44, A: 0xFF})

	tests := []struct {
		name     string
		setup    func(*mocks.MockPhotoLightStore, *mocks.MockPhotoReader)
		wantDone int
		wantErr  bool
	}{
		{
			name: "nothing to measure",
			setup: func(s *mocks.MockPhotoLightStore, _ *mocks.MockPhotoReader) {
				s.EXPECT().ListPhotosNeedingLight(mock.Anything, service.PhotoLightBatch).Return(nil, nil).Once()
			},
		},
		{
			name: "measures the thumbnail of each photo as its owner",
			setup: func(s *mocks.MockPhotoLightStore, p *mocks.MockPhotoReader) {
				s.EXPECT().ListPhotosNeedingLight(mock.Anything, service.PhotoLightBatch).Return([]service.PhotoLightCandidate{cover, extra}, nil).Once()
				s.EXPECT().ListPhotosNeedingLight(mock.Anything, service.PhotoLightBatch).Return(nil, nil).Once()
				p.EXPECT().GetImage(mock.Anything, "items/u/sock.png.thumb480").Return(white, "image/png", nil)
				p.EXPECT().GetImage(mock.Anything, "items/u/back.png.thumb480").Return(nil, "", service.ErrNotFound)
				p.EXPECT().GetImage(mock.Anything, "items/u/back.png").Return(navy, "image/png", nil)
				s.EXPECT().SetPhotoLuminance(mock.MatchedBy(ownedBy(userID)), mock.MatchedBy(luminanceFor(cover, 0.85, 1))).Return(nil)
				s.EXPECT().SetPhotoLuminance(mock.MatchedBy(ownedBy(userID)), mock.MatchedBy(luminanceFor(extra, 0, 0.05))).Return(nil)
			},
			wantDone: 2,
		},
		{
			name: "a missing photo or a shop link is marked unknown so it isn't retried",
			setup: func(s *mocks.MockPhotoLightStore, p *mocks.MockPhotoReader) {
				s.EXPECT().ListPhotosNeedingLight(mock.Anything, service.PhotoLightBatch).Return([]service.PhotoLightCandidate{cover, external}, nil).Once()
				s.EXPECT().ListPhotosNeedingLight(mock.Anything, service.PhotoLightBatch).Return(nil, nil).Once()
				p.EXPECT().GetImage(mock.Anything, mock.Anything).Return(nil, "", service.ErrNotFound)
				s.EXPECT().SetPhotoLuminance(mock.Anything, service.SetPhotoLuminanceInput{ItemID: itemID, ImageURL: cover.ImageURL}).Return(nil)
				s.EXPECT().SetPhotoLuminance(mock.Anything, service.SetPhotoLuminanceInput{ItemID: itemID, ImageURL: external.ImageURL}).Return(nil)
			},
			wantDone: 2,
		},
		{
			name: "an undecodable photo is marked unknown",
			setup: func(s *mocks.MockPhotoLightStore, p *mocks.MockPhotoReader) {
				s.EXPECT().ListPhotosNeedingLight(mock.Anything, service.PhotoLightBatch).Return([]service.PhotoLightCandidate{cover}, nil).Once()
				s.EXPECT().ListPhotosNeedingLight(mock.Anything, service.PhotoLightBatch).Return(nil, nil).Once()
				p.EXPECT().GetImage(mock.Anything, "items/u/sock.png.thumb480").Return([]byte("not an image"), "image/png", nil)
				s.EXPECT().SetPhotoLuminance(mock.Anything, service.SetPhotoLuminanceInput{ItemID: itemID, ImageURL: cover.ImageURL}).Return(nil)
			},
			wantDone: 1,
		},
		{
			name: "a storage outage stops the run without marking anything",
			setup: func(s *mocks.MockPhotoLightStore, p *mocks.MockPhotoReader) {
				s.EXPECT().ListPhotosNeedingLight(mock.Anything, service.PhotoLightBatch).Return([]service.PhotoLightCandidate{cover, extra}, nil).Once()
				p.EXPECT().GetImage(mock.Anything, "items/u/sock.png.thumb480").Return(nil, "", assert.AnError)
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockPhotoLightStore(t)
			photos := mocks.NewMockPhotoReader(t)
			tt.setup(store, photos)
			now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
			backfill := service.NewPhotoLightBackfill(service.NewPhotoLightBackfillInput{
				Logger: slog.New(slog.DiscardHandler), Store: store, Photos: photos, Now: func() time.Time { return now },
			})

			done, err := backfill.Run(t.Context())

			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantDone, done)
		})
	}
}

func TestUnitPhotoLightBackfillStopsAtItsBudget(t *testing.T) {
	t.Parallel()

	store := mocks.NewMockPhotoLightStore(t)
	clock := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	backfill := service.NewPhotoLightBackfill(service.NewPhotoLightBackfillInput{
		Logger: slog.New(slog.DiscardHandler), Store: store, Photos: mocks.NewMockPhotoReader(t),
		Now: func() time.Time { clock = clock.Add(service.PhotoLightBudget / 3); return clock },
	})
	stuck := service.PhotoLightCandidate{UserID: uuid.Must(uuid.NewV7()), ItemID: uuid.Must(uuid.NewV7()), ImageURL: "https://shop.example/x.jpg"}
	store.EXPECT().ListPhotosNeedingLight(mock.Anything, service.PhotoLightBatch).Return([]service.PhotoLightCandidate{stuck, stuck, stuck}, nil).Once()
	store.EXPECT().SetPhotoLuminance(mock.Anything, mock.Anything).Return(nil).Once()

	done, err := backfill.Run(t.Context())

	require.NoError(t, err)
	assert.Equal(t, 1, done, "the budget is checked before each photo, not only between batches")
}

func ownedBy(userID uuid.UUID) func(context.Context) bool {
	return func(ctx context.Context) bool { return identity.GetFromContext(ctx).UserID == userID }
}

func luminanceFor(c service.PhotoLightCandidate, lo, hi float32) func(service.SetPhotoLuminanceInput) bool {
	return func(in service.SetPhotoLuminanceInput) bool {
		return in.ItemID == c.ItemID && in.PhotoID == c.PhotoID && in.ImageURL == c.ImageURL && in.Luminance != nil && *in.Luminance >= lo && *in.Luminance <= hi
	}
}

func lightnessPNG(t *testing.T, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 4; y < 12; y++ {
		for x := 4; x < 12; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}
