package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationExportStore_Export(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)
	outfits := queries
	exports := store.NewExportStore(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	exportOverride := 8

	shirt, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{
		Name: "Shirt", Category: "Tops", Brand: "Uniqlo", ImageURL: "/images/items/shirt.png",
		Price: &service.Money{Minor: 2500, Currency: "GBP"}, LaundryThreshold: &exportOverride,
	})
	require.NoError(t, err)
	coat := createItem(t, ctx, env.items, userID)
	_, err = env.items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: coat.ID, Archived: true})
	require.NoError(t, err)
	_, err = env.items.SetItemFavourite(ctx, shirt.ID, true)
	require.NoError(t, err)
	_, err = env.items.UpdateItem(ctx, shirt.ID, service.UpdateItemInput{
		Name: "Shirt", Category: "Tops", Brand: "Uniqlo", ImageURL: "/images/items/shirt.png",
		Price: &service.Money{Minor: 2500, Currency: "GBP"}, LaundryThreshold: &exportOverride, Seasons: []string{"spring", "summer"},
	})
	require.NoError(t, err)

	work := createOutfitWith(t, ctx, outfits, userID, "Work", shirt.ID, coat.ID)
	_, err = outfits.SetOutfitFavourite(ctx, db.SetOutfitFavouriteParams{ID: work.ID, Favourite: true})
	require.NoError(t, err)
	require.NoError(t, newOutfitService(env.pool).SetManualRating(ctx, service.SetManualRatingInput{OutfitID: work.ID, Score: ptr(0)}))
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	wornEntry, err := env.wear.SetOutfitDay(ctx, worn(day, work.ID))
	require.NoError(t, err)
	swapDay := day.AddDate(0, 0, 2)
	plannedEntry, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: swapDay, OutfitID: work.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)
	swapped, err := env.wear.SetCalendarEntryPieces(ctx, pieces(service.EntryRef{Day: swapDay}, shirt.ID))
	require.NoError(t, err)
	_, err = env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: shirt.ID, WornOn: day.AddDate(0, 0, 1), Source: service.WearSourceManual, Notes: "gym"})
	require.NoError(t, err)
	require.NoError(t, store.NewSettingsStore(queries).SetLocation(ctx, userID, &service.Location{Name: "London", Latitude: 51.5, Longitude: -0.12, Timezone: "Europe/London"}))
	require.NoError(t, store.NewSettingsStore(queries).SetLaundryThresholds(ctx, service.LaundryThresholds{Default: 5, ByCategory: map[string]int{"Outerwear": 20}}))
	require.NoError(t, store.NewSettingsStore(queries).SetBuilderHideAccessories(ctx, userID, false))
	require.NoError(t, store.NewSettingsStore(queries).SetMinFit(ctx, userID, service.FitWell))
	require.NoError(t, store.NewSettingsStore(queries).SetTasteEnabled(ctx, userID, false))

	_, err = env.pool.Exec(ctx, `INSERT INTO item_photos (user_id, item_id, image_url) VALUES ($1, $2, '/images/items/shirt-back.png')`, userID, shirt.ID)
	require.NoError(t, err)
	fitStore := store.NewFitStore(env.pool)
	_, _, err = fitStore.UpsertFitPhoto(ctx, service.UpsertFitPhotoParams{ItemID: shirt.ID, Pose: service.FitPoseBack, ImageKey: "items/u/fit/back.png"})
	require.NoError(t, err)
	require.NoError(t, fitStore.SetItemFit(ctx, service.SetItemFitParams{ItemID: shirt.ID, Level: service.FitWell, SetBy: service.FitSetByYou}))
	_, err = outfits.CreateOutfitPhoto(ctx, db.CreateOutfitPhotoParams{OutfitID: work.ID, ImageUrl: "/images/outfit-photos/work.jpg"})
	require.NoError(t, err)
	_, err = env.pool.Exec(ctx, `UPDATE outfit_days SET photo_url = '/images/days/dec1.jpg' WHERE user_id = $1 AND worn_on = $2`, userID, day)
	require.NoError(t, err)
	draft, err := newOutfitService(env.pool).CreateDraft(ctx, userID, service.CreateOutfitInput{})
	require.NoError(t, err)

	require.NoError(t, store.NewSettingsStore(queries).SetUnits(ctx, userID, service.UnitsImperial))
	_, err = env.pool.Exec(ctx, `INSERT INTO body_measurements (user_id, kind, value) VALUES ($1, 'weight', 70000), ($1, 'height', 1778)`, userID)
	require.NoError(t, err)
	_, err = env.pool.Exec(ctx, `INSERT INTO my_sizes (user_id, category, size_system, size_value, brand) VALUES ($1, 'Shoes', 'uk', '9', 'Nike')`, userID)
	require.NoError(t, err)

	occasions := service.NewOccasionService(store.NewOccasionStore(env.pool))
	office, err := occasions.Ensure(ctx, "Work")
	require.NoError(t, err)
	oldJob, err := occasions.Ensure(ctx, "Old job")
	require.NoError(t, err)
	require.NoError(t, env.wear.SetOutfitDayOccasions(ctx, day, []uuid.UUID{office.ID}))
	_, err = occasions.Archive(ctx, oldJob.ID)
	require.NoError(t, err)

	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	createItem(t, strangerCtx, env.items, strangerID)
	_, err = occasions.Ensure(strangerCtx, "Stranger")
	require.NoError(t, err)

	got, err := exports.Export(ctx)
	require.NoError(t, err)

	assert.Equal(t, service.ExportUser{Email: userID.String() + "@test.com", Name: "Test User"}, got.User)
	assert.Equal(t, service.ExportSettings{LaundryThreshold: 5, CategoryLaundryThresholds: map[string]int{"Outerwear": 20}, Location: &service.ExportLocation{Name: "London", Latitude: 51.5, Longitude: -0.12, Timezone: "Europe/London"}, BuilderHideAccessories: false, MinFit: 4, TasteEnabled: new(false)}, got.Settings)

	assert.Equal(t, "imperial", got.Sizes.Units)
	require.Len(t, got.Sizes.Measurements, 2)
	assert.Equal(t, service.ExportMeasurement{Kind: "height", Value: 1778, Unit: "mm"}, service.ExportMeasurement{Kind: got.Sizes.Measurements[0].Kind, Value: got.Sizes.Measurements[0].Value, Unit: got.Sizes.Measurements[0].Unit})
	assert.Equal(t, service.ExportMeasurement{Kind: "weight", Value: 70000, Unit: "g"}, service.ExportMeasurement{Kind: got.Sizes.Measurements[1].Kind, Value: got.Sizes.Measurements[1].Value, Unit: got.Sizes.Measurements[1].Unit})
	assert.False(t, got.Sizes.Measurements[0].UpdatedAt.IsZero())
	assert.Equal(t, []service.ExportMySize{{Category: "Shoes", Brand: "Nike", System: "uk", Value: "9"}}, got.Sizes.MySizes)

	require.Len(t, got.Items, 2)
	assert.Equal(t, shirt.ID, got.Items[0].ID)
	assert.Equal(t, &service.ExportMoney{Minor: 2500, Currency: "GBP"}, got.Items[0].Price)
	require.NotNil(t, got.Items[0].LaundryThreshold)
	assert.Equal(t, 8, *got.Items[0].LaundryThreshold)
	assert.Equal(t, &service.ExportImage{Key: "items/shirt.png", URL: "/images/items/shirt.png"}, got.Items[0].Image)
	assert.Equal(t, 2, got.Items[0].WearCount)
	assert.True(t, got.Items[0].Favourite)
	assert.Equal(t, []string{"spring", "summer"}, got.Items[0].Seasons)
	assert.False(t, got.Items[1].Favourite)
	assert.Empty(t, got.Items[1].Seasons)
	assert.Nil(t, got.Items[0].ArchivedAt)
	assert.Equal(t, coat.ID, got.Items[1].ID)
	assert.Nil(t, got.Items[1].LaundryThreshold, "item without an override omits the field")
	assert.NotNil(t, got.Items[1].ArchivedAt)
	assert.Nil(t, got.Items[1].Image)

	require.Len(t, got.Items[0].Photos, 1)
	assert.Equal(t, "items/shirt-back.png", got.Items[0].Photos[0].Key)
	assert.NotEqual(t, uuid.Nil, got.Items[0].Photos[0].ID)
	assert.Empty(t, got.Items[1].Photos)
	require.NotNil(t, got.Items[0].Fit)
	assert.Equal(t, 4, got.Items[0].Fit.Level)
	assert.Equal(t, "Fits well", got.Items[0].Fit.Label)
	assert.Equal(t, "you", got.Items[0].Fit.SetBy)
	require.Len(t, got.Items[0].FitPhotos, 1)
	assert.Equal(t, "back", got.Items[0].FitPhotos[0].Pose)
	assert.Equal(t, "items/u/fit/back.png", got.Items[0].FitPhotos[0].Image.Key)
	assert.Nil(t, got.Items[1].Fit)

	require.Len(t, got.Outfits, 3)
	assert.Equal(t, "Work", got.Outfits[0].Name)
	assert.True(t, got.Outfits[0].Favourite)
	assert.False(t, got.Outfits[0].IsDraft)
	require.Len(t, got.Outfits[0].Items, 2)
	assert.ElementsMatch(t, []any{shirt.ID, coat.ID}, []any{got.Outfits[0].Items[0].ItemID, got.Outfits[0].Items[1].ItemID})
	assert.Empty(t, got.Outfits[0].ItemIDs)
	require.Len(t, got.Outfits[0].Photos, 1)
	assert.Equal(t, "outfit-photos/work.jpg", got.Outfits[0].Photos[0].Key)
	assert.Equal(t, swapped.OutfitID, got.Outfits[1].ID, "the swapped day's outfit is exported like any other")
	assert.Equal(t, draft.ID, got.Outfits[2].ID)
	assert.True(t, got.Outfits[2].IsDraft)
	assert.Equal(t, ptr(0), got.Outfits[0].ManualRating)
	assert.Nil(t, got.Outfits[2].ManualRating)

	for i := range got.Calendar {
		assert.False(t, got.Calendar[i].CreatedAt.IsZero(), "entry times are exported")
		got.Calendar[i].CreatedAt = time.Time{}
	}
	assert.Equal(t, []service.ExportCalendarDay{
		{ID: wornEntry.ID, Date: "2026-12-01", OutfitID: work.ID, Status: "worn", Photo: &service.ExportImage{Key: "days/dec1.jpg", URL: "/images/days/dec1.jpg"}, ItemIDs: []uuid.UUID{shirt.ID, coat.ID}, OccasionIDs: []uuid.UUID{office.ID}},
		{ID: plannedEntry.ID, Date: "2026-12-03", OutfitID: swapped.OutfitID, Status: "planned", ItemIDs: []uuid.UUID{shirt.ID}},
	}, got.Calendar)
	assert.Equal(t, []service.ExportOccasion{{ID: oldJob.ID, Name: "Old job", Archived: true}, {ID: office.ID, Name: "Work"}}, got.Occasions)

	require.Len(t, got.WearHistory, 3)
	last := got.WearHistory[2]
	assert.Equal(t, service.ExportWear{ItemID: shirt.ID, WornOn: "2026-12-02", Source: "manual", Notes: "gym"}, service.ExportWear{ItemID: last.ItemID, WornOn: last.WornOn, Source: last.Source, Notes: last.Notes})
	assert.NotEqual(t, uuid.Nil, last.ID)
	assert.Nil(t, last.CalendarEntryID)
	require.NotNil(t, got.WearHistory[0].CalendarEntryID)
	assert.Equal(t, wornEntry.ID, *got.WearHistory[0].CalendarEntryID)
}

func TestIntegrationExportStore_ExportEmptyUser(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)

	got, err := store.NewExportStore(env.pool).Export(authContext(t.Context(), userID))
	require.NoError(t, err)
	assert.Equal(t, 5, got.Settings.LaundryThreshold)
	assert.Equal(t, map[string]int{}, got.Settings.CategoryLaundryThresholds)
	assert.Nil(t, got.Settings.Location)
	assert.True(t, got.Settings.BuilderHideAccessories, "no settings row exports the default")
	assert.Equal(t, 3, got.Settings.MinFit, "no settings row exports the default minimum fit")
	assert.Equal(t, new(true), got.Settings.TasteEnabled, "no settings row exports taste on")
	assert.Empty(t, got.Items)
	assert.Empty(t, got.Outfits)
	assert.NotNil(t, got.Items)
	assert.NotNil(t, got.WearHistory)
	assert.Equal(t, "metric", got.Sizes.Units)
	assert.NotNil(t, got.Sizes.Measurements)
	assert.Empty(t, got.Sizes.Measurements)
	assert.NotNil(t, got.Sizes.MySizes)
	assert.Empty(t, got.Sizes.MySizes)
}
