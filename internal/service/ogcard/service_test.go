package ogcard_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ogcard"
	"gothreads/internal/service/ogcard/mocks"
)

func TestUnitServicePNG(t *testing.T) {
	t.Parallel()

	renderer := newTestRenderer(t)
	in := testPNGInput(testOutfitID)
	key := ogcard.Key(in)
	photo := encode(t, photoLike(400, 300))
	missing := fmt.Errorf("s3: %w", service.ErrNotFound)
	flaky := errors.New("s3: 503 slow down")

	tests := []struct {
		name         string
		setup        func(store *mocks.MockImageStore)
		wantBytes    []byte
		wantDegraded bool
	}{
		{
			name: "cached card is served without rendering",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return([]byte("cached"), "image/png", nil)
			},
			wantBytes: []byte("cached"),
		},
		{
			name: "renders with the hero thumbnail and caches it",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg.thumb480").Return(photo, "image/jpeg", nil)
				store.EXPECT().PutImage(mock.Anything, key, mock.Anything, "image/png").Return(nil)
			},
		},
		{
			name: "falls back to the hero original when it has no thumbnail",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg.thumb480").Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg").Return(photo, "image/png", nil)
				store.EXPECT().PutImage(mock.Anything, key, mock.Anything, "image/png").Return(nil)
			},
		},
		{
			name: "missing hero falls back to piece thumbnails then originals",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", missing)
				expectMissingHero(store, missing)
				store.EXPECT().GetImage(mock.Anything, "items/u/blazer.png.thumb480").Return(photo, "image/png", nil)
				store.EXPECT().GetImage(mock.Anything, "items/u/chinos.png.thumb480").Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "items/u/chinos.png").Return(photo, "image/png", nil)
				store.EXPECT().GetImage(mock.Anything, "items/u/loafers.png.thumb480").Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "items/u/loafers.png").Return([]byte("not an image"), "image/png", nil)
				store.EXPECT().PutImage(mock.Anything, key, mock.Anything, "image/png").Return(nil)
			},
		},
		{
			name: "an oversized hero is skipped for the collage and the card is still cached",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg.thumb480").Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg").Return(pngHeader(t, 8000, 6000), "image/png", nil)
				expectPieceThumbs(store, photo)
				store.EXPECT().PutImage(mock.Anything, key, mock.Anything, "image/png").Return(nil)
			},
		},
		{
			name: "a storage error on the hero renders without caching",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg.thumb480").Return(nil, "", flaky)
				expectPieceThumbs(store, photo)
			},
			wantDegraded: true,
		},
		{
			name: "a storage error on a piece renders without caching",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", missing)
				expectMissingHero(store, missing)
				store.EXPECT().GetImage(mock.Anything, "items/u/blazer.png.thumb480").Return(photo, "image/png", nil)
				store.EXPECT().GetImage(mock.Anything, "items/u/chinos.png.thumb480").Return(nil, "", flaky)
				store.EXPECT().GetImage(mock.Anything, "items/u/loafers.png.thumb480").Return(photo, "image/png", nil)
			},
			wantDegraded: true,
		},
		{
			name: "a storage error reading the cached card still renders and caches",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", flaky)
				store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg.thumb480").Return(photo, "image/jpeg", nil)
				store.EXPECT().PutImage(mock.Anything, key, mock.Anything, "image/png").Return(nil)
			},
		},
		{
			name: "a failed cache write still returns the card",
			setup: func(store *mocks.MockImageStore) {
				store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", missing)
				store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg.thumb480").Return(photo, "image/jpeg", nil)
				store.EXPECT().PutImage(mock.Anything, key, mock.Anything, "image/png").Return(errors.New("bucket down"))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockImageStore(t)
			tt.setup(store)
			svc := newTestService(store, renderer, 0)

			got, err := svc.PNG(t.Context(), in)

			require.NoError(t, err)
			assert.Equal(t, tt.wantDegraded, got.Degraded)
			if tt.wantBytes != nil {
				assert.Equal(t, tt.wantBytes, got.Data)
				return
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(got.Data))
			require.NoError(t, err)
			assert.Equal(t, image.Pt(ogcard.Width, ogcard.Height), image.Pt(cfg.Width, cfg.Height))
		})
	}
}

func TestUnitServicePNGSharesConcurrentRenders(t *testing.T) {
	t.Parallel()

	renderer := newTestRenderer(t)
	photo := encode(t, photoLike(400, 300))

	synctest.Test(t, func(t *testing.T) {
		in := testPNGInput(testOutfitID)
		key := ogcard.Key(in)
		release := make(chan struct{})
		store := mocks.NewMockImageStore(t)
		store.EXPECT().GetImage(mock.Anything, key).Return(nil, "", service.ErrNotFound).Once()
		store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg.thumb480").
			RunAndReturn(func(context.Context, string) ([]byte, string, error) {
				<-release
				return photo, "image/jpeg", nil
			}).Once()
		store.EXPECT().PutImage(mock.Anything, key, mock.Anything, "image/png").Return(nil).Once()
		svc := newTestService(store, renderer, 0)

		results := make([]ogcard.PNG, 5)
		var wg sync.WaitGroup
		for i := range results {
			wg.Go(func() {
				got, err := svc.PNG(t.Context(), in)
				assert.NoError(t, err)
				results[i] = got
			})
		}
		synctest.Wait()
		close(release)
		wg.Wait()

		for _, got := range results {
			assert.Equal(t, results[0].Data, got.Data)
		}
	})
}

func TestUnitServicePNGLimitsConcurrentRenders(t *testing.T) {
	t.Parallel()

	renderer := newTestRenderer(t)
	photo := encode(t, photoLike(400, 300))

	synctest.Test(t, func(t *testing.T) {
		first, second := testPNGInput(testOutfitID), testPNGInput(uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-0000000000bb")))
		release := make(chan struct{})
		var loading atomic.Int32
		store := mocks.NewMockImageStore(t)
		store.EXPECT().GetImage(mock.Anything, ogcard.Key(first)).Return(nil, "", service.ErrNotFound)
		store.EXPECT().GetImage(mock.Anything, ogcard.Key(second)).Return(nil, "", service.ErrNotFound)
		store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg.thumb480").
			RunAndReturn(func(context.Context, string) ([]byte, string, error) {
				loading.Add(1)
				<-release
				return photo, "image/jpeg", nil
			}).Times(2)
		store.EXPECT().PutImage(mock.Anything, mock.Anything, mock.Anything, "image/png").Return(nil).Times(2)
		svc := newTestService(store, renderer, 1)

		var wg sync.WaitGroup
		for _, in := range []ogcard.PNGInput{first, second} {
			wg.Go(func() {
				_, err := svc.PNG(t.Context(), in)
				assert.NoError(t, err)
			})
		}
		synctest.Wait()

		assert.Equal(t, int32(1), loading.Load())

		close(release)
		wg.Wait()

		assert.Equal(t, int32(2), loading.Load())
	})
}

func TestUnitServicePurgeOwner(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{name: "deletes every card the owner has"},
		{name: "storage failure", err: errors.New("bucket down"), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockImageStore(t)
			store.EXPECT().DeletePrefix(mock.Anything, "og/0190a8a0-0000-7000-8000-000000000001/").Return(3, tt.err)
			svc := newTestService(store, nil, 0)

			err := svc.PurgeOwner(t.Context(), testOwnerID)

			if tt.wantErr {
				require.ErrorIs(t, err, tt.err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitKey(t *testing.T) {
	t.Parallel()

	card := testCard()

	got := ogcard.Key(testPNGInput(testOutfitID))

	assert.Equal(t, fmt.Sprintf("og/0190a8a0-0000-7000-8000-000000000001/0190a8a0-0000-7000-8000-0000000000aa/%s.png", card.Version()), got)
}

var (
	testOwnerID  = uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-000000000001"))
	testOutfitID = uuid.Must(uuid.FromString("0190a8a0-0000-7000-8000-0000000000aa"))
)

func testPNGInput(outfitID uuid.UUID) ogcard.PNGInput {
	return ogcard.PNGInput{OwnerID: testOwnerID, OutfitID: outfitID, Card: testCard()}
}

func newTestService(store ogcard.ImageStore, renderer *ogcard.Renderer, maxRenders int) *ogcard.Service {
	return ogcard.NewService(ogcard.NewServiceInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: store, Renderer: renderer, MaxRenders: maxRenders,
	})
}

func expectMissingHero(store *mocks.MockImageStore, missing error) {
	store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg.thumb480").Return(nil, "", missing)
	store.EXPECT().GetImage(mock.Anything, "outfits/u/cover.jpg").Return(nil, "", missing)
}

func expectPieceThumbs(store *mocks.MockImageStore, photo []byte) {
	for _, key := range []string{"items/u/blazer.png.thumb480", "items/u/chinos.png.thumb480", "items/u/loafers.png.thumb480"} {
		store.EXPECT().GetImage(mock.Anything, key).Return(photo, "image/png", nil)
	}
}

// pngHeader is a PNG whose IHDR claims w×h; only image.DecodeConfig can read it.
func pngHeader(t *testing.T, w, h uint32) []byte {
	t.Helper()
	data := encode(t, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	binary.BigEndian.PutUint32(data[16:], w)
	binary.BigEndian.PutUint32(data[20:], h)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	return data
}
