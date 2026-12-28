package store_test

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"log/slog"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestIntegrationPhotoColourBackfill(t *testing.T) {
	t.Parallel()
	env := setupWearStore(t)
	alice := createUser(t, env.pool)
	bob := createUser(t, env.pool)
	navy := cutoutPNG(t, color.NRGBA{R: 31, G: 42, B: 68, A: 255})
	white := cutoutPNG(t, color.NRGBA{R: 247, G: 246, B: 242, A: 255})
	photos := fakePhotos{}
	colourStore := store.NewPhotoColourStore(env.pool)
	logger := slog.New(slog.DiscardHandler)
	processor := processors.PhotoColourBackfill{Logger: logger, Svc: service.NewPhotoColourBackfill(service.NewPhotoColourBackfillInput{Logger: logger, Store: colourStore, Photos: photos})}

	tests := []struct {
		name, cover, swatch, want string
		owner                     uuid.UUID
		image                     []byte
		candidate, save           bool
		newCover                  string
	}{
		{name: "empty", owner: alice, cover: "/images/items/navy.png", image: navy, candidate: true, want: "Navy"},
		{name: "another owner", owner: bob, cover: "/images/items/white.png", image: white, candidate: true, want: "White"},
		{name: "user set", owner: bob, cover: "/images/items/pink.png", image: navy, swatch: "Pink", want: "Pink"},
		{name: "opaque cover and a cut-out extra", owner: alice, cover: "/images/items/full.png", image: opaquePNG(t), candidate: true},
		{name: "external cover", owner: alice, cover: "https://shop.example/coat.png"},
		{name: "no cover", owner: alice},
		{name: "empty swatch left empty", owner: alice, cover: "/images/items/navy.png", image: navy, save: true, candidate: true, want: "Navy"},
		{name: "cleared swatch", owner: alice, cover: "/images/items/navy.png", image: navy, swatch: "Pink", save: true},
		{name: "new cover after clear", owner: alice, cover: "/images/items/navy.png", swatch: "Pink", save: true, newCover: "/images/items/white.png", image: white, candidate: true, want: "White"},
	}
	ids := make([]uuid.UUID, len(tests))
	var eligible []uuid.UUID
	for i, tt := range tests {
		ctx := authContext(t.Context(), tt.owner)
		item, err := env.items.CreateItem(ctx, tt.owner, service.CreateItemInput{Name: tt.name, Category: "Tops", ImageURL: tt.cover, ColorSwatch: tt.swatch})
		require.NoError(t, err)
		ids[i] = item.ID
		if tt.save {
			item, err = env.items.UpdateItem(ctx, item.ID, service.UpdateItemInput{Name: "Renamed", Category: "Tops"})
			require.NoError(t, err)
		}
		if tt.newCover != "" {
			item, err = env.items.UpdateItem(ctx, item.ID, service.UpdateItemInput{Name: item.Name, Category: "Tops", ImageURL: tt.newCover})
			require.NoError(t, err)
		}
		if tt.image != nil {
			photos[item.ImageURL[len("/images/"):]] = tt.image
		}
		if tt.candidate {
			eligible = append(eligible, item.ID)
		}
	}
	photos["items/extra.png"] = navy
	_, err := env.owner.Exec(t.Context(), `INSERT INTO item_photos (user_id, item_id, image_url) VALUES ($1, $2, '/images/items/extra.png')`, alice, ids[3])
	require.NoError(t, err)

	batch, err := colourStore.ListCoverPhotosNeedingSwatch(t.Context(), service.CoverPhotoBatch{Limit: 1})
	require.NoError(t, err)
	require.Len(t, batch, 1)
	candidates, err := colourStore.ListCoverPhotosNeedingSwatch(t.Context(), service.CoverPhotoBatch{Limit: 10})
	require.NoError(t, err)
	next, err := colourStore.ListCoverPhotosNeedingSwatch(t.Context(), service.CoverPhotoBatch{After: batch[0].ItemID, Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, candidates[1:], next)
	var gotIDs []uuid.UUID
	for _, c := range candidates {
		gotIDs = append(gotIDs, c.ItemID)
	}
	assert.ElementsMatch(t, eligible, gotIDs)

	require.NoError(t, processor.Process(t.Context(), nil))

	for i, tt := range tests {
		item, err := env.items.GetItem(authContext(t.Context(), tt.owner), ids[i])
		require.NoError(t, err)
		assert.Equal(t, tt.want, item.ColorSwatch, tt.name)
	}
	candidates, err = colourStore.ListCoverPhotosNeedingSwatch(t.Context(), service.CoverPhotoBatch{Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, candidates, "opaque covers aren't repeatedly scanned")
	require.NoError(t, processor.Process(t.Context(), nil))
}

func TestIntegrationPhotoColourBackfillContinuesPastReadError(t *testing.T) {
	t.Parallel()
	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	for _, key := range []string{"first", "second"} {
		_, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: key, Category: "Tops", ImageURL: fmt.Sprintf("/images/%s.png", key)})
		require.NoError(t, err)
	}
	colourStore := store.NewPhotoColourStore(env.pool)
	candidates, err := colourStore.ListCoverPhotosNeedingSwatch(t.Context(), service.CoverPhotoBatch{Limit: 2})
	require.NoError(t, err)
	require.Len(t, candidates, 2)
	photos := coverReadFailure{broken: candidates[0].ImageURL[len("/images/"):], cutout: cutoutPNG(t, color.NRGBA{R: 31, G: 42, B: 68, A: 255})}
	backfill := service.NewPhotoColourBackfill(service.NewPhotoColourBackfillInput{Logger: slog.New(slog.DiscardHandler), Store: colourStore, Photos: photos})

	filled, err := backfill.Run(t.Context())
	require.ErrorIs(t, err, errCoverRead)
	assert.Equal(t, 1, filled)

	remaining, err := colourStore.ListCoverPhotosNeedingSwatch(t.Context(), service.CoverPhotoBatch{Limit: 2})
	require.NoError(t, err)
	assert.Equal(t, candidates[:1], remaining, "the failure stays eligible for a retry without blocking later covers")
}

func TestIntegrationSetCoverPhotoSwatch(t *testing.T) {
	t.Parallel()
	env := setupWearStore(t)
	owner := createUser(t, env.pool)
	other := createUser(t, env.pool)
	ctx := authContext(t.Context(), owner)
	colourStore := store.NewPhotoColourStore(env.pool)
	tests := []struct {
		name, swatch, writeURL, want string
		wrongUser, save              bool
	}{
		{name: "current empty cover", writeURL: "/images/current.png", want: "Navy"},
		{name: "stale cover", writeURL: "/images/previous.png"},
		{name: "user swatch added before save", swatch: "Pink", writeURL: "/images/current.png", want: "Pink"},
		{name: "user clears a previous swatch", swatch: "Pink", save: true, writeURL: "/images/current.png"},
		{name: "user leaves swatch empty while backfill is measuring", save: true, writeURL: "/images/current.png", want: "Navy"},
		{name: "another owner", writeURL: "/images/current.png", wrongUser: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item, err := env.items.CreateItem(ctx, owner, service.CreateItemInput{Name: tt.name, Category: "Tops", ImageURL: "/images/current.png", ColorSwatch: tt.swatch})
			require.NoError(t, err)
			if tt.save {
				_, err := env.items.UpdateItem(ctx, item.ID, service.UpdateItemInput{Name: tt.name, Category: "Tops"})
				require.NoError(t, err)
			}
			writer := ctx
			if tt.wrongUser {
				writer = authContext(t.Context(), other)
			}

			_, err = colourStore.SetCoverPhotoSwatch(writer, service.SetCoverPhotoSwatchInput{ItemID: item.ID, ImageURL: tt.writeURL, Swatch: "Navy"})
			require.NoError(t, err)

			got, err := env.items.GetItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.ColorSwatch, "cover %s", got.ImageURL)
		})
	}
}

var errCoverRead = errors.New("test storage read failed")

type coverReadFailure struct {
	broken string
	cutout []byte
}

func (r coverReadFailure) GetImage(_ context.Context, key string) ([]byte, string, error) {
	if key == r.broken {
		return nil, "", errCoverRead
	}
	if strings.HasPrefix(key, r.broken) {
		return nil, "", service.ErrNotFound
	}
	return r.cutout, "image/png", nil
}
