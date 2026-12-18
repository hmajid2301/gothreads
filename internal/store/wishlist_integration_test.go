package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestIntegrationWishlistListingBrand(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	ctx := authContext(t.Context(), createUser(t, pool))
	other := authContext(t.Context(), createUser(t, pool))
	wants := store.NewWishlistStore(pool)
	want, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantStyle, Name: "Chore jacket", CandidateURLs: []string{"https://shop.example/one", "https://shop.example/two"}})
	require.NoError(t, err)
	require.Len(t, want.Links, 2)

	first := service.WantLinkKey{WantID: want.ID, LinkID: want.Links[0].ID}
	second := service.WantLinkKey{WantID: want.ID, LinkID: want.Links[1].ID}
	edit := service.SetWantLinkBrandInput{Key: first, Brand: "Carhartt"}
	require.ErrorIs(t, wants.SetWantLinkBrand(other, edit), service.ErrNotFound)
	require.NoError(t, wants.SetWantLinkBrand(ctx, edit))
	require.NoError(t, wants.SetWantLinkPreview(ctx, service.SetWantLinkPreviewInput{Key: first, URL: want.Links[0].URL, Brand: "Wrong"}))
	require.NoError(t, wants.SetWantLinkPreview(ctx, service.SetWantLinkPreviewInput{Key: second, URL: want.Links[1].URL, Brand: "Uniqlo"}))
	require.ErrorIs(t, wants.SetWantLinkPreview(ctx, service.SetWantLinkPreviewInput{Key: second, URL: "https://shop.example/stale", Brand: "Wrong"}), service.ErrNotFound)

	got, err := wants.GetWant(ctx, want.ID)
	require.NoError(t, err)
	require.Equal(t, "Carhartt", got.Links[0].Brand)
	require.Equal(t, "Uniqlo", got.Links[1].Brand)
}

func TestIntegrationWishlistPhotos(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	ctx := authContext(t.Context(), createUser(t, pool))
	other := authContext(t.Context(), createUser(t, pool))
	wants := store.NewWishlistStore(pool)
	image := service.WantLinkImage{Data: []byte{1, 2, 3}, ContentType: "image/jpeg"}
	want, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantStyle, Name: "Boots", URL: "https://shop.example/boots", Photo: &image})
	require.NoError(t, err)
	require.Len(t, want.PhotoIDs, 1)
	require.Len(t, want.Links, 1)
	unrelated, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantStyle, Name: "Another want"})
	require.NoError(t, err)
	linkID := want.Links[0].ID

	_, err = wants.AddWantPhoto(other, service.AddWantPhotoInput{WantID: want.ID, Image: image})
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = wants.AddWantPhoto(ctx, service.AddWantPhotoInput{WantID: unrelated.ID, LinkID: &linkID, Image: image})
	require.ErrorIs(t, err, service.ErrNotFound)

	second, err := wants.AddWantPhoto(ctx, service.AddWantPhotoInput{WantID: want.ID, Image: image})
	require.NoError(t, err)
	listing, err := wants.AddWantPhoto(ctx, service.AddWantPhotoInput{WantID: want.ID, LinkID: &linkID, Image: image})
	require.NoError(t, err)

	got, err := wants.GetWant(ctx, want.ID)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{want.PhotoIDs[0], second}, got.PhotoIDs)
	require.Equal(t, []uuid.UUID{listing}, got.Links[0].PhotoIDs)
	list, err := wants.ListWants(ctx)
	require.NoError(t, err)
	require.Contains(t, list, got)

	key := service.WantPhotoKey{WantID: want.ID, LinkID: &linkID, PhotoID: listing}
	stored, err := wants.GetWantPhoto(ctx, key)
	require.NoError(t, err)
	require.Equal(t, image, stored)
	_, err = wants.GetWantPhoto(other, key)
	require.ErrorIs(t, err, service.ErrNotFound)
	wrongScope := service.WantPhotoKey{WantID: want.ID, PhotoID: listing}
	_, err = wants.GetWantPhoto(ctx, wrongScope)
	require.ErrorIs(t, err, service.ErrNotFound)
	require.ErrorIs(t, wants.RemoveWantPhoto(ctx, wrongScope), service.ErrNotFound)
	require.ErrorIs(t, wants.RemoveWantPhoto(other, key), service.ErrNotFound)

	require.NoError(t, wants.RemoveWantPhoto(ctx, service.WantPhotoKey{WantID: want.ID, PhotoID: second}))
	require.NoError(t, wants.RemoveWantLink(ctx, service.WantLinkKey{WantID: want.ID, LinkID: linkID}))
	_, err = wants.GetWantPhoto(ctx, key)
	require.ErrorIs(t, err, service.ErrNotFound)
	got, err = wants.GetWant(ctx, want.ID)
	require.NoError(t, err)
	require.Equal(t, want.PhotoIDs, got.PhotoIDs)

	require.NoError(t, wants.DeleteWant(ctx, want.ID))
	_, err = wants.GetWantPhoto(ctx, service.WantPhotoKey{WantID: want.ID, PhotoID: want.PhotoIDs[0]})
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestIntegrationWishlistURLCorrectionKeepsListingDetails(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	ctx := authContext(t.Context(), createUser(t, pool))
	wants := store.NewWishlistStore(pool)
	image := service.WantLinkImage{Data: []byte{1, 2, 3}, ContentType: "image/jpeg"}
	want, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantProduct, Name: "Boots", URL: "https://shop.example/boots?utm_source=mail"})
	require.NoError(t, err)
	require.Len(t, want.Links, 1)
	old := want.Links[0]
	key := service.WantLinkKey{WantID: want.ID, LinkID: old.ID}
	require.NoError(t, wants.SetWantLinkBrand(ctx, service.SetWantLinkBrandInput{Key: key, Brand: "Red Wing"}))
	require.NoError(t, wants.SetWantLinkPreview(ctx, service.SetWantLinkPreviewInput{Key: key, URL: old.URL, Image: &image}))
	photo, err := wants.AddWantPhoto(ctx, service.AddWantPhotoInput{WantID: want.ID, LinkID: &old.ID, Image: image})
	require.NoError(t, err)

	const correctedURL = "https://shop.example/boots"
	require.NoError(t, wants.UpdateWant(ctx, service.UpdateWantInput{ID: want.ID, Name: want.Name, URL: correctedURL}))

	updated, err := wants.GetWant(ctx, want.ID)
	require.NoError(t, err)
	require.Len(t, updated.Links, 1)
	listing := updated.Links[0]
	require.NotEqual(t, old.ID, listing.ID)
	require.Equal(t, correctedURL, listing.URL)
	require.False(t, listing.HasPreviewImage)
	require.Equal(t, "Red Wing", listing.Brand)
	require.Equal(t, []uuid.UUID{photo}, listing.PhotoIDs)
	stored, err := wants.GetWantPhoto(ctx, service.WantPhotoKey{WantID: want.ID, LinkID: &listing.ID, PhotoID: photo})
	require.NoError(t, err)
	require.Equal(t, image, stored)
	require.ErrorIs(t, wants.SetWantLinkPreview(ctx, service.SetWantLinkPreviewInput{Key: key, URL: old.URL, Brand: "Old preview"}), service.ErrNotFound)
}

func TestIntegrationWishlistStorePreviewMigrationPreservesLinks(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	ctx := authContext(t.Context(), createUser(t, pool))
	gothreadstest.MigrateDownTo(t, pool, 20261217000003)

	var wantID uuid.UUID
	err := pool.QueryRow(ctx, `INSERT INTO wants (user_id, kind, name) VALUES (app_current_user_id(), 'style', 'Jacket') RETURNING id`).Scan(&wantID)
	require.NoError(t, err)
	const first = "https://shop.example/first"
	const second = "https://shop.example/second"
	const third = "https://shop.example/third"
	_, err = pool.Exec(ctx, `INSERT INTO want_links (id, want_id, url, price_minor, currency, checked_at, created_at) VALUES
		('00000000-0000-4000-8000-000000000002', $1, $2, NULL, NULL, NULL, '2026-12-01 10:00:00+00'),
		('00000000-0000-4000-8000-000000000001', $1, $3, 2400, 'GBP', '2026-12-01 10:00:00+00', '2026-12-01 10:00:00+00')`, wantID, second, first)
	require.NoError(t, err)

	gothreadstest.MigrateUpTo(t, pool, 20261218000001)
	wants := store.NewWishlistStore(pool)
	_, err = wants.AddWantLinks(ctx, service.AddWantLinksInput{WantID: wantID, URLs: []string{first, third}})
	require.NoError(t, err)
	want, err := wants.GetWant(ctx, wantID)
	require.NoError(t, err)
	require.Len(t, want.Links, 3)
	require.Equal(t, first, want.Links[0].URL)
	require.Equal(t, &service.Money{Minor: 2400, Currency: "GBP"}, want.Links[0].Price)
	require.NotNil(t, want.Links[0].CheckedAt)
	require.Equal(t, second, want.Links[1].URL)
	require.Equal(t, third, want.Links[2].URL)
}

func TestIntegrationWishlistStoreCandidatePreviews(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	ctx := authContext(t.Context(), createUser(t, pool))
	other := authContext(t.Context(), createUser(t, pool))
	wants := store.NewWishlistStore(pool)
	const first = "https://www.vinted.co.uk/items/2-pleated-trousers"
	const second = "https://www.vinted.co.uk/items/1-wool-trousers"
	const third = "https://shop.example/trousers"
	want, err := wants.CreateWant(ctx, service.CreateWantInput{
		Kind: service.WantStyle, Name: "Pleated trousers", CandidateURLs: []string{first, second},
	})
	require.NoError(t, err)
	require.Len(t, want.Links, 2)
	require.Equal(t, first, want.Links[0].URL)
	require.Equal(t, second, want.Links[1].URL)

	appendLinks := service.AddWantLinksInput{WantID: want.ID, URLs: []string{first, third, third}}
	added, err := wants.AddWantLinks(ctx, appendLinks)
	require.NoError(t, err)
	require.Len(t, added, 1)
	require.Equal(t, third, added[0].URL)
	added, err = wants.AddWantLinks(ctx, appendLinks)
	require.NoError(t, err)
	require.Empty(t, added)
	_, err = wants.AddWantLinks(other, appendLinks)
	require.ErrorIs(t, err, service.ErrNotFound)

	// A transaction that acquired the style lock later can have an earlier start time.
	_, err = pool.Exec(ctx, `UPDATE want_links SET created_at = created_at - interval '1 minute' WHERE want_id = $1 AND url = $2`, want.ID, third)
	require.NoError(t, err)

	key := service.WantLinkKey{WantID: want.ID, LinkID: want.Links[0].ID}
	image := service.WantLinkImage{Data: []byte{1, 2, 3}, ContentType: "image/jpeg"}
	price := service.Money{Minor: 2400, Currency: "GBP"}
	preview := service.SetWantLinkPreviewInput{Key: key, URL: first, Title: "Pleated trousers", Price: &price, Image: &image}
	require.ErrorIs(t, wants.SetWantLinkPreview(other, preview), service.ErrNotFound)
	require.NoError(t, wants.SetWantLinkPreview(ctx, preview))
	require.NoError(t, wants.SetWantLinkPreview(ctx, service.SetWantLinkPreviewInput{Key: key, URL: first, Title: "Wool pleats"}))
	got, err := wants.GetWant(ctx, want.ID)
	require.NoError(t, err)
	require.Len(t, got.Links, 3)
	require.Equal(t, first, got.Links[0].URL)
	require.Equal(t, second, got.Links[1].URL)
	require.Equal(t, third, got.Links[2].URL)
	require.Equal(t, "Wool pleats", got.Links[0].Title)
	require.Equal(t, &price, got.Links[0].Price)
	require.True(t, got.Links[0].HasPreviewImage)
	require.False(t, got.Links[1].HasPreviewImage)
	thumbnail, err := wants.GetWantLinkImage(ctx, key)
	require.NoError(t, err)
	require.Equal(t, image, thumbnail)
	_, err = wants.GetWantLinkImage(other, key)
	require.ErrorIs(t, err, service.ErrNotFound)

	product, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantProduct, Name: "One pair", URL: first})
	require.NoError(t, err)
	_, err = wants.AddWantLinks(ctx, service.AddWantLinksInput{WantID: product.ID, URLs: []string{second}})
	require.ErrorIs(t, err, service.ErrNotFound)
	preview.Key = service.WantLinkKey{WantID: product.ID, LinkID: product.Links[0].ID}
	require.NoError(t, wants.SetWantLinkPreview(ctx, preview))
	require.NoError(t, wants.UpdateWant(ctx, service.UpdateWantInput{ID: product.ID, Name: product.Name, URL: second}))
	require.ErrorIs(t, wants.SetWantLinkPreview(ctx, preview), service.ErrNotFound)
	_, err = wants.GetWantLinkImage(ctx, preview.Key)
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestIntegrationWishlistStoreLifecycle(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	ctx := authContext(t.Context(), createUser(t, pool))
	wants := store.NewWishlistStore(pool)
	_, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantProduct, Name: "Missing URL"})
	require.Error(t, err)
	style, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantStyle, Name: "Olive chore jacket"})
	require.NoError(t, err)
	require.NoError(t, wants.UpdateWant(ctx, service.UpdateWantInput{ID: style.ID, Name: style.Name, Notes: "Size M"}))
	for _, link := range []string{"https://shop.example/first", "https://shop.example/second"} {
		require.NoError(t, wants.AddWantLink(ctx, service.AddWantLinkInput{WantID: style.ID, URL: link}))
	}
	list, err := wants.ListWants(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, service.WantStyle, list[0].Kind)
	require.Equal(t, "Size M", list[0].Notes)
	require.Len(t, list[0].Links, 2)
	require.NoError(t, wants.RemoveWantLink(ctx, service.WantLinkKey{WantID: style.ID, LinkID: list[0].Links[1].ID}))

	product, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantProduct, Name: "Loafers", URL: "https://shop.example/loafers"})
	require.NoError(t, err)
	require.Len(t, product.Links, 1)
	link := product.Links[0]
	key := service.WantLinkKey{WantID: product.ID, LinkID: link.ID}
	quote := service.SetWantLinkPriceInput{Key: key, URL: link.URL, Price: service.Money{Minor: 7500, Currency: "GBP"}}
	require.NoError(t, wants.SetWantLinkPrice(ctx, quote))
	stored, err := wants.GetWantLink(ctx, key)
	require.NoError(t, err)
	require.Equal(t, &quote.Price, stored.Price)
	require.NotNil(t, stored.CheckedAt)
	require.NoError(t, wants.UpdateWant(ctx, service.UpdateWantInput{ID: product.ID, Name: product.Name, URL: "https://other.example/loafers"}))
	require.ErrorIs(t, wants.SetWantLinkPrice(ctx, quote), service.ErrNotFound)
	require.NoError(t, wants.UpdateWant(ctx, service.UpdateWantInput{ID: product.ID, Name: product.Name, URL: link.URL}))
	require.ErrorIs(t, wants.SetWantLinkPrice(ctx, quote), service.ErrNotFound, "the URL is the same but its link has been replaced twice")
	list, err = wants.ListWants(ctx)
	require.NoError(t, err)
	require.Equal(t, product.ID, list[0].ID)
	require.Len(t, list[0].Links, 1)
	replacement := list[0].Links[0]
	require.Equal(t, link.URL, replacement.URL)
	require.Nil(t, replacement.Price)
	require.Nil(t, replacement.CheckedAt)
	key.LinkID = replacement.ID
	require.ErrorIs(t, wants.RemoveWantLink(ctx, key), service.ErrNotFound)
	require.ErrorIs(t, wants.AddWantLink(ctx, service.AddWantLinkInput{WantID: product.ID, URL: link.URL}), service.ErrNotFound)
	require.NoError(t, wants.DeleteWant(ctx, product.ID))
	_, err = wants.GetWantLink(ctx, key)
	require.ErrorIs(t, err, service.ErrNotFound)
	items, err := gothreadstest.NewItemService(pool).ListItems(ctx)
	require.NoError(t, err)
	require.Empty(t, items)
}

func TestIntegrationWishlistStorePrivacy(t *testing.T) {
	env := setupShareRLS(t)
	wants := store.NewWishlistStore(env.pool)
	want, err := wants.CreateWant(env.ownerCtx, service.CreateWantInput{Kind: service.WantStyle, Name: "Private", URL: "https://shop.example/jacket"})
	require.NoError(t, err)
	require.Len(t, want.Links, 1)
	key := service.WantLinkKey{WantID: want.ID, LinkID: want.Links[0].ID}
	for name, check := range map[string]func(*testing.T){
		"other account": func(t *testing.T) {
			other := authContext(t.Context(), createUser(t, env.pool))
			list, err := wants.ListWants(other)
			require.NoError(t, err)
			require.Empty(t, list)
			require.ErrorIs(t, wants.UpdateWant(other, service.UpdateWantInput{ID: want.ID, Name: "Changed"}), service.ErrNotFound)
			require.ErrorIs(t, wants.DeleteWant(other, want.ID), service.ErrNotFound)
			require.ErrorIs(t, wants.AddWantLink(other, service.AddWantLinkInput{WantID: want.ID, URL: want.Links[0].URL}), service.ErrNotFound)
			require.ErrorIs(t, wants.RemoveWantLink(other, key), service.ErrNotFound)
			require.ErrorIs(t, wants.SetWantLinkPrice(other, service.SetWantLinkPriceInput{Key: key, URL: want.Links[0].URL, Price: service.Money{Minor: 1, Currency: "GBP"}}), service.ErrNotFound)
		},
		"share token": func(t *testing.T) {
			_, err := env.shares.CreateShareLink(env.ownerCtx, service.CreateShareLinkParams{UserID: env.ownerID, TokenHash: service.HashShareToken("wishlist-token"), OutfitID: &env.outfit.ID})
			require.NoError(t, err)
			list, err := wants.ListWants(shareContext(t.Context(), "wishlist-token"))
			require.NoError(t, err)
			require.Empty(t, list)
		},
	} {
		t.Run(name, check)
	}
	list, err := wants.ListWants(env.ownerCtx)
	require.NoError(t, err)
	require.Equal(t, []service.Want{want}, list)
}

func TestIntegrationWishlistStoreSizes(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	ctx := authContext(t.Context(), createUser(t, pool))
	wants := store.NewWishlistStore(pool)

	plain, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantStyle, Name: "Plain"})
	require.NoError(t, err)
	require.Empty(t, plain.Brand)
	require.Empty(t, plain.Category)
	require.Nil(t, plain.Size)

	created, err := wants.CreateWant(ctx, service.CreateWantInput{
		Kind: service.WantStyle, Name: "Boots", Brand: "Nike", Category: "Shoes",
		Size: &service.Size{System: service.SizeUK, Value: "9"},
	})
	require.NoError(t, err)
	require.Equal(t, "Nike", created.Brand)
	require.Equal(t, &service.Size{System: service.SizeUK, Value: "9"}, created.Size)

	require.NoError(t, wants.UpdateWant(ctx, service.UpdateWantInput{ID: created.ID, Name: "Boots", Brand: "Nike", Category: "Shoes"}))
	list, err := wants.ListWants(ctx)
	require.NoError(t, err)
	for _, w := range list {
		if w.ID == created.ID {
			require.Equal(t, "Shoes", w.Category)
			require.Nil(t, w.Size)
		}
	}
}

func TestIntegrationWishlistStoreFillWantDetails(t *testing.T) {
	uk9 := &service.Size{System: service.SizeUK, Value: "9"}
	for _, tt := range []struct {
		name string
		in   service.CreateWantInput
		want service.Want
	}{
		{
			name: "empty want is filled",
			in:   service.CreateWantInput{Kind: service.WantStyle, Name: "Runner"},
			want: service.Want{Brand: "Nike", Category: "Shoes", Size: uk9},
		},
		{
			name: "existing values are kept",
			in:   service.CreateWantInput{Kind: service.WantStyle, Name: "Runner", Brand: "Adidas", Category: "Shoes", Size: &service.Size{System: service.SizeUK, Value: "10"}},
			want: service.Want{Brand: "Adidas", Category: "Shoes", Size: &service.Size{System: service.SizeUK, Value: "10"}},
		},
		{
			name: "size is not set under a different category",
			in:   service.CreateWantInput{Kind: service.WantStyle, Name: "Runner", Category: "Tops"},
			want: service.Want{Brand: "Nike", Category: "Tops"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pool := gothreadstest.NewDB(t)
			ctx := authContext(t.Context(), createUser(t, pool))
			wants := store.NewWishlistStore(pool)
			created, err := wants.CreateWant(ctx, tt.in)
			require.NoError(t, err)
			require.NoError(t, wants.FillWantDetails(ctx, service.FillWantDetailsInput{ID: created.ID, Brand: "Nike", Category: "Shoes", Size: uk9}))
			got, err := wants.GetWant(ctx, created.ID)
			require.NoError(t, err)
			require.Equal(t, tt.want.Brand, got.Brand)
			require.Equal(t, tt.want.Category, got.Category)
			require.Equal(t, tt.want.Size, got.Size)
		})
	}
}

func TestIntegrationWishlistStoreGetWantLinks(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	ctx := authContext(t.Context(), createUser(t, pool))
	wants := store.NewWishlistStore(pool)

	created, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantProduct, Name: "Shirt", URL: "https://shop.example/shirt"})
	require.NoError(t, err)

	got, err := wants.GetWant(ctx, created.ID)
	require.NoError(t, err)
	require.Len(t, got.Links, 1)
	require.Equal(t, "https://shop.example/shirt", got.Links[0].URL)
}

func TestIntegrationWishlistStoreFillWantName(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	ctx := authContext(t.Context(), createUser(t, pool))
	wants := store.NewWishlistStore(pool)

	created, err := wants.CreateWant(ctx, service.CreateWantInput{Kind: service.WantProduct, Name: "shop.example", URL: "https://shop.example/shirt"})
	require.NoError(t, err)
	require.NoError(t, wants.FillWantDetails(ctx, service.FillWantDetailsInput{ID: created.ID, Name: "Linen shirt", Placeholder: "shop.example"}))
	got, err := wants.GetWant(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "Linen shirt", got.Name)

	require.NoError(t, wants.UpdateWant(ctx, service.UpdateWantInput{ID: created.ID, Name: "My shirt", URL: "https://shop.example/shirt"}))
	require.NoError(t, wants.FillWantDetails(ctx, service.FillWantDetailsInput{ID: created.ID, Name: "Scraped title", Placeholder: "shop.example"}))
	got, err = wants.GetWant(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "My shirt", got.Name)
	require.NoError(t, wants.UpdateWant(ctx, service.UpdateWantInput{ID: created.ID, Name: "Linen shirt", URL: "https://shop.example/shirt"}))

	require.NoError(t, wants.FillWantDetails(ctx, service.FillWantDetailsInput{ID: created.ID, Brand: "Uniqlo"}))
	got, err = wants.GetWant(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "Linen shirt", got.Name)
}
