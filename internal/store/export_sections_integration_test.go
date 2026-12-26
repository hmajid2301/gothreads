package store_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestIntegrationExportStore_ExportV4Sections(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	owner := gothreadstest.OwnerPool(t, pool)
	userID := createUser(t, pool)
	fx := seedEveryKind(t, owner, userID)
	strangerID := createUser(t, pool)
	seedEveryKind(t, owner, strangerID)

	got, err := store.NewExportStore(pool).Export(authContext(t.Context(), userID))
	require.NoError(t, err)

	require.Len(t, got.Items, 3)
	shirt, copyItem, coat := got.Items[0], got.Items[1], got.Items[2]
	require.NotNil(t, shirt.GroupID)
	assert.Equal(t, shirt.GroupID, copyItem.GroupID)
	assert.True(t, shirt.InWash)
	require.NotNil(t, shirt.InWashSince)
	assert.Equal(t, "2026-12-20", shirt.InWashSince.UTC().Format(time.DateOnly))
	assert.Nil(t, copyItem.InWashSince)
	assert.Equal(t, "smart_casual", shirt.Formality)
	assert.NotNil(t, shirt.FormalityReviewedAt)
	assert.Equal(t, "Cold wash", shirt.CareAI)
	require.NotNil(t, shirt.FitCheckID)
	assert.Equal(t, fx.checkID, *shirt.FitCheckID)
	assert.Equal(t, "sold", coat.ArchiveDestination)
	assert.Equal(t, "upgraded", coat.ArchiveWhy)
	assert.Equal(t, &service.ExportMoney{Minor: 4000, Currency: "GBP"}, coat.ArchiveAmount)
	assert.Equal(t, "2026-11-30", coat.LeftOn)
	assert.Equal(t, "Sold on Vinted", coat.ArchivedNote)

	require.Len(t, got.Outfits, 1)
	assert.Equal(t, []service.ExportOutfitItem{{ItemID: fx.coatID, Position: 0}, {ItemID: fx.shirtID, Position: 1}}, got.Outfits[0].Items)
	var rating service.OutfitRatingResult
	require.NoError(t, json.Unmarshal(got.Outfits[0].AIRating, &rating))
	assert.Equal(t, 8, rating.Score)

	require.Len(t, got.Calendar, 2)
	assert.Equal(t, got.Calendar[0].Date, got.Calendar[1].Date)
	require.Len(t, got.WearHistory, 2)
	require.NotNil(t, got.WearHistory[0].CalendarEntryID)
	assert.Equal(t, fx.entryIDs[0], *got.WearHistory[0].CalendarEntryID)

	require.Len(t, got.WashEvents, 1)
	assert.Equal(t, fx.shirtID, got.WashEvents[0].ItemID)
	assert.Equal(t, "2026-12-02", got.WashEvents[0].WashedOn)
	assert.Equal(t, 4, got.WashEvents[0].WearsBefore)

	require.Len(t, got.Repairs, 1)
	assert.Equal(t, fx.repairID, got.Repairs[0].ID)
	assert.Equal(t, "alteration", got.Repairs[0].Kind)
	assert.Equal(t, &service.ExportMoney{Minor: 1500, Currency: "GBP"}, got.Repairs[0].Cost)
	assert.Equal(t, "2026-11-01", got.Repairs[0].DroppedOn)
	require.Len(t, got.Repairs[0].Photos, 1)
	assert.Equal(t, "before", got.Repairs[0].Photos[0].Stage)
	assert.Equal(t, "items/repair.jpg", got.Repairs[0].Photos[0].Image.Key)

	assert.Equal(t, []service.ExportColourOverride{{SwatchA: "Navy", SwatchB: "Black", Verdict: "fine", CreatedAt: got.ColourOverrides[0].CreatedAt}}, got.ColourOverrides)

	assert.Equal(t, []service.ExportInsightState{
		{Key: "stuck_wash:2026-12-20", Rule: "stuck_wash", State: "cleared", Action: "marked_washed", CreatedAt: got.InsightStates[0].CreatedAt, UpdatedAt: got.InsightStates[0].UpdatedAt},
		{Key: "never_worn:" + fx.copyID.String(), Rule: "never_worn", State: "snoozed", SnoozeUntil: "2027-01-01", CreatedAt: got.InsightStates[1].CreatedAt, UpdatedAt: got.InsightStates[1].UpdatedAt},
	}, got.InsightStates)

	require.Len(t, got.Achievements, 3)
	firstWear, mono, tripDone := got.Achievements[0], got.Achievements[1], got.Achievements[2]
	assert.Equal(t, fx.shirtID.String(), firstWear.RefKey)
	assert.Equal(t, &fx.shirtID, firstWear.ItemID)
	require.NotNil(t, firstWear.SeenAt)
	assert.Equal(t, "2026-12-01", firstWear.EarnedOn)
	assert.Equal(t, &fx.outfitID, mono.OutfitID)
	assert.JSONEq(t, `{"swatch":"Navy","items":3}`, string(mono.Payload))
	assert.Nil(t, mono.SeenAt)
	require.NotNil(t, tripDone.TripID)
	assert.Equal(t, tripDone.TripID.String(), tripDone.RefKey)

	require.Len(t, got.Collections, 1)
	assert.Equal(t, "Capsule", got.Collections[0].Name)
	assert.Equal(t, "autumn", got.Collections[0].Season)
	assert.Equal(t, ptr(12), got.Collections[0].TargetCount)
	require.Len(t, got.Collections[0].Items, 2)

	require.Len(t, got.Wishlist, 1)
	want := got.Wishlist[0]
	assert.Equal(t, "Navy", want.Swatch)
	assert.Equal(t, "smart", want.Formality)
	require.Len(t, want.Links, 1)
	require.NotNil(t, want.Links[0].PreviewImage)
	assert.Equal(t, []byte("link-image"), want.Links[0].PreviewImage.Data)
	require.Len(t, want.Photos, 1)
	assert.Equal(t, []byte("want-photo"), want.Photos[0].Image.Data)
	assert.Equal(t, "image/webp", want.Photos[0].Image.ContentType)

	require.Len(t, got.Trips, 1)
	trip := got.Trips[0]
	assert.Equal(t, "Lisbon", trip.Destination)
	assert.Len(t, trip.Items, 2)
	assert.Equal(t, []service.ExportTripLook{{Date: "2026-12-10", Title: "Dinner", ItemIDs: []uuid.UUID{fx.shirtID}}}, trip.Looks)
	assert.Equal(t, []service.ExportTripDayDraft{{Day: "2026-12-11", OutfitID: fx.outfitID}}, trip.DayDrafts)

	require.Len(t, got.Fit.Guides, 1)
	assert.Equal(t, "items/guide.png", got.Fit.Guides[0].Image.Key)
	require.Len(t, got.Fit.Rules, 1)
	assert.Equal(t, &fx.guideID, got.Fit.Rules[0].GuideID)
	require.Len(t, got.Fit.Checks, 1, "only saved checks are exported")
	assert.Equal(t, fx.checkID, got.Fit.Checks[0].ID)
	require.Len(t, got.Fit.Events, 1)
	assert.Equal(t, &fx.checkID, got.Fit.Events[0].CheckID)
}

type everyKind struct {
	shirtID, copyID, coatID uuid.UUID
	outfitID                uuid.UUID
	entryIDs                [2]uuid.UUID
	repairID                uuid.UUID
	guideID, checkID        uuid.UUID
	shareID                 uuid.UUID
}

func seedEveryKind(t *testing.T, owner *pgxpool.Pool, userID uuid.UUID) everyKind {
	t.Helper()

	ctx := t.Context()
	fx := everyKind{
		shirtID: uuid.Must(uuid.NewV7()), copyID: uuid.Must(uuid.NewV7()), coatID: uuid.Must(uuid.NewV7()),
		outfitID: uuid.Must(uuid.NewV7()), entryIDs: [2]uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())},
		repairID: uuid.Must(uuid.NewV7()), guideID: uuid.Must(uuid.NewV7()), checkID: uuid.Must(uuid.NewV7()),
	}
	groupID := uuid.Must(uuid.NewV7())
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := owner.Exec(ctx, sql, args...)
		require.NoError(t, err, sql)
	}

	exec(`INSERT INTO items (id, user_id, name, category, image_url, group_id, in_wash, in_wash_since, formality, formality_reviewed_at, care_ai, retailer, wear_count, wears_since_wash, created_at)
		VALUES ($1, $2, 'Oxford shirt', 'Tops', '/images/items/shirt.jpg', $3, true, '2026-12-20T09:00:00Z', 'smart_casual', now(), 'Cold wash', 'Selfridges', 1, 1, now() - interval '3 days')`, fx.shirtID, userID, groupID)
	exec(`INSERT INTO items (id, user_id, name, category, group_id, created_at) VALUES ($1, $2, 'Oxford shirt', 'Tops', $3, now() - interval '2 days')`, fx.copyID, userID, groupID)
	exec(`INSERT INTO items (id, user_id, name, category, archived_at, left_on, archive_destination, archive_why, archive_amount_minor, archive_currency, archived_note, wear_count, created_at)
		VALUES ($1, $2, 'Wool coat', 'Outerwear', now(), '2026-11-30', 'sold', 'upgraded', 4000, 'GBP', 'Sold on Vinted', 1, now() - interval '1 day')`, fx.coatID, userID)
	exec(`INSERT INTO item_photos (user_id, item_id, image_url) VALUES ($1, $2, '/images/items/shirt-back.jpg')`, userID, fx.shirtID)
	exec(`INSERT INTO user_settings (user_id, location_name, latitude, longitude, location_timezone) VALUES ($1, 'Auckland', -36.85, 174.76, 'Pacific/Auckland')`, userID)
	exec(`INSERT INTO item_fit_photos (user_id, item_id, pose, image_key) VALUES ($1, $2, 'front', 'items/fit-front.jpg')`, userID, fx.shirtID)

	exec(`INSERT INTO fit_guides (id, user_id, category, item_id, kind, image_key, title) VALUES ($1, $2, 'Tops', $3, 'photo', 'items/guide.png', 'Shirt guide')`, fx.guideID, userID, fx.shirtID)
	exec(`INSERT INTO fit_rules (user_id, category, position, name, rule, guide_id) VALUES ($1, 'Tops', 0, 'Shoulders', 'Seam on the shoulder', $2)`, userID, fx.guideID)
	exec(`INSERT INTO item_fit_checks (id, user_id, item_id, status, level, verdict, saved_level, finished_at) VALUES ($1, $2, $3, 'saved', 4, 'Fits well', 4, now())`, fx.checkID, userID, fx.shirtID)
	exec(`INSERT INTO item_fit_checks (user_id, item_id, status) VALUES ($1, $2, 'pending')`, userID, fx.shirtID)
	exec(`INSERT INTO item_fit_events (user_id, item_id, level, set_by, check_id) VALUES ($1, $2, 4, 'ai', $3)`, userID, fx.shirtID, fx.checkID)
	exec(`UPDATE items SET fit_check_id = $1, fit_level = 4, fit_set_by = 'ai', fit_set_at = now() WHERE id = $2`, fx.checkID, fx.shirtID)

	exec(`INSERT INTO item_repairs (id, user_id, item_id, kind, description, cost_minor, currency, dropped_on, done_on) VALUES ($1, $2, $3, 'alteration', 'Take in sides', 1500, 'GBP', '2026-11-01', '2026-11-05')`, fx.repairID, userID, fx.shirtID)
	exec(`INSERT INTO item_repair_photos (user_id, repair_id, stage, image_url) VALUES ($1, $2, 'before', '/images/items/repair.jpg')`, userID, fx.repairID)

	exec(`INSERT INTO outfits (id, user_id, name) VALUES ($1, $2, 'Office')`, fx.outfitID, userID)
	exec(`INSERT INTO outfit_items (outfit_id, item_id, position) VALUES ($1, $2, 0), ($1, $3, 1)`, fx.outfitID, fx.coatID, fx.shirtID)
	exec(`INSERT INTO outfit_tags (user_id, outfit_id, tag) VALUES ($1, $2, 'work')`, userID, fx.outfitID)
	exec(`INSERT INTO outfit_photos (user_id, outfit_id, image_url) VALUES ($1, $2, '/images/outfit-photos/office.jpg')`, userID, fx.outfitID)
	rating := `{"v":2,"score":8,"feedback":"Sharp","strengths":["fit"],"improvements":[],"item_ids":["` + fx.shirtID.String() + `"],"harmony":{"score":7,"source":"rules","palette":[{"item_id":"` + fx.shirtID.String() + `","name":"Oxford shirt","colour":"white"}]}}`
	exec(`INSERT INTO jobs (user_id, kind, status, resource_type, resource_id, result) VALUES ($1, 'outfit.rate', 'completed', 'outfit', $2, $3)`, userID, fx.outfitID, rating)

	exec(`INSERT INTO occasions (user_id, name) VALUES ($1, 'Work')`, userID)
	exec(`INSERT INTO outfit_days (id, user_id, worn_on, outfit_id, status, photo_url, label, created_at) VALUES ($1, $3, '2026-12-01', $4, 'worn', '/images/outfit-days/a.jpg', 'Morning', now() - interval '1 hour'), ($2, $3, '2026-12-01', $4, 'worn', '/images/outfit-days/b.jpg', 'Evening', now())`, fx.entryIDs[0], fx.entryIDs[1], userID, fx.outfitID)
	exec(`INSERT INTO outfit_day_items (user_id, entry_id, item_id, position) VALUES ($1, $2, $3, 0)`, userID, fx.entryIDs[1], fx.shirtID)
	exec(`INSERT INTO outfit_day_occasions (user_id, entry_id, occasion_id) SELECT $1, $2, id FROM occasions WHERE user_id = $1`, userID, fx.entryIDs[0])
	exec(`INSERT INTO wear_history (user_id, item_id, worn_on, source, calendar_entry_id, created_at) VALUES ($1, $2, '2026-12-01', 'calendar', $3, now() - interval '1 hour'), ($1, $4, '2026-12-01', 'calendar', $5, now())`, userID, fx.shirtID, fx.entryIDs[0], fx.coatID, fx.entryIDs[1])

	exec(`INSERT INTO wash_events (user_id, item_id, washed_on, wears_before) VALUES ($1, $2, '2026-12-02', 4)`, userID, fx.shirtID)

	exec(`INSERT INTO insight_states (user_id, insight_key, rule, state, action, created_at) VALUES ($1, 'stuck_wash:2026-12-20', 'stuck_wash', 'cleared', 'marked_washed', now() - interval '1 hour')`, userID)
	exec(`INSERT INTO insight_states (user_id, insight_key, rule, state, snooze_until) VALUES ($1, $2, 'never_worn', 'snoozed', '2027-01-01')`, userID, "never_worn:"+fx.copyID.String())
	exec(`INSERT INTO colour_overrides (user_id, swatch_a, swatch_b, verdict) VALUES ($1, 'Navy', 'Black', 'fine')`, userID)
	collectionID := uuid.Must(uuid.NewV7())
	exec(`INSERT INTO collections (id, user_id, name, season, target_count) VALUES ($1, $2, 'Capsule', 'autumn', 12)`, collectionID, userID)
	exec(`INSERT INTO collection_items (collection_id, item_id, user_id) VALUES ($1, $2, $4), ($1, $3, $4)`, collectionID, fx.shirtID, fx.coatID, userID)

	tripID := uuid.Must(uuid.NewV7())
	exec(`INSERT INTO trips (id, user_id, destination, depart_on, return_on, bag, latitude, longitude) VALUES ($1, $2, 'Lisbon', '2026-12-10', '2026-12-12', 'carry_on', 38.7, -9.1)`, tripID, userID)
	exec(`INSERT INTO trip_items (trip_id, item_id, packed) VALUES ($1, $2, true), ($1, $3, false)`, tripID, fx.shirtID, fx.coatID)
	exec(`INSERT INTO trip_looks (trip_id, look_date, title) VALUES ($1, '2026-12-10', 'Dinner')`, tripID)
	exec(`INSERT INTO trip_look_items (trip_id, look_date, item_id) VALUES ($1, '2026-12-10', $2)`, tripID, fx.shirtID)
	exec(`INSERT INTO trip_day_drafts (trip_id, day, outfit_id) VALUES ($1, '2026-12-11', $2)`, tripID, fx.outfitID)
	exec(`INSERT INTO achievements (user_id, kind, ref_key, item_id, earned_on, seen_at) VALUES ($1, 'first_wear', $2, $3, '2026-12-01', '2026-12-02T09:00:00Z')`, userID, fx.shirtID.String(), fx.shirtID)
	exec(`INSERT INTO achievements (user_id, kind, ref_key, outfit_id, payload, earned_on) VALUES ($1, 'monochrome_day', $2, $3, '{"swatch":"Navy","items":3}', '2026-12-05')`, userID, fx.entryIDs[0].String(), fx.outfitID)
	exec(`INSERT INTO achievements (user_id, kind, ref_key, trip_id, payload, earned_on) VALUES ($1, 'trip_done', $2, $3, '{"packed":1,"worn":0}', '2026-12-13')`, userID, tripID.String(), tripID)
	exec(`INSERT INTO achievement_backfills (user_id, kind) VALUES ($1, 'first_wear')`, userID)

	wantID, linkID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	exec(`INSERT INTO wants (id, user_id, kind, name, swatch, formality) VALUES ($1, $2, 'product', 'Navy blazer', 'Navy', 'smart')`, wantID, userID)
	exec(`INSERT INTO want_links (id, want_id, url, price_minor, currency, has_preview_image) VALUES ($1, $2, 'https://shop.example/blazer', 12000, 'GBP', true)`, linkID, wantID)
	exec(`INSERT INTO want_link_images (link_id, data, content_type) VALUES ($1, 'link-image', 'image/jpeg')`, linkID)
	exec(`INSERT INTO want_photos (want_id, link_id, data, content_type) VALUES ($1, $2, 'want-photo', 'image/webp')`, wantID, linkID)

	fx.shareID = uuid.Must(uuid.NewV7())
	exec(`INSERT INTO share_links (id, user_id, outfit_id, token) VALUES ($1, $2, $3, $4)`, fx.shareID, userID, fx.outfitID, fx.shareID.String())
	return fx
}
