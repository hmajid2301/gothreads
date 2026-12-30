package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationCalendarEntries_CoexistOnDate(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	first := createOutfitWith(t, ctx, db.New(env.pool), userID, "Going out", item.ID)
	second := createOutfitWith(t, ctx, db.New(env.pool), userID, "Lounging", item.ID)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	firstEntry, err := env.wear.SetOutfitDay(ctx, worn(day, first.ID))
	require.NoError(t, err)
	label := "Lounging"
	secondEntry, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{
		Day: day, OutfitID: second.ID, Status: service.OutfitDayPlanned, Label: &label, Append: true,
	})
	require.NoError(t, err, "another outfit must fit on an occupied date")
	require.NotEqual(t, uuid.Nil, firstEntry.ID)
	require.NotEqual(t, firstEntry.ID, secondEntry.ID)
	ref := service.EntryRef{Day: day, ID: secondEntry.ID}
	require.NoError(t, env.wear.SetCalendarEntryPhoto(ctx, service.SetCalendarEntryPhotoInput{Ref: ref, PhotoURL: "/images/lounge.jpg"}))

	entries, err := env.wear.ListOutfitDays(ctx, day, day)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	assert.Equal(t, first.ID, entries[0].OutfitID)
	assert.Equal(t, service.OutfitDayWorn, entries[0].Status)
	assert.Equal(t, second.ID, entries[1].OutfitID)
	assert.Equal(t, service.OutfitDayPlanned, entries[1].Status)
	assert.Equal(t, "Lounging", entries[1].Label)
	assert.Equal(t, "/images/lounge.jpg", entries[1].Cover)
	assert.Empty(t, entries[0].Cover)
	assertWears(t, env, ctx, map[uuid.UUID]int{item.ID: 1})

	_, err = env.wear.ConfirmCalendarEntry(ctx, service.ConfirmCalendarEntryInput{Ref: ref})
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{item.ID: 1})
	events, err := env.wear.ListItemWearEvents(ctx, item.ID)
	require.NoError(t, err)
	var names []string
	for _, event := range events {
		names = append(names, event.OutfitName)
	}
	assert.ElementsMatch(t, []string{"Going out", "Lounging"}, names)

	other := authContext(t.Context(), createUser(t, env.pool))
	require.ErrorIs(t, env.wear.ClearCalendarEntry(other, ref), service.ErrNotFound)
	require.ErrorIs(t, env.wear.ClearCalendarEntry(ctx, service.EntryRef{Day: day.AddDate(0, 0, 1), ID: ref.ID}), service.ErrNotFound)
	require.NoError(t, env.wear.ClearCalendarEntry(ctx, ref))
	entries, err = env.wear.ListOutfitDays(ctx, day, day)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, firstEntry.ID, entries[0].ID)
	assertWears(t, env, ctx, map[uuid.UUID]int{item.ID: 1})
}

func TestIntegrationWearStore_SetOutfitDay(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := db.New(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	shirt := createItem(t, ctx, env.items, userID)
	jeans := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, outfits, userID, "Work", shirt.ID, jeans.ID)
	gym := createOutfitWith(t, ctx, outfits, userID, "Gym", shirt.ID)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	od, err := env.wear.SetOutfitDay(ctx, worn(day, work.ID))
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, od.ID)
	assert.Equal(t, service.OutfitDay{ID: od.ID, Day: day, OutfitID: work.ID, OutfitName: "Work", Status: service.OutfitDayWorn, Main: true}, od)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 1})

	_, err = env.wear.SetOutfitDay(ctx, worn(day, work.ID))
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 1})

	_, err = env.wear.SetOutfitDay(ctx, worn(day, gym.ID))
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 0})

	days, err := env.wear.ListOutfitDays(ctx, day.AddDate(0, 0, -1), day.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.Equal(t, []service.OutfitDay{{ID: od.ID, Day: day, OutfitID: gym.ID, OutfitName: "Gym", Status: service.OutfitDayWorn, Items: []service.Item{{ID: shirt.ID, Name: shirt.Name, Category: shirt.Category, ImageURL: shirt.ImageURL, Laundry: service.Laundry{WearsSinceWash: 1, Threshold: accountLaundryThreshold}}}}}, days)

	require.NoError(t, env.wear.ClearOutfitDay(ctx, day))
	days, err = env.wear.ListOutfitDays(ctx, day, day)
	require.NoError(t, err)
	assert.Empty(t, days)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 0, jeans.ID: 0})
	assert.Equal(t, 0, countCalendarWears(t, env, userID))
}

func TestIntegrationWearStore_ClearOutfitDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name           string
		status         service.OutfitDayStatus
		manualSameDay  bool
		otherWornDay   bool
		removeJeans    bool
		washAfter      bool
		wantShirt      int
		wantJeans      int
		wantSinceWash  int
		wantCalendar   int
		wantManualKept bool
	}{
		{name: "worn day removes its calendar wears", status: service.OutfitDayWorn, wantShirt: 0, wantJeans: 0},
		{name: "planned day leaves wears alone", status: service.OutfitDayPlanned, otherWornDay: true, wantShirt: 1, wantJeans: 1, wantSinceWash: 1, wantCalendar: 2},
		{name: "manual wear on the same day is kept", status: service.OutfitDayWorn, manualSameDay: true, wantShirt: 1, wantJeans: 0, wantSinceWash: 1, wantManualKept: true},
		{name: "other worn days are kept", status: service.OutfitDayWorn, otherWornDay: true, wantShirt: 1, wantJeans: 1, wantSinceWash: 1, wantCalendar: 2},
		{name: "item removed from the outfit since is still corrected", status: service.OutfitDayWorn, removeJeans: true, wantShirt: 0, wantJeans: 0},
		{name: "wears since wash never goes below zero", status: service.OutfitDayWorn, washAfter: true, wantShirt: 0, wantJeans: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			outfits := db.New(env.pool)
			userID := createUser(t, env.pool)
			ctx := authContext(t.Context(), userID)
			shirt := createItem(t, ctx, env.items, userID)
			jeans := createItem(t, ctx, env.items, userID)
			work := createOutfitWith(t, ctx, outfits, userID, "Work", shirt.ID, jeans.ID)

			if tt.status == service.OutfitDayWorn {
				_, err := env.wear.SetOutfitDay(ctx, worn(day, work.ID))
				require.NoError(t, err)
			} else {
				_, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: work.ID, Status: service.OutfitDayPlanned})
				require.NoError(t, err)
			}
			if tt.otherWornDay {
				_, err := env.wear.SetOutfitDay(ctx, worn(day.AddDate(0, 0, -1), work.ID))
				require.NoError(t, err)
			}
			if tt.manualSameDay {
				_, err := env.wear.CreateWearEvent(ctx, service.CreateWearEventInput{ItemID: shirt.ID, WornOn: day, Source: service.WearSourceManual})
				require.NoError(t, err)
			}
			if tt.removeJeans {
				_, err := outfits.UpdateOutfit(ctx, db.UpdateOutfitParams{ID: work.ID, Name: "Work", ItemIds: []uuid.UUID{shirt.ID}, Positions: []int32{0}, Tags: []string{}, Seasons: []string{}})
				require.NoError(t, err)
			}
			if tt.washAfter {
				_, err := env.wear.MarkItemWashed(ctx, service.MarkWashedInput{ItemID: shirt.ID, WashedOn: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)})
				require.NoError(t, err)
			}

			require.NoError(t, env.wear.ClearOutfitDay(ctx, day))

			days, err := env.wear.ListOutfitDays(ctx, day, day)
			require.NoError(t, err)
			assert.Empty(t, days)

			gotShirt, err := env.items.GetItem(ctx, shirt.ID)
			require.NoError(t, err)
			gotJeans, err := env.items.GetItem(ctx, jeans.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantShirt, gotShirt.WearCount)
			assert.Equal(t, tt.wantSinceWash, gotShirt.Laundry.WearsSinceWash)
			assert.Equal(t, tt.wantJeans, gotJeans.WearCount)
			assert.Equal(t, tt.wantCalendar, countCalendarWears(t, env, userID))

			events, err := env.wear.ListItemWearEvents(ctx, shirt.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantManualKept, len(events) == 1 && events[0].Source == service.WearSourceManual)
		})
	}
}

func TestIntegrationWearStore_ClearOutfitDayOtherUser(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := db.New(env.pool)
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)
	outfit := createOutfitWith(t, ownerCtx, outfits, ownerID, "Mine", item.ID)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	_, err := env.wear.SetOutfitDay(ownerCtx, worn(day, outfit.ID))
	require.NoError(t, err)

	strangerCtx := authContext(t.Context(), createUser(t, env.pool))
	require.NoError(t, env.wear.ClearOutfitDay(strangerCtx, day))

	assertWears(t, env, ownerCtx, map[uuid.UUID]int{item.ID: 1})
	assert.Equal(t, 1, countCalendarWears(t, env, ownerID))
}

func TestIntegrationWearStore_SetOutfitDayPlanned(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := db.New(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	shirt := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, outfits, userID, "Work", shirt.ID)
	gym := createOutfitWith(t, ctx, outfits, userID, "Gym", shirt.ID)
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	planned := func(outfitID uuid.UUID) service.SetOutfitDayParams {
		return service.SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: service.OutfitDayPlanned}
	}

	tests := []struct {
		name      string
		params    service.SetOutfitDayParams
		wantWears int
	}{
		{name: "planning logs no wear", params: planned(work.ID), wantWears: 0},
		{name: "re-planning another outfit logs no wear", params: planned(gym.ID), wantWears: 0},
		{name: "saving the planned outfit as worn logs once", params: worn(day, gym.ID), wantWears: 1},
		{name: "saving it as worn again logs nothing", params: worn(day, gym.ID), wantWears: 1},
	}

	var firstID uuid.UUID
	for _, tt := range tests {
		od, err := env.wear.SetOutfitDay(ctx, tt.params)
		require.NoError(t, err, tt.name)
		if firstID == uuid.Nil {
			firstID = od.ID
		}
		assert.Equal(t, firstID, od.ID, tt.name)
		assert.Equal(t, tt.params.Status, od.Status, tt.name)
		assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: tt.wantWears})
	}

	days, err := env.wear.ListOutfitDays(ctx, day, day)
	require.NoError(t, err)
	assert.Equal(t, []service.OutfitDay{{ID: firstID, Day: day, OutfitID: gym.ID, OutfitName: "Gym", Status: service.OutfitDayWorn, Items: []service.Item{{ID: shirt.ID, Name: shirt.Name, Category: shirt.Category, ImageURL: shirt.ImageURL, Laundry: service.Laundry{WearsSinceWash: 1, Threshold: accountLaundryThreshold}}}}}, days)
}

func TestIntegrationWearStore_ConfirmOutfitDay(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := db.New(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)

	shirt := createItem(t, ctx, env.items, userID)
	jeans := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, outfits, userID, "Work", shirt.ID, jeans.ID)
	plannedDay := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	wornDay := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	emptyDay := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

	plannedEntry, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: plannedDay, OutfitID: work.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, worn(wornDay, work.ID))
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: 1, jeans.ID: 1})

	tests := []struct {
		name      string
		ctx       context.Context
		day       time.Time
		wantErr   error
		wantWears int
	}{
		{name: "confirming a planned day logs its wears", ctx: ctx, day: plannedDay, wantWears: 2},
		{name: "confirming it again is not found", ctx: ctx, day: plannedDay, wantErr: service.ErrNotFound, wantWears: 2},
		{name: "an already worn day is not found", ctx: ctx, day: wornDay, wantErr: service.ErrNotFound, wantWears: 2},
		{name: "an empty day is not found", ctx: ctx, day: emptyDay, wantErr: service.ErrNotFound, wantWears: 2},
		{name: "another user's day is not found", ctx: authContext(t.Context(), createUser(t, env.pool)), day: plannedDay, wantErr: service.ErrNotFound, wantWears: 2},
	}

	for _, tt := range tests {
		od, err := env.wear.ConfirmOutfitDay(tt.ctx, tt.day)
		if tt.wantErr != nil {
			require.ErrorIs(t, err, tt.wantErr, tt.name)
		} else {
			require.NoError(t, err, tt.name)
			assert.Equal(t, service.OutfitDay{ID: plannedEntry.ID, Day: tt.day, OutfitID: work.ID, OutfitName: "Work", Status: service.OutfitDayWorn}, od, tt.name)
		}
		assertWears(t, env, ctx, map[uuid.UUID]int{shirt.ID: tt.wantWears, jeans.ID: tt.wantWears})
	}
}

func TestIntegrationWearStore_UnlogCalendarEntry(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	tee, jeans, chinos := createItem(t, ctx, env.items, userID), createItem(t, ctx, env.items, userID), createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, db.New(env.pool), userID, "Work", tee.ID, jeans.ID)
	office, err := store.NewOccasionStore(env.pool).EnsureOccasion(ctx, "Office")
	require.NoError(t, err)
	plannedDay := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	directDay := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

	label := "Pitch day"
	planned, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: plannedDay, OutfitID: work.ID, Status: service.OutfitDayPlanned, Label: &label})
	require.NoError(t, err)
	ref := service.EntryRef{Day: plannedDay, ID: planned.ID}
	_, err = env.wear.SetCalendarEntryPieces(ctx, pieces(ref, []uuid.UUID{tee.ID, chinos.ID}...))
	require.NoError(t, err)
	require.NoError(t, env.wear.SetCalendarEntryOccasions(ctx, service.SetCalendarEntryOccasionsInput{Ref: ref, OccasionIDs: []uuid.UUID{office.ID}}))
	require.NoError(t, env.wear.SetCalendarEntryPhoto(ctx, service.SetCalendarEntryPhotoInput{Ref: ref, PhotoURL: "/images/pitch.jpg"}))
	_, err = env.wear.ConfirmCalendarEntry(ctx, service.ConfirmCalendarEntryInput{Ref: ref})
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 1, chinos.ID: 1, jeans.ID: 0})

	outcome, err := env.wear.UnlogCalendarEntry(ctx, ref)
	require.NoError(t, err)
	assert.Equal(t, service.UnlogBackToPlanned, outcome)
	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 0, chinos.ID: 0, jeans.ID: 0})
	assert.Zero(t, countCalendarWears(t, env, userID))
	days, err := env.wear.ListOutfitDays(ctx, plannedDay, plannedDay)
	require.NoError(t, err)
	require.Len(t, days, 1)
	assert.Equal(t, planned.ID, days[0].ID)
	assert.Equal(t, service.OutfitDayPlanned, days[0].Status)
	assert.Equal(t, "Pitch day", days[0].Label)
	assert.Equal(t, "/images/pitch.jpg", days[0].Cover)
	assert.NotEqual(t, work.ID, days[0].OutfitID, "the swapped plan is its own outfit")
	assert.Equal(t, []uuid.UUID{tee.ID, chinos.ID}, dayItemIDs(t, env, ctx, plannedDay))
	require.Len(t, days[0].Occasions, 1)
	assert.Equal(t, office.ID, days[0].Occasions[0].ID)

	_, err = env.wear.UnlogCalendarEntry(ctx, ref)
	require.ErrorIs(t, err, service.ErrOutfitDayNotWorn, "a plan has nothing to unlog")
	_, err = env.wear.ConfirmCalendarEntry(ctx, service.ConfirmCalendarEntryInput{Ref: ref})
	require.NoError(t, err, "the reverted plan can be logged again")
	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 1, chinos.ID: 1})

	direct, err := env.wear.SetOutfitDay(ctx, worn(directDay, work.ID))
	require.NoError(t, err)
	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 2, jeans.ID: 1})
	outcome, err = env.wear.UnlogCalendarEntry(ctx, service.EntryRef{Day: directDay, ID: direct.ID})
	require.NoError(t, err)
	assert.Equal(t, service.UnlogRemoved, outcome, "a wear logged without a plan has no plan to go back to")
	days, err = env.wear.ListOutfitDays(ctx, directDay, directDay)
	require.NoError(t, err)
	assert.Empty(t, days)
	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 1, jeans.ID: 0})

	_, err = env.wear.UnlogCalendarEntry(authContext(t.Context(), createUser(t, env.pool)), ref)
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestIntegrationWearStore_CalendarItemLockOrder(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"confirm", "set", "clear", "swap"} {
		t.Run(name, func(t *testing.T) { checkCalendarItemLockOrder(t, name) })
	}
}

func checkCalendarItemLockOrder(t *testing.T, name string) {
	t.Helper()
	env := setupWearStore(t)
	owner := createUser(t, env.pool)
	ctx := authContext(t.Context(), owner)
	low, high := createItem(t, ctx, env.items, owner), createItem(t, ctx, env.items, owner)
	if low.ID.String() > high.ID.String() {
		low, high = high, low
	}
	outfit := createOutfitWith(t, ctx, db.New(env.pool), owner, "Reverse", high.ID, low.ID)
	day := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	lowOnly := createOutfitWith(t, ctx, db.New(env.pool), owner, "Low", low.ID)
	var err error
	switch name {
	case "confirm":
		_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: outfit.ID, Status: service.OutfitDayPlanned})
	case "clear":
		_, err = env.wear.SetOutfitDay(ctx, worn(day, outfit.ID))
	case "swap":
		highOnly := createOutfitWith(t, ctx, db.New(env.pool), owner, "High", high.ID)
		_, err = env.wear.SetOutfitDay(ctx, worn(day, highOnly.ID))
	}
	require.NoError(t, err)

	// Make the unordered UPDATE's heap scan visit the higher UUID first.
	_, err = env.owner.Exec(t.Context(), `CREATE INDEX items_reverse_id ON items (id DESC)`)
	require.NoError(t, err)
	_, err = env.owner.Exec(t.Context(), `CLUSTER items USING items_reverse_id`)
	require.NoError(t, err)

	raceCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	draft, err := env.pool.Begin(raceCtx)
	require.NoError(t, err)
	defer func() { _ = draft.Rollback(ctx) }()
	locked, err := db.New(draft).LockTripDraftWardrobeItems(raceCtx, db.LockTripDraftWardrobeItemsParams{
		UserID: owner, ItemIds: []uuid.UUID{low.ID},
	})
	require.NoError(t, err)
	require.Len(t, locked, 1)

	calendar, err := env.pool.Begin(raceCtx)
	require.NoError(t, err)
	_, err = calendar.Exec(raceCtx, `SELECT set_config('enable_indexscan', 'off', true),
		set_config('enable_bitmapscan', 'off', true), set_config('enable_nestloop', 'off', true),
		set_config('enable_mergejoin', 'off', true)`)
	if err != nil {
		_ = calendar.Rollback(ctx)
	}
	require.NoError(t, err)
	calendarPID, draftPID := calendar.Conn().PgConn().PID(), draft.Conn().PgConn().PID()
	result := make(chan error, 1)
	go func() {
		defer func() { _ = calendar.Rollback(ctx) }()
		q := db.New(calendar)
		date := pgtype.Date{Time: day, Valid: true}
		err := q.LockCalendarDay(raceCtx, date)
		if err != nil {
			result <- err
			return
		}
		if name == "set" {
			_, err = q.SetOutfitDay(raceCtx, db.SetOutfitDayParams{WornOn: date, OutfitID: outfit.ID, Status: "worn"})
		} else {
			id, resolveErr := q.ResolveCalendarEntry(raceCtx, db.ResolveCalendarEntryParams{WornOn: date})
			if resolveErr != nil {
				result <- resolveErr
				return
			}
			switch name {
			case "confirm":
				_, err = q.ConfirmOutfitDay(raceCtx, id)
			case "clear":
				err = q.ClearOutfitDay(raceCtx, id)
			case "swap":
				_, err = q.RepointCalendarEntry(raceCtx, db.RepointCalendarEntryParams{EntryID: id, OutfitID: lowOnly.ID})
			}
		}
		if err == nil {
			err = calendar.Commit(raceCtx)
		}
		result <- err
	}()

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		var blocked bool
		err := env.pool.QueryRow(raceCtx, `SELECT $1::int = ANY(pg_blocking_pids($2::int))`, draftPID, calendarPID).Scan(&blocked)
		require.NoError(c, err)
		require.True(c, blocked, "Calendar must be waiting on the lower UUID")
	}, 5*time.Second, 10*time.Millisecond)

	// Draft apply can advance to the higher UUID without waiting on Calendar.
	var id uuid.UUID
	err = draft.QueryRow(raceCtx, `SELECT id FROM items WHERE id = $1 FOR SHARE NOWAIT`, high.ID).Scan(&id)
	require.NoError(t, err, "Calendar locked the higher UUID before the lower UUID")
	require.NoError(t, draft.Commit(raceCtx))
	require.NoError(t, <-result)
	wantLow, wantHigh := 1, 1
	switch name {
	case "clear":
		wantLow, wantHigh = 0, 0
	case "swap":
		wantHigh = 0
	}
	assertWears(t, env, ctx, map[uuid.UUID]int{low.ID: wantLow, high.ID: wantHigh})
	assert.Equal(t, wantLow+wantHigh, countCalendarWears(t, env, owner))
}

func TestIntegrationWearStore_SetOutfitDayOtherUsersOutfit(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := db.New(env.pool)
	ownerID := createUser(t, env.pool)
	ownerCtx := authContext(t.Context(), ownerID)
	item := createItem(t, ownerCtx, env.items, ownerID)
	outfit := createOutfitWith(t, ownerCtx, outfits, ownerID, "Mine", item.ID)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		outfitID uuid.UUID
	}{
		{name: "outfit owned by another user", outfitID: outfit.ID},
		{name: "outfit does not exist", outfitID: uuid.Must(uuid.NewV7())},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			strangerCtx := authContext(t.Context(), createUser(t, env.pool))

			_, err := env.wear.SetOutfitDay(strangerCtx, worn(day, tt.outfitID))
			require.ErrorIs(t, err, service.ErrNotFound)
		})
	}

	assertWears(t, env, ownerCtx, map[uuid.UUID]int{item.ID: 0})
	days, err := env.wear.ListOutfitDays(ownerCtx, day, day)
	require.NoError(t, err)
	assert.Empty(t, days)
}

func TestIntegrationWearStore_SetCalendarEntryPieces(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		status     service.OutfitDayStatus
		existing   []string
		wantReuse  string
		wantSwap   map[string]int
		wantBack   map[string]int
		wantCreate bool
	}{
		{name: "worn day moves to a new unsaved outfit and its wears follow", status: service.OutfitDayWorn, wantCreate: true, wantSwap: map[string]int{"tee": 1, "jeans": 0, "chinos": 1}, wantBack: map[string]int{"tee": 1, "jeans": 1, "chinos": 0}},
		{name: "planned day moves to a new unsaved outfit and logs no wears", status: service.OutfitDayPlanned, wantCreate: true, wantSwap: map[string]int{"tee": 0, "jeans": 0, "chinos": 0}, wantBack: map[string]int{"tee": 0, "jeans": 0, "chinos": 0}},
		{name: "pieces matching a saved outfit reuse it", status: service.OutfitDayWorn, existing: []string{"saved"}, wantReuse: "saved", wantSwap: map[string]int{"tee": 1, "jeans": 0, "chinos": 1}, wantBack: map[string]int{"tee": 1, "jeans": 1, "chinos": 0}},
		{name: "pieces matching an unsaved outfit reuse it", status: service.OutfitDayWorn, existing: []string{"unsaved"}, wantReuse: "unsaved", wantSwap: map[string]int{"tee": 1, "jeans": 0, "chinos": 1}, wantBack: map[string]int{"tee": 1, "jeans": 1, "chinos": 0}},
		{name: "a saved outfit is reused before an unsaved one", status: service.OutfitDayPlanned, existing: []string{"unsaved", "saved"}, wantReuse: "saved", wantSwap: map[string]int{"tee": 0, "jeans": 0, "chinos": 0}, wantBack: map[string]int{"tee": 0, "jeans": 0, "chinos": 0}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			outfits := db.New(env.pool)
			userID := createUser(t, env.pool)
			ctx := authContext(t.Context(), userID)
			items := map[string]service.Item{"tee": createItem(t, ctx, env.items, userID), "jeans": createItem(t, ctx, env.items, userID), "chinos": createItem(t, ctx, env.items, userID)}
			work, err := outfits.CreateOutfit(ctx, db.CreateOutfitParams{
				UserID: userID, Name: "Work", Tags: []string{"office"}, Seasons: []string{"autumn"}, ItemIds: []uuid.UUID{items["tee"].ID, items["jeans"].ID},
			})
			require.NoError(t, err)
			reusable := map[string]uuid.UUID{}
			for i, kind := range tt.existing {
				row, err := outfits.CreateOutfit(ctx, db.CreateOutfitParams{
					UserID: userID, Name: fmt.Sprintf("Chinos Day %s", kind), Seasons: []string{}, Tags: []string{}, ItemIds: []uuid.UUID{items["chinos"].ID, items["tee"].ID}, Unsaved: kind == "unsaved",
				})
				require.NoError(t, err)
				reusable[kind] = row.ID
				if kind == "unsaved" {
					_, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: time.Date(2026, 11, 10+i, 0, 0, 0, 0, time.UTC), OutfitID: row.ID, Status: service.OutfitDayPlanned})
					require.NoError(t, err)
				}
			}
			day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			entry, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: work.ID, Status: tt.status})
			require.NoError(t, err)
			before := countOutfits(t, env, userID)

			od, err := env.wear.SetCalendarEntryPieces(ctx, pieces(service.EntryRef{Day: day, ID: entry.ID}, items["tee"].ID, items["chinos"].ID))

			require.NoError(t, err)
			assert.Equal(t, entry.ID, od.ID)
			assert.NotEqual(t, work.ID, od.OutfitID)
			if tt.wantCreate {
				assert.Equal(t, before+1, countOutfits(t, env, userID))
				assert.Equal(t, "Swapped pieces", od.OutfitName)
				var seasons, tags []string
				var saved bool
				require.NoError(t, env.owner.QueryRow(t.Context(), `SELECT o.seasons, ARRAY(SELECT tag FROM outfit_tags WHERE outfit_id = o.id), o.saved
					FROM outfits o WHERE o.id = $1`, od.OutfitID).Scan(&seasons, &tags, &saved))
				assert.Equal(t, []string{"autumn"}, seasons, "the new outfit keeps the day's seasons")
				assert.Equal(t, []string{"office"}, tags, "and its tags")
				assert.False(t, saved, "an outfit made from a day's pieces is unsaved")
			} else {
				assert.Equal(t, reusable[tt.wantReuse], od.OutfitID)
				assert.Equal(t, before, countOutfits(t, env, userID), "no outfit is created")
			}
			assertNamedWears(t, env, ctx, items, tt.wantSwap)
			assert.ElementsMatch(t, []uuid.UUID{items["tee"].ID, items["chinos"].ID}, dayItemIDs(t, env, ctx, day))
			assert.Equal(t, []uuid.UUID{items["tee"].ID, items["jeans"].ID}, outfitItemIDs(t, env, work.ID), "a day swap leaves the saved outfit alone")

			od, err = env.wear.SetCalendarEntryPieces(ctx, pieces(service.EntryRef{Day: day}, items["jeans"].ID, items["tee"].ID))

			require.NoError(t, err)
			assert.Equal(t, work.ID, od.OutfitID, "swapping back points at the original outfit")
			assert.Equal(t, before, countOutfits(t, env, userID), "an unsaved outfit no day uses is deleted, saved or still-used ones stay")
			assertNamedWears(t, env, ctx, items, tt.wantBack)
		})
	}
}

func TestIntegrationWearStore_SwapLifecycle(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := db.New(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	items := map[string]service.Item{"tee": createItem(t, ctx, env.items, userID), "jeans": createItem(t, ctx, env.items, userID), "chinos": createItem(t, ctx, env.items, userID)}
	work := createOutfitWith(t, ctx, outfits, userID, "Work", items["tee"].ID, items["jeans"].ID)
	gym := createOutfitWith(t, ctx, outfits, userID, "Gym", items["tee"].ID)
	day := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	swap := []uuid.UUID{items["tee"].ID, items["chinos"].ID}

	_, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: work.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)
	planned, err := env.wear.SetCalendarEntryPieces(ctx, pieces(service.EntryRef{Day: day}, swap...))
	require.NoError(t, err)
	_, err = env.wear.ConfirmOutfitDay(ctx, day)
	require.NoError(t, err)
	assertNamedWears(t, env, ctx, items, map[string]int{"tee": 1, "jeans": 0, "chinos": 1})
	assert.Equal(t, 3, countOutfits(t, env, userID))

	_, err = env.wear.SetOutfitDay(ctx, worn(day, gym.ID))
	require.NoError(t, err)
	assertNamedWears(t, env, ctx, items, map[string]int{"tee": 1, "jeans": 0, "chinos": 0})
	assert.Equal(t, 2, countOutfits(t, env, userID), "repointing the day deletes the unsaved outfit")

	_, err = env.wear.SetOutfitDay(ctx, worn(day, work.ID))
	require.NoError(t, err)
	again, err := env.wear.SetCalendarEntryPieces(ctx, pieces(service.EntryRef{Day: day}, swap...))
	require.NoError(t, err)
	assert.NotEqual(t, planned.OutfitID, again.OutfitID, "the deleted outfit is made again")
	assertNamedWears(t, env, ctx, items, map[string]int{"tee": 1, "jeans": 0, "chinos": 1})

	require.NoError(t, env.wear.ClearOutfitDay(ctx, day))
	assertNamedWears(t, env, ctx, items, map[string]int{"tee": 0, "jeans": 0, "chinos": 0})
	assert.Equal(t, 2, countOutfits(t, env, userID), "clearing the day deletes the unsaved outfit")
}

func TestIntegrationWearStore_SetCalendarEntryPiecesErrors(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := db.New(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	tee := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, outfits, userID, "Work", tee.ID)
	day := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	_, err := env.wear.SetOutfitDay(ctx, worn(day, work.ID))
	require.NoError(t, err)

	strangerID := createUser(t, env.pool)
	strangerCtx := authContext(t.Context(), strangerID)
	strangerItem := createItem(t, strangerCtx, env.items, strangerID)

	tests := []struct {
		name  string
		ctx   context.Context
		day   time.Time
		items []uuid.UUID
	}{
		{name: "a day with no outfit", ctx: ctx, day: day.AddDate(0, 0, 1), items: []uuid.UUID{tee.ID}},
		{name: "another user's day", ctx: strangerCtx, day: day, items: []uuid.UUID{strangerItem.ID}},
		{name: "another user's item", ctx: ctx, day: day, items: []uuid.UUID{tee.ID, strangerItem.ID}},
		{name: "no pieces", ctx: ctx, day: day},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := env.wear.SetCalendarEntryPieces(tt.ctx, pieces(service.EntryRef{Day: tt.day}, tt.items...))
			require.ErrorIs(t, err, service.ErrNotFound)
		})
	}
	assert.Equal(t, 1, countOutfits(t, env, userID))
	assert.Zero(t, countOutfits(t, env, strangerID))
	assertWears(t, env, ctx, map[uuid.UUID]int{tee.ID: 1})
}

func TestIntegrationWearStore_ListOutfitDaysItemColours(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		swapped bool
	}{
		{name: "outfit items"},
		{name: "swapped day items", swapped: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := setupWearStore(t)
			userID := createUser(t, env.pool)
			ctx := authContext(t.Context(), userID)
			suit, err := env.items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Navy Suit", Category: "Outerwear", OuterwearType: "Suit", Color: "Midnight", ColorSwatch: "Navy"})
			require.NoError(t, err)
			tee := createItem(t, ctx, env.items, userID)
			outfit := createOutfitWith(t, ctx, db.New(env.pool), userID, "Wedding", tee.ID, suit.ID)
			day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			_, err = env.wear.SetOutfitDay(ctx, worn(day, outfit.ID))
			require.NoError(t, err)
			if tt.swapped {
				_, err = env.wear.SetCalendarEntryPieces(ctx, pieces(service.EntryRef{Day: day}, []uuid.UUID{suit.ID}...))
				require.NoError(t, err)
			}

			entries, err := env.wear.ListOutfitDays(ctx, day, day)
			require.NoError(t, err)

			require.Len(t, entries, 1)
			var got service.Item
			for _, item := range entries[0].Items {
				if item.ID == suit.ID {
					got = item
				}
			}
			assert.Equal(t, "Midnight", got.Color)
			assert.Equal(t, "Navy", got.ColorSwatch)
			assert.Equal(t, "Suit", got.OuterwearType)
			assert.True(t, service.IsSuit(got))
		})
	}
}

func TestIntegrationMigration_OutfitDayItems(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	gothreadstest.MigrateDownTo(t, pool, 20261211000006)
	var exists bool
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT to_regclass('outfit_day_items') IS NOT NULL").Scan(&exists))
	assert.False(t, exists)

	gothreadstest.MigrateUpTo(t, pool, 20261212000001)
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT to_regclass('outfit_day_items') IS NOT NULL").Scan(&exists))
	assert.True(t, exists)
}

func createOutfitWith(t *testing.T, ctx context.Context, outfits *db.Queries, userID uuid.UUID, name string, itemIDs ...uuid.UUID) db.CreateOutfitRow {
	t.Helper()

	outfit, err := outfits.CreateOutfit(ctx, db.CreateOutfitParams{UserID: userID, Name: name, ItemIds: itemIDs, Tags: []string{}, Seasons: []string{}})
	require.NoError(t, err)
	return outfit
}

func countCalendarWears(t *testing.T, env wearStoreEnv, userID uuid.UUID) int {
	t.Helper()

	var n int
	require.NoError(t, env.owner.QueryRow(t.Context(), `SELECT count(*) FROM wear_history WHERE user_id = $1 AND source = 'calendar'`, userID).Scan(&n))
	return n
}

func worn(day time.Time, outfitID uuid.UUID) service.SetOutfitDayParams {
	return service.SetOutfitDayParams{Day: day, OutfitID: outfitID, Status: service.OutfitDayWorn}
}

func assertWears(t *testing.T, env wearStoreEnv, ctx context.Context, want map[uuid.UUID]int) {
	t.Helper()

	for id, count := range want {
		got, err := env.items.GetItem(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, count, got.WearCount, "wear_count for %s", id)
		assert.Equal(t, count, got.Laundry.WearsSinceWash, "wears_since_wash for %s", id)
	}
}

func assertNamedWears(t *testing.T, env wearStoreEnv, ctx context.Context, items map[string]service.Item, want map[string]int) {
	t.Helper()

	for name, count := range want {
		got, err := env.items.GetItem(ctx, items[name].ID)
		require.NoError(t, err)
		assert.Equal(t, count, got.WearCount, "wear_count for %s", name)
		assert.Equal(t, count, got.Laundry.WearsSinceWash, "wears_since_wash for %s", name)
	}
}

func dayItemIDs(t *testing.T, env wearStoreEnv, ctx context.Context, day time.Time) []uuid.UUID {
	t.Helper()

	days, err := env.wear.ListOutfitDays(ctx, day, day)
	require.NoError(t, err)
	require.Len(t, days, 1)
	return itemIDs(days[0].Items)
}

func outfitItemIDs(t *testing.T, env wearStoreEnv, outfitID uuid.UUID) []uuid.UUID {
	t.Helper()

	rows, err := env.owner.Query(t.Context(), `SELECT item_id FROM outfit_items WHERE outfit_id = $1 ORDER BY position`, outfitID)
	require.NoError(t, err)
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	require.NoError(t, err)
	return ids
}

func countOutfits(t *testing.T, env wearStoreEnv, userID uuid.UUID) int {
	t.Helper()

	var n int
	require.NoError(t, env.owner.QueryRow(t.Context(), `SELECT count(*) FROM outfits WHERE user_id = $1`, userID).Scan(&n))
	return n
}

func pieces(ref service.EntryRef, itemIDs ...uuid.UUID) service.SetCalendarEntryPiecesInput {
	return service.SetCalendarEntryPiecesInput{Ref: ref, ItemIDs: itemIDs, Name: "Swapped pieces"}
}
