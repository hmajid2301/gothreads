package store_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationWearStore_CreateWearEvent(t *testing.T) {
	t.Parallel()

	wornOn := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		input     func(itemID uuid.UUID) service.CreateWearEventInput
		wantNotes string
	}{
		{
			name: "manual event with notes",
			input: func(itemID uuid.UUID) service.CreateWearEventInput {
				return service.CreateWearEventInput{ItemID: itemID, WornOn: wornOn, Source: service.WearSourceManual, Notes: "office"}
			},
			wantNotes: "office",
		},
		{
			name: "calendar event without notes",
			input: func(itemID uuid.UUID) service.CreateWearEventInput {
				return service.CreateWearEventInput{ItemID: itemID, WornOn: wornOn, Source: service.WearSourceCalendar}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			userID := createUser(t, env.pool)
			ctx := authContext(t.Context(), userID)
			item := createItem(t, ctx, env.items, userID)

			input := tt.input(item.ID)
			event, err := env.wear.CreateWearEvent(ctx, input)
			require.NoError(t, err)

			assert.NotEqual(t, uuid.Nil, event.ID)
			assert.Equal(t, userID, event.UserID)
			assert.Equal(t, item.ID, event.ItemID)
			assert.True(t, wornOn.Equal(event.WornOn))
			assert.Equal(t, input.Source, event.Source)
			assert.Equal(t, tt.wantNotes, event.Notes)
			assert.False(t, event.CreatedAt.IsZero())
			assert.Equal(t, 1, event.WearCount)

			got, err := env.items.GetItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, 1, got.WearCount)
		})
	}
}

func TestIntegrationWearStore_CreateWearEventIncrementsCount(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)

	for _, day := range []int{1, 2, 2, 3} {
		_, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{
			ItemID: item.ID,
			WornOn: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC),
			Source: service.WearSourceManual,
		})
		require.NoError(t, err)
	}

	got, err := env.items.GetItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, 3, got.WearCount)
	assert.Equal(t, service.Laundry{WearsSinceWash: 3, Threshold: 5, LastWorn: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)}, got.Laundry)
}

func TestIntegrationWearStore_LastWornFollowsWearHistory(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	lastWorn := func() time.Time {
		t.Helper()
		got, err := env.items.GetItem(ctx, item.ID)
		require.NoError(t, err)
		listed, err := env.items.ListItems(ctx)
		require.NoError(t, err)
		require.Len(t, listed, 1)
		assert.Equal(t, got.Laundry.LastWorn, listed[0].Laundry.LastWorn)
		return got.Laundry.LastWorn
	}

	assert.True(t, lastWorn().IsZero(), "never worn")

	_, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: item.ID, WornOn: day(1), Source: service.WearSourceManual})
	require.NoError(t, err)
	latest, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: item.ID, WornOn: day(3), Source: service.WearSourceManual})
	require.NoError(t, err)
	assert.Equal(t, day(3), lastWorn(), "after wearing")

	_, err = env.wear.DeleteWearEvent(ctx, service.DeleteWearEventInput{ItemID: item.ID, WearID: latest.ID})
	require.NoError(t, err)
	assert.Equal(t, day(1), lastWorn(), "after dropping the latest wear")

	_, err = env.wear.MarkItemWashed(ctx, service.MarkWashedInput{ItemID: item.ID, WashedOn: day(2)})
	require.NoError(t, err)
	assert.Equal(t, day(1), lastWorn(), "washing keeps the last wear date")
}

func TestIntegrationWearStore_CategoryLaundryThreshold(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Shirt", Category: "Tops"})
	require.NoError(t, err)
	jeans, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Jeans", Category: "Bottoms"})
	require.NoError(t, err)

	require.NoError(t, store.NewSettingsStore(db.New(env.pool)).SetLaundryThresholds(ctx, service.LaundryThresholds{Default: 3, ByCategory: map[string]int{"Bottoms": 10}}))

	event, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: jeans.ID, WornOn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Source: service.WearSourceManual})
	require.NoError(t, err)
	assert.Equal(t, 10, event.Laundry.Threshold, "category override on log")

	got, err := env.items.GetItem(ctx, jeans.ID)
	require.NoError(t, err)
	assert.Equal(t, 10, got.Laundry.Threshold, "category override on get")

	listed, err := env.items.ListItems(ctx)
	require.NoError(t, err)
	thresholds := map[string]int{}
	for _, item := range listed {
		thresholds[item.Name] = item.Laundry.Threshold
	}
	assert.Equal(t, map[string]int{"Shirt": 3, "Jeans": 10}, thresholds, "default without an override")

	searched, err := env.items.SearchItems(ctx, service.ItemFilter{Category: "Bottoms"})
	require.NoError(t, err)
	require.Len(t, searched, 1)
	assert.Equal(t, 10, searched[0].Laundry.Threshold)

	laundry, err := env.wear.MarkItemWashed(ctx, service.MarkWashedInput{ItemID: jeans.ID, WashedOn: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)})
	require.NoError(t, err)
	assert.Equal(t, 10, laundry.Threshold, "category override on wash")

	totals, err := env.wear.DeleteWearEvent(ctx, service.DeleteWearEventInput{ItemID: jeans.ID, WearID: event.ID})
	require.NoError(t, err)
	assert.Equal(t, 10, totals.Laundry.Threshold, "category override on delete")

	_, err = env.items.SetItemInWash(ctx, shirt.ID, true)
	require.NoError(t, err)
	washed, err := env.wear.MarkItemWashed(ctx, service.MarkWashedInput{ItemID: shirt.ID, WashedOn: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)})
	require.NoError(t, err)
	assert.Equal(t, 3, washed.Threshold)
	item, err := env.items.GetItem(ctx, shirt.ID)
	require.NoError(t, err)
	assert.False(t, item.InWash, "marking washed empties the basket")

	_, err = env.items.SetItemInWash(ctx, jeans.ID, true)
	require.NoError(t, err)
	basket, err := env.items.SearchItems(ctx, service.ItemFilter{InWash: true})
	require.NoError(t, err)
	require.Len(t, basket, 1)
	assert.Equal(t, jeans.ID, basket[0].ID)
}

func TestIntegrationWearStore_ItemLaundryThreshold(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	require.NoError(t, store.NewSettingsStore(db.New(env.pool)).SetLaundryThresholds(ctx, service.LaundryThresholds{Default: 3, ByCategory: map[string]int{"Bottoms": 10}}))

	shirt, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Shirt", Category: "Tops"})
	require.NoError(t, err)
	jeans, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Jeans", Category: "Bottoms"})
	require.NoError(t, err)

	listed, err := env.items.ListItems(ctx)
	require.NoError(t, err)
	thresholds := map[string]int{}
	for _, item := range listed {
		thresholds[item.Name] = item.Laundry.Threshold
	}
	assert.Equal(t, map[string]int{"Shirt": 3, "Jeans": 10}, thresholds, "item without override falls back to category/global")

	override := 7
	updated, err := env.items.UpdateItem(ctx, jeans.ID, service.UpdateItemInput{Name: "Jeans", Category: "Bottoms", LaundryThreshold: &override})
	require.NoError(t, err)
	require.NotNil(t, updated.LaundryThreshold)
	assert.Equal(t, 7, *updated.LaundryThreshold)

	event, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: jeans.ID, WornOn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Source: service.WearSourceManual})
	require.NoError(t, err)
	assert.Equal(t, 7, event.Laundry.Threshold, "item override on log")

	got, err := env.items.GetItem(ctx, jeans.ID)
	require.NoError(t, err)
	assert.Equal(t, 7, got.Laundry.Threshold, "item override on get")
	require.NotNil(t, got.LaundryThreshold)
	assert.Equal(t, 7, *got.LaundryThreshold)

	searched, err := env.items.SearchItems(ctx, service.ItemFilter{Category: "Bottoms"})
	require.NoError(t, err)
	require.Len(t, searched, 1)
	assert.Equal(t, 7, searched[0].Laundry.Threshold, "item override on search")

	laundry, err := env.wear.MarkItemWashed(ctx, service.MarkWashedInput{ItemID: jeans.ID, WashedOn: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)})
	require.NoError(t, err)
	assert.Equal(t, 7, laundry.Threshold, "item override on wash")

	totals, err := env.wear.DeleteWearEvent(ctx, service.DeleteWearEventInput{ItemID: jeans.ID, WearID: event.ID})
	require.NoError(t, err)
	assert.Equal(t, 7, totals.Laundry.Threshold, "item override on delete")

	shirtEvent, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: shirt.ID, WornOn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Source: service.WearSourceManual})
	require.NoError(t, err)
	assert.Equal(t, 3, shirtEvent.Laundry.Threshold, "shirt keeps the global default")

	cleared, err := env.items.UpdateItem(ctx, jeans.ID, service.UpdateItemInput{Name: "Jeans", Category: "Bottoms"})
	require.NoError(t, err)
	assert.Nil(t, cleared.LaundryThreshold, "clearing the override")

	refetched, err := env.items.GetItem(ctx, jeans.ID)
	require.NoError(t, err)
	assert.Nil(t, refetched.LaundryThreshold)
	assert.Equal(t, 10, refetched.Laundry.Threshold, "falls back to the category override")
}

func TestIntegrationWearStore_NeverWashDefaults(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	worn := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	boots, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Boots", Category: "Shoes"})
	require.NoError(t, err)
	hat, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Cap", Category: "Accessories"})
	require.NoError(t, err)
	biker, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Biker", Category: "Outerwear", Materials: []service.Material{{Name: "Leather"}}})
	require.NoError(t, err)
	tee, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Tee", Category: "Tops"})
	require.NoError(t, err)

	thresholds := listThresholds(t, ctx, env.items)
	assert.Equal(t, map[string]int{"Boots": 0, "Cap": 0, "Biker": 0, "Tee": 5}, thresholds, "shoes, accessories and leather default to never wash")

	outfits := service.NewOutfitService(slog.New(slog.DiscardHandler), db.New(env.pool), nil, nil, nil, nil, nil)
	outfit := createOutfitWith(t, ctx, db.New(env.pool), userID, "Weekend", boots.ID, hat.ID, biker.ID, tee.ID)
	assert.Equal(t, thresholds, listOutfitThresholds(t, ctx, outfits), "outfit list uses the same defaults")
	detail, err := outfits.GetOutfit(ctx, outfit.ID)
	require.NoError(t, err)
	assert.Equal(t, thresholds, itemThresholds(detail.Items), "outfit detail uses the same defaults")

	event, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: boots.ID, WornOn: worn, Source: service.WearSourceManual})
	require.NoError(t, err)
	assert.Equal(t, service.NeverWashThreshold, event.Laundry.Threshold, "never wash on log")

	laundry, err := env.wear.MarkItemWashed(ctx, service.MarkWashedInput{ItemID: boots.ID, WashedOn: worn})
	require.NoError(t, err)
	assert.Equal(t, service.NeverWashThreshold, laundry.Threshold, "never wash on wash")

	totals, err := env.wear.DeleteWearEvent(ctx, service.DeleteWearEventInput{ItemID: boots.ID, WearID: event.ID})
	require.NoError(t, err)
	assert.Equal(t, service.NeverWashThreshold, totals.Laundry.Threshold, "never wash on delete")

	require.NoError(t, store.NewSettingsStore(db.New(env.pool)).SetLaundryThresholds(ctx, service.LaundryThresholds{Default: 5, ByCategory: map[string]int{"Shoes": 10, "Outerwear": 8}}))

	thresholds = listThresholds(t, ctx, env.items)
	assert.Equal(t, map[string]int{"Boots": 10, "Cap": 0, "Biker": 8, "Tee": 5}, thresholds, "explicit category thresholds win")

	event, err = env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: boots.ID, WornOn: worn, Source: service.WearSourceManual})
	require.NoError(t, err)
	assert.Equal(t, 10, event.Laundry.Threshold, "explicit shoes threshold on log")
}

func TestIntegrationWearStore_MarkItemWashed(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)

	_, err := env.owner.Exec(t.Context(), `UPDATE users SET laundry_threshold = 2 WHERE id = $1`, userID)
	require.NoError(t, err)
	_, err = env.owner.Exec(t.Context(), `UPDATE items SET price_minor = 5000, currency = 'GBP' WHERE id = $1`, item.ID)
	require.NoError(t, err)

	for day := range 2 {
		event, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{
			ItemID: item.ID,
			WornOn: time.Date(2026, 12, 1+day, 0, 0, 0, 0, time.UTC),
			Source: service.WearSourceManual,
		})
		require.NoError(t, err)
		assert.Equal(t, 2, event.Laundry.Threshold)
		assert.Equal(t, &service.Money{Minor: 5000, Currency: "GBP"}, event.Price)
	}

	listed, err := env.items.ListItems(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, service.Laundry{WearsSinceWash: 2, Threshold: 2, LastWorn: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)}, listed[0].Laundry)

	laundry, err := env.wear.MarkItemWashed(ctx, service.MarkWashedInput{ItemID: item.ID, WashedOn: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)})
	require.NoError(t, err)
	assert.Equal(t, service.Laundry{WearsSinceWash: 0, Threshold: 2}, laundry)

	got, err := env.items.GetItem(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, 2, got.WearCount, "lifetime wear count survives a wash")
	assert.Equal(t, 0, got.Laundry.WearsSinceWash)
}

func TestIntegrationWearStore_MarkItemWashedOtherUsersItem(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)

	tests := []struct {
		name   string
		itemID uuid.UUID
	}{
		{name: "item owned by another user", itemID: item.ID},
		{name: "item does not exist", itemID: uuid.Must(uuid.NewV7())},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			strangerCtx := authContext(t.Context(), createUser(t, env.pool))

			_, err := env.wear.MarkItemWashed(strangerCtx, service.MarkWashedInput{ItemID: tt.itemID, WashedOn: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)})
			require.ErrorIs(t, err, service.ErrNotFound)
		})
	}
}

func TestIntegrationWearStore_CreateWearEventOtherUsersItem(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)

	tests := []struct {
		name   string
		itemID uuid.UUID
	}{
		{name: "item owned by another user", itemID: item.ID},
		{name: "item does not exist", itemID: uuid.Must(uuid.NewV7())},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			strangerCtx := authContext(t.Context(), createUser(t, env.pool))

			_, err := env.wear.CreateWearEvent(strangerCtx, service.CreateWearEventInput{
				ItemID: tt.itemID,
				WornOn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
				Source: service.WearSourceManual,
			})
			require.ErrorIs(t, err, service.ErrNotFound)
		})
	}

	got, err := env.items.GetItem(ownerCtx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, got.WearCount)
}

func TestIntegrationWearStore_ListItemWearEvents(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	other := createItem(t, ctx, env.items, userID)

	older := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, in := range []service.CreateWearEventInput{
		{ItemID: item.ID, WornOn: older, Source: service.WearSourceManual},
		{ItemID: item.ID, WornOn: newer, Source: service.WearSourceCalendar},
		{ItemID: other.ID, WornOn: newer, Source: service.WearSourceManual},
	} {
		_, err := env.wear.CreateWearEvent(ctx, in)
		require.NoError(t, err)
	}

	events, err := env.wear.ListItemWearEvents(ctx, item.ID)
	require.NoError(t, err)
	require.Len(t, events, 2)
	assert.True(t, newer.Equal(events[0].WornOn))
	assert.Equal(t, service.WearSourceCalendar, events[0].Source)
	assert.True(t, older.Equal(events[1].WornOn))

	strangerCtx := authContext(t.Context(), createUser(t, env.pool))
	events, err = env.wear.ListItemWearEvents(strangerCtx, item.ID)
	require.NoError(t, err)
	assert.Empty(t, events)
}

func TestIntegrationWearStore_ListItemWearEvents_OutfitName(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := db.New(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, outfits, userID, "Work", item.ID)
	calendarDay := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	manualDay := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)

	_, err := env.wear.SetOutfitDay(ctx, worn(calendarDay, work.ID))
	require.NoError(t, err)
	_, err = env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: item.ID, WornOn: manualDay, Source: service.WearSourceManual})
	require.NoError(t, err)

	events, err := env.wear.ListItemWearEvents(ctx, item.ID)
	require.NoError(t, err)
	require.Len(t, events, 2)

	assert.True(t, calendarDay.Equal(events[0].WornOn))
	assert.Equal(t, service.WearSourceCalendar, events[0].Source)
	assert.Equal(t, "Work", events[0].OutfitName)

	assert.True(t, manualDay.Equal(events[1].WornOn))
	assert.Equal(t, service.WearSourceManual, events[1].Source)
	assert.Empty(t, events[1].OutfitName)
	assert.Empty(t, events[0].Occasions)
	assert.Empty(t, events[1].Occasions)

	occasions := service.NewOccasionService(store.NewOccasionStore(env.pool))
	office, err := occasions.Ensure(ctx, "Work")
	require.NoError(t, err)
	dinner, err := occasions.Ensure(ctx, "Date")
	require.NoError(t, err)
	require.NoError(t, env.wear.SetOutfitDayOccasions(ctx, calendarDay, []uuid.UUID{office.ID, dinner.ID}))
	_, err = env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: item.ID, WornOn: calendarDay, Source: service.WearSourceManual})
	require.NoError(t, err)

	events, err = env.wear.ListItemWearEvents(ctx, item.ID)
	require.NoError(t, err)
	require.Len(t, events, 3)
	for _, e := range events {
		if e.Source == service.WearSourceCalendar {
			assert.Equal(t, []string{"Date", "Work"}, e.Occasions)
		} else {
			assert.Empty(t, e.Occasions, "manual wears never carry occasions")
		}
	}
}

func TestIntegrationWearStore_DeleteWearEvent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		wears        int
		washAfter    bool
		washBetween  bool
		wantCount    int
		wantSinceWsh int
	}{
		{name: "decrements both counters", wears: 2, wantCount: 1, wantSinceWsh: 1},
		{name: "wears since wash never goes below zero", wears: 1, washAfter: true, wantCount: 0, wantSinceWsh: 0},
		{name: "wear before the last wash keeps the counter", wears: 2, washBetween: true, wantCount: 1, wantSinceWsh: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			userID := createUser(t, env.pool)
			ctx := authContext(t.Context(), userID)
			item := createItem(t, ctx, env.items, userID)
			_, err := env.owner.Exec(t.Context(), `UPDATE items SET price_minor = 5000, currency = 'GBP' WHERE id = $1`, item.ID)
			require.NoError(t, err)

			var first, last service.WearEvent
			for i := range tt.wears {
				if tt.washBetween && i == 1 {
					_, err = env.wear.MarkItemWashed(ctx, service.MarkWashedInput{ItemID: item.ID, WashedOn: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)})
					require.NoError(t, err)
				}
				last, err = env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{
					ItemID: item.ID,
					WornOn: time.Date(2026, 12, 1+2*i, 0, 0, 0, 0, time.UTC),
					Source: service.WearSourceManual,
				})
				require.NoError(t, err)
				if i == 0 {
					first = last
				}
			}
			target := last
			if tt.washBetween {
				target = first
			}
			if tt.washAfter {
				_, err = env.wear.MarkItemWashed(ctx, service.MarkWashedInput{ItemID: item.ID, WashedOn: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)})
				require.NoError(t, err)
			}

			got, err := env.wear.DeleteWearEvent(ctx, service.DeleteWearEventInput{ItemID: item.ID, WearID: target.ID})
			require.NoError(t, err)
			assert.Equal(t, tt.wantCount, got.WearCount)
			assert.Equal(t, service.Laundry{WearsSinceWash: tt.wantSinceWsh, Threshold: 5}, got.Laundry)
			assert.Equal(t, &service.Money{Minor: 5000, Currency: "GBP"}, got.Price)

			stored, err := env.items.GetItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantCount, stored.WearCount)
			assert.Equal(t, tt.wantSinceWsh, stored.Laundry.WearsSinceWash)

			events, err := env.wear.ListItemWearEvents(ctx, item.ID)
			require.NoError(t, err)
			assert.Len(t, events, tt.wears-1)
		})
	}
}

func TestIntegrationWearStore_DeleteWearEventNotFound(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)
	otherItem := createItem(t, ownerCtx, env.items, ownerID)
	event, err := env.wear.CreateWearEvent(ownerCtx, service.CreateWearEventInput{
		ItemID: item.ID,
		WornOn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Source: service.WearSourceManual,
	})
	require.NoError(t, err)

	tests := []struct {
		name  string
		ctx   func(t *testing.T) context.Context
		input service.DeleteWearEventInput
	}{
		{
			name:  "event owned by another user",
			ctx:   func(t *testing.T) context.Context { return authContext(t.Context(), createUser(t, env.pool)) },
			input: service.DeleteWearEventInput{ItemID: item.ID, WearID: event.ID},
		},
		{
			name:  "event belongs to a different item",
			ctx:   func(t *testing.T) context.Context { return authContext(t.Context(), ownerID) },
			input: service.DeleteWearEventInput{ItemID: otherItem.ID, WearID: event.ID},
		},
		{
			name:  "event does not exist",
			ctx:   func(t *testing.T) context.Context { return authContext(t.Context(), ownerID) },
			input: service.DeleteWearEventInput{ItemID: item.ID, WearID: uuid.Must(uuid.NewV7())},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := env.wear.DeleteWearEvent(tt.ctx(t), tt.input)
			require.ErrorIs(t, err, service.ErrNotFound)
		})
	}

	got, err := env.items.GetItem(ownerCtx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, got.WearCount)
}

func TestIntegrationWearStore_ListLastWornDates(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt := createItem(t, ctx, env.items, userID)
	jeans := createItem(t, ctx, env.items, userID)
	unworn := createItem(t, ctx, env.items, userID)

	wears := []struct {
		item uuid.UUID
		day  time.Time
	}{
		{shirt.ID, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)},
		{shirt.ID, time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)},
		{jeans.ID, time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)},
	}
	for _, w := range wears {
		_, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: w.item, WornOn: w.day, Source: service.WearSourceManual})
		require.NoError(t, err)
	}

	got, err := env.wear.ListLastWornDates(ctx)
	require.NoError(t, err)
	assert.Equal(t, map[uuid.UUID]time.Time{
		shirt.ID: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC),
		jeans.ID: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC),
	}, got)
	assert.NotContains(t, got, unworn.ID)
}

func TestIntegrationWearStore_RangeQueries(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := db.New(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	other := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, outfits, userID, "Work", other.ID)
	today := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

	for _, day := range []time.Time{today.AddDate(0, 0, -10), today.AddDate(0, 0, -100)} {
		_, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: item.ID, WornOn: day, Source: service.WearSourceManual})
		require.NoError(t, err)
	}
	_, err := env.wear.SetOutfitDay(ctx, worn(today.AddDate(0, 0, -5), work.ID))
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: today.AddDate(0, 0, 1), OutfitID: work.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)

	tests := []struct {
		name        string
		from        time.Time
		itemWears   int
		outfitWears []service.OutfitWear
	}{
		{name: "last 30 days", from: today.AddDate(0, 0, -30), itemWears: 2, outfitWears: []service.OutfitWear{{OutfitID: work.ID, WornOn: today.AddDate(0, 0, -5)}}},
		{name: "all time", from: time.Time{}, itemWears: 3, outfitWears: []service.OutfitWear{{OutfitID: work.ID, WornOn: today.AddDate(0, 0, -5)}}},
		{name: "future", from: today.AddDate(0, 0, 1), itemWears: 0, outfitWears: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			itemWears, err := env.wear.ListItemWearsSince(ctx, tt.from)
			require.NoError(t, err)
			assert.Len(t, itemWears, tt.itemWears)

			outfitWears, err := env.wear.ListOutfitWearsSince(ctx, tt.from)
			require.NoError(t, err)
			assert.Equal(t, tt.outfitWears, outfitWears)
		})
	}

	strangerCtx := authContext(t.Context(), createUser(t, env.pool))
	itemWears, err := env.wear.ListItemWearsSince(strangerCtx, time.Time{})
	require.NoError(t, err)
	assert.Empty(t, itemWears)
	outfitWears, err := env.wear.ListOutfitWearsSince(strangerCtx, time.Time{})
	require.NoError(t, err)
	assert.Empty(t, outfitWears)
}

type wearStoreEnv struct {
	pool  *pgxpool.Pool
	owner *pgxpool.Pool
	items *service.ItemService
	wear  *store.WearStore
}

func TestIntegrationWearStore_ListItemCoWears(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	jeans := createItem(t, ctx, env.items, userID)
	boots := createItem(t, ctx, env.items, userID)
	groupID := uuid.Must(uuid.NewV7())
	_, err := env.owner.Exec(t.Context(), `UPDATE items SET group_id = $1 WHERE id = $2`, groupID, boots.ID)
	require.NoError(t, err)
	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	strangers := createItem(t, strangerCtx, env.items, strangerID)

	day1 := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	day3 := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	for _, wear := range []struct {
		ctx context.Context
		in  service.CreateWearEventInput
	}{
		{ctx, service.CreateWearEventInput{ItemID: item.ID, WornOn: day1, Source: service.WearSourceManual}},
		{ctx, service.CreateWearEventInput{ItemID: jeans.ID, WornOn: day1, Source: service.WearSourceManual}},
		{ctx, service.CreateWearEventInput{ItemID: item.ID, WornOn: day2, Source: service.WearSourceManual}},
		{ctx, service.CreateWearEventInput{ItemID: boots.ID, WornOn: day2, Source: service.WearSourceManual}},
		{ctx, service.CreateWearEventInput{ItemID: jeans.ID, WornOn: day3, Source: service.WearSourceManual}},
		{strangerCtx, service.CreateWearEventInput{ItemID: strangers.ID, WornOn: day1, Source: service.WearSourceManual}},
	} {
		_, err := env.wear.CreateWearEvent(wear.ctx, wear.in)
		require.NoError(t, err)
	}

	got, err := env.wear.ListItemCoWears(ctx, item.ID)
	require.NoError(t, err)

	require.Len(t, got, 2)
	assert.True(t, day2.Equal(got[0].WornOn))
	assert.Equal(t, boots.ID, got[0].Item.ID)
	require.NotNil(t, got[0].Item.GroupID)
	assert.Equal(t, groupID, *got[0].Item.GroupID)
	assert.True(t, day1.Equal(got[1].WornOn))
	assert.Equal(t, jeans.ID, got[1].Item.ID)
	assert.Equal(t, jeans.Name, got[1].Item.Name)

	got, err = env.wear.ListItemCoWears(strangerCtx, item.ID)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestIntegrationWearStore_ListItemWashEvents(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	other := createItem(t, ctx, env.items, userID)

	older := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	_, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: item.ID, WornOn: older, Source: service.WearSourceManual})
	require.NoError(t, err)
	for _, in := range []service.MarkWashedInput{{ItemID: item.ID, WashedOn: older}, {ItemID: item.ID, WashedOn: newer}, {ItemID: other.ID, WashedOn: newer}} {
		_, err := env.wear.MarkItemWashed(ctx, in)
		require.NoError(t, err)
	}

	got, err := env.wear.ListItemWashEvents(ctx, item.ID)
	require.NoError(t, err)

	require.Len(t, got, 2)
	assert.True(t, newer.Equal(got[0].WashedOn))
	assert.Equal(t, 0, got[0].WearsBefore)
	assert.True(t, older.Equal(got[1].WashedOn))
	assert.Equal(t, 1, got[1].WearsBefore)
	assert.NotEqual(t, uuid.Nil, got[1].ID)

	got, err = env.wear.ListItemWashEvents(authContext(t.Context(), createUser(t, env.pool)), item.ID)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func setupWearStore(t *testing.T) wearStoreEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)

	return wearStoreEnv{
		pool:  pool,
		owner: gothreadstest.OwnerPool(t, pool),
		items: service.NewItemService(service.NewItemServiceInput{
			Queries:      db.New(pool),
			Transactions: store.NewItemTransactions(pool),
		}),
		wear: store.NewWearStore(pool),
	}
}

func createUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()

	id := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(),
		`INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, $3, $4, $5)`,
		id, id.String()+"@test.com", "Test User", "test-sub-"+id.String(), "test",
	)
	require.NoError(t, err)
	return id
}

func authContext(ctx context.Context, userID uuid.UUID) context.Context {
	return identity.SetInContext(ctx, identity.User{UserID: userID, IsAuthenticated: true})
}

func listThresholds(t *testing.T, ctx context.Context, items *service.ItemService) map[string]int {
	t.Helper()

	listed, err := items.ListItems(ctx)
	require.NoError(t, err)
	return itemThresholds(listed)
}

func listOutfitThresholds(t *testing.T, ctx context.Context, outfits *service.OutfitService) map[string]int {
	t.Helper()

	listed, err := outfits.ListOutfits(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	return itemThresholds(listed[0].Items)
}

func itemThresholds(items []service.Item) map[string]int {
	thresholds := map[string]int{}
	for _, item := range items {
		thresholds[item.Name] = item.Laundry.Threshold
	}
	return thresholds
}

func createItem(t *testing.T, ctx context.Context, items *service.ItemService, userID uuid.UUID) service.Item {
	t.Helper()

	item, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Shirt", Category: "tops"})
	require.NoError(t, err)
	return item
}
