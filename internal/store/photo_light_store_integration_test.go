package store_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestIntegrationPhotoLightBackfill(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	aliceID := createUser(t, env.pool)
	bobID := createUser(t, env.pool)
	alice := authContext(t.Context(), aliceID)
	bob := authContext(t.Context(), bobID)
	sock, err := env.items.CreateItem(alice, aliceID, service.CreateItemInput{Name: "White sock", Category: "Accessories", ImageURL: "/images/items/a/white.png"})
	require.NoError(t, err)
	jumper, err := env.items.CreateItem(bob, bobID, service.CreateItemInput{Name: "Navy jumper", Category: "Outerwear", ImageURL: "/images/items/b/navy.png"})
	require.NoError(t, err)
	shop, err := env.items.CreateItem(alice, aliceID, service.CreateItemInput{Name: "Linked shirt", Category: "Tops", ImageURL: "https://shop.example/shirt.jpg"})
	require.NoError(t, err)
	_, err = env.owner.Exec(t.Context(), `INSERT INTO item_photos (user_id, item_id, image_url) VALUES ($1, $2, '/images/items/a/kept.jpg')`, aliceID, sock.ID)
	require.NoError(t, err)
	photos := fakePhotos{
		"items/a/white.png": cutoutPNG(t, color.NRGBA{R: 0xF7, G: 0xF7, B: 0xF5, A: 0xFF}),
		"items/b/navy.png":  cutoutPNG(t, color.NRGBA{R: 0x1F, G: 0x2A, B: 0x44, A: 0xFF}),
		"items/a/kept.jpg":  opaquePNG(t),
	}
	backfill := service.NewPhotoLightBackfill(service.NewPhotoLightBackfillInput{Logger: slog.New(slog.DiscardHandler), Store: store.NewPhotoLightStore(env.pool), Photos: photos})

	done, err := backfill.Run(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 3, done, "the shop link is never listed")

	tests := []struct {
		name        string
		query       string
		id          uuid.UUID
		wantLo      float32
		wantHi      float32
		wantChecked bool
	}{
		{name: "white cut-out is light", query: `SELECT image_luminance, image_luminance_checked_at IS NOT NULL FROM items WHERE id = $1`, id: sock.ID, wantLo: 0.85, wantHi: 1, wantChecked: true},
		{name: "another user's navy cut-out is measured as theirs", query: `SELECT image_luminance, image_luminance_checked_at IS NOT NULL FROM items WHERE id = $1`, id: jumper.ID, wantLo: 0, wantHi: 0.05, wantChecked: true},
		{name: "a photo that kept its background stays unknown", query: `SELECT photo_luminance, photo_luminance_checked_at IS NOT NULL FROM item_photos WHERE item_id = $1`, id: sock.ID, wantChecked: true},
		{name: "a shop link isn't measured", query: `SELECT image_luminance, image_luminance_checked_at IS NOT NULL FROM items WHERE id = $1`, id: shop.ID},
	}
	for _, tt := range tests {
		luminance, checked := photoLightRow(t, env.owner, tt.query, tt.id)
		assert.Equal(t, tt.wantChecked, checked, tt.name)
		if tt.wantHi == 0 {
			assert.Nil(t, luminance, tt.name)
			continue
		}
		require.NotNil(t, luminance, tt.name)
		assert.GreaterOrEqual(t, *luminance, tt.wantLo, tt.name)
		assert.LessOrEqual(t, *luminance, tt.wantHi, tt.name)
	}

	again, err := backfill.Run(t.Context())
	require.NoError(t, err)
	assert.Zero(t, again, "a second run has nothing left to do")

	got, err := env.items.GetItem(alice, sock.ID)
	require.NoError(t, err)
	require.NotNil(t, got.ImageLuminance)
	assert.Greater(t, *got.ImageLuminance, float32(0.85))
	require.Len(t, got.Photos, 1)
	assert.Nil(t, got.Photos[0].Luminance)

	require.NoError(t, env.items.SetItemPhotoAsCover(alice, sock.ID, got.Photos[0].ID))
	swapped, err := env.items.GetItem(alice, sock.ID)
	require.NoError(t, err)
	assert.Nil(t, swapped.ImageLuminance, "the cover takes the new photo's luminance")
	require.Len(t, swapped.Photos, 1)
	require.NotNil(t, swapped.Photos[0].Luminance)
	assert.Equal(t, *got.ImageLuminance, *swapped.Photos[0].Luminance, "the old cover keeps its luminance")

	_, err = env.items.UpdateItem(bob, jumper.ID, service.UpdateItemInput{Name: "Navy jumper", Category: "Outerwear", ImageURL: "/images/items/b/new.png"})
	require.NoError(t, err)
	luminance, checked := photoLightRow(t, env.owner, `SELECT image_luminance, image_luminance_checked_at IS NOT NULL FROM items WHERE id = $1`, jumper.ID)
	assert.Nil(t, luminance, "a new cover goes back to unknown")
	assert.False(t, checked)
}

func photoLightRow(t *testing.T, pool *pgxpool.Pool, query string, id uuid.UUID) (*float32, bool) {
	t.Helper()
	var luminance *float32
	var checked bool
	require.NoError(t, pool.QueryRow(t.Context(), query, id).Scan(&luminance, &checked))
	return luminance, checked
}

type fakePhotos map[string][]byte

func (f fakePhotos) GetImage(_ context.Context, key string) ([]byte, string, error) {
	if data, ok := f[key]; ok {
		return data, "image/png", nil
	}
	return nil, "", service.ErrNotFound
}

func cutoutPNG(t *testing.T, c color.NRGBA) []byte {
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

func opaquePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			img.SetNRGBA(x, y, color.NRGBA{R: 0xF0, G: 0xF0, B: 0xF0, A: 0xFF})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}
