package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationTripOwnership(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	other := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	trips := service.NewTripService(store.NewTripStore(pool))
	depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	cap := 3
	settings := service.TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 3), Bag: service.TripBagCarryOn, ShoeCap: &cap, Prompt: "Dinner"}
	trip, err := trips.Create(ctx, owner, settings)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, trip.ID)
	sharedOutfit := createOutfitWith(t, ctx, db.New(pool), owner, "Shared")
	for _, tc := range []struct {
		name            string
		actor, supplied uuid.UUID
		shared          bool
	}{
		{name: "second account", actor: other, supplied: other},
		{name: "second account supplies owner's ID", actor: other, supplied: owner},
		{name: "no authenticated account", supplied: owner},
		{name: "valid share token with owner identity", actor: owner, supplied: owner, shared: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			access := t.Context()
			if tc.actor != uuid.Nil {
				access = authContext(access, tc.actor)
			}
			if tc.shared {
				_, err := store.NewShareStore(db.New(pool)).CreateShareLink(ctx, service.CreateShareLinkParams{UserID: owner, Token: "trip-share", OutfitID: &sharedOutfit.ID})
				require.NoError(t, err)
				access = shareContext(access, "trip-share")
				var visible int
				require.NoError(t, pool.QueryRow(access, `SELECT count(*) FROM trips WHERE id = $1`, trip.ID).Scan(&visible))
				require.Zero(t, visible, "the share role cannot read trips even without a store guard")
			}
			list, err := trips.List(access, tc.supplied)
			if tc.actor == tc.supplied && !tc.shared {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, service.ErrNotFound)
				_, err = trips.Create(access, tc.supplied, settings)
				require.ErrorIs(t, err, service.ErrNotFound)
			}
			require.Empty(t, list)
			_, err = trips.Get(access, tc.supplied, trip.ID)
			require.ErrorIs(t, err, service.ErrNotFound)
			_, err = trips.UpdateSettings(access, tc.supplied, trip.ID, trip.PlanVersion, settings, true)
			require.ErrorIs(t, err, service.ErrNotFound)
			require.ErrorIs(t, trips.Delete(access, tc.supplied, trip.ID), service.ErrNotFound)
		})
	}
	list, err := trips.List(ctx, owner)
	require.NoError(t, err)
	require.Equal(t, []service.Trip{trip}, list)
	reloaded, err := trips.Get(ctx, owner, trip.ID)
	require.NoError(t, err)
	require.Equal(t, settings, reloaded.Settings)
	require.Equal(t, trip, reloaded)
	require.NoError(t, trips.Delete(ctx, owner, trip.ID))
	_, err = trips.Get(ctx, owner, trip.ID)
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestIntegrationTripLocation(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	trips := store.NewTripStore(pool)
	depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	lisbon := &service.Location{Name: "Lisbon", Latitude: 38.72, Longitude: -9.14}
	base := service.TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 2), Bag: service.TripBagCarryOn}

	for _, tc := range []struct {
		name           string
		create, update *service.Location
	}{
		{name: "location round-trips", create: lisbon, update: lisbon},
		{name: "no location", create: nil, update: nil},
		{name: "update clears location", create: lisbon, update: nil},
		{name: "update adds location", create: nil, update: lisbon},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := base
			settings.Location = tc.create
			created, err := trips.CreateTrip(ctx, owner, settings)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, trips.DeleteTrip(context.WithoutCancel(ctx), owner, created.ID)) })
			assert.Equal(t, tc.create, created.Settings.Location)

			settings.Location = tc.update
			updated, err := trips.UpdateTripSettings(ctx, service.UpdateTripSettingsInput{
				Owner: owner, TripID: created.ID, ExpectedVersion: created.PlanVersion, Settings: settings,
			})
			require.NoError(t, err)
			assert.Equal(t, tc.update, updated.Settings.Location)

			got, err := trips.GetTrip(ctx, owner, created.ID)
			require.NoError(t, err)
			assert.Equal(t, tc.update, got.Settings.Location)
		})
	}
}

func TestIntegrationTripSettingsShrink(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	trips := service.NewTripService(store.NewTripStore(pool))
	depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	middle, end := depart.AddDate(0, 0, 1), depart.AddDate(0, 0, 2)
	settings := service.TripSettings{Destination: "Lisbon", Depart: depart, Return: end, Bag: service.TripBagCarryOn}
	trip, err := trips.Create(ctx, owner, settings)
	require.NoError(t, err)

	// Seed an empty look to model a look whose wardrobe pieces were deleted.
	items := gothreadstest.NewItemService(pool)
	removed := createItem(t, ctx, items, owner)
	kept := createItem(t, ctx, items, owner)
	extra := createItem(t, ctx, items, owner)
	outfit := createOutfitWith(t, ctx, db.New(pool), owner, "Arrival", extra.ID)
	for _, item := range []service.Item{removed, kept, extra} {
		_, err := pool.Exec(ctx, `INSERT INTO trip_items (trip_id, item_id, packed, extra) VALUES ($1, $2, true, $3)`, trip.ID, item.ID, item.ID == extra.ID)
		require.NoError(t, err)
	}
	for _, date := range []time.Time{depart, middle, end} {
		_, err := pool.Exec(ctx, `INSERT INTO trip_looks (trip_id, look_date, title) VALUES ($1, $2, $3)`, trip.ID, date, "Dinner")
		require.NoError(t, err)
	}
	for _, link := range []struct {
		date time.Time
		item uuid.UUID
	}{{depart, removed.ID}, {depart, kept.ID}, {depart, extra.ID}, {middle, kept.ID}} {
		_, err := pool.Exec(ctx, `INSERT INTO trip_look_items (trip_id, look_date, item_id) VALUES ($1, $2, $3)`, trip.ID, link.date, link.item)
		require.NoError(t, err)
	}
	before, err := trips.Get(ctx, owner, trip.ID)
	require.NoError(t, err)
	require.Len(t, before.Days, 2, "looks without live pieces are unplanned")
	require.Len(t, before.Pieces, 3)

	settings.Return = middle
	before, err = trips.UpdateSettings(ctx, owner, trip.ID, before.PlanVersion, settings, false)
	require.NoError(t, err, "dropping an empty look does not require consent")
	settings.Depart = middle
	_, err = trips.UpdateSettings(ctx, owner, trip.ID, before.PlanVersion-1, settings, true)
	require.ErrorIs(t, err, service.ErrTripConflict)
	_, err = trips.UpdateSettings(ctx, owner, trip.ID, before.PlanVersion, settings, false)
	require.ErrorIs(t, err, service.ErrTripWouldDropLooks)
	afterFailedUpdate, err := trips.Get(ctx, owner, trip.ID)
	require.NoError(t, err)
	require.Equal(t, before, afterFailedUpdate)

	seedCalendarDay(t, pool, owner, outfit.ID, calendarDay{day: depart, status: service.OutfitDayPlanned})
	updated, err := trips.UpdateSettings(ctx, owner, trip.ID, before.PlanVersion, settings, true)
	require.NoError(t, err)
	require.Equal(t, before.PlanVersion+1, updated.PlanVersion)
	require.Equal(t, settings, updated.Settings)
	require.Equal(t, []service.TripDay{{Date: middle, Title: "Dinner", ItemIDs: []uuid.UUID{kept.ID}, Proposed: true}}, updated.Days)
	var pieceCount int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM trip_items WHERE trip_id = $1`, trip.ID).Scan(&pieceCount))
	require.Equal(t, 2, pieceCount, "orphan must be deleted, not merely hidden")
	require.Len(t, updated.Pieces, 2)
	for _, piece := range updated.Pieces {
		require.Contains(t, []uuid.UUID{kept.ID, extra.ID}, piece.Item.ID)
		require.True(t, piece.Packed)
		require.Equal(t, piece.Item.ID == extra.ID, piece.Extra)
	}
	reloaded, err := trips.Get(ctx, owner, trip.ID)
	require.NoError(t, err)
	require.Equal(t, updated, reloaded)

	require.NoError(t, items.DeleteItem(ctx, kept.ID))
	reloaded, err = trips.Get(ctx, owner, trip.ID)
	require.NoError(t, err)
	require.Empty(t, reloaded.Days)
	require.Len(t, reloaded.Pieces, 1)
	require.Equal(t, extra.ID, reloaded.Pieces[0].Item.ID)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM trip_look_items WHERE trip_id = $1`, trip.ID).Scan(&pieceCount))
	require.Zero(t, pieceCount)
	require.NoError(t, trips.Delete(ctx, owner, trip.ID))
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM trip_items WHERE trip_id = $1) + (SELECT count(*) FROM trip_looks WHERE trip_id = $1)`, trip.ID).Scan(&pieceCount))
	require.Zero(t, pieceCount)
	var calendarOutfit uuid.UUID
	require.NoError(t, pool.QueryRow(ctx, `SELECT outfit_id FROM outfit_days WHERE worn_on = $1`, depart).Scan(&calendarOutfit))
	require.Equal(t, outfit.ID, calendarOutfit)
}

func TestIntegrationTripOverlapRejected(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	trips := service.NewTripService(store.NewTripStore(pool))
	day := func(n int) time.Time { return time.Date(2027, time.January, n, 0, 0, 0, 0, time.UTC) }
	settings := service.TripSettings{Destination: "Lisbon", Depart: day(7), Return: day(11), Bag: service.TripBagCarryOn}
	trip, err := trips.Create(ctx, owner, settings)
	require.NoError(t, err)

	for _, tc := range []struct {
		name        string
		depart, end int
	}{{"overlap", 10, 12}, {"touching", 11, 12}} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := settings
			candidate.Depart, candidate.Return = day(tc.depart), day(tc.end)
			_, err := trips.Create(ctx, owner, candidate)
			require.ErrorIs(t, err, service.ErrTripOverlap)
		})
	}
	settings.Depart, settings.Return = day(1), day(3)
	_, err = trips.UpdateSettings(ctx, owner, trip.ID, trip.PlanVersion, settings, false)
	require.NoError(t, err)
}

func TestIntegrationTripConfirm(t *testing.T) {
	for _, tc := range []struct {
		name                                        string
		match, draft, worn, stale, newest, override bool
		closest, emptyOverride, confirmed           bool
		wantErr                                     error
	}{
		{name: "exact match", match: true},
		{name: "newest creation breaks an unworn tie", match: true, newest: true},
		{name: "explicit outfit overrides a match", match: true, override: true},
		{name: "closest saved outfit overrides", closest: true},
		{name: "rejects an empty override outfit", emptyOverride: true, wantErr: service.ErrEmptyTripOutfit},
		{name: "rejects a day confirmed meanwhile", confirmed: true, wantErr: service.ErrTripDayConfirmed},
		{name: "ignores drafts", draft: true},
		{name: "creates from title"},
		{name: "today records wear", worn: true},
		{name: "stale is atomic", stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := gothreadstest.NewDB(t)
			owner := createUser(t, pool)
			ctx := authContext(t.Context(), owner)
			trips := service.NewTripService(store.NewTripStore(pool))
			item := createItem(t, ctx, gothreadstest.NewItemService(pool), owner)
			date := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
			trip, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: date, Return: date, Bag: service.TripBagCarryOn})
			require.NoError(t, err)
			look := []uuid.UUID{item.ID}
			if tc.closest {
				look = append(look, createItem(t, ctx, gothreadstest.NewItemService(pool), owner).ID)
				look = append(look, createItem(t, ctx, gothreadstest.NewItemService(pool), owner).ID)
			}
			trip, err = trips.SetLook(ctx, owner, trip.ID, trip.PlanVersion, date, "Dinner", look)
			require.NoError(t, err)
			var existing uuid.UUID
			if tc.match || tc.draft {
				outfit := createOutfitWith(t, ctx, db.New(pool), owner, "Existing", item.ID)
				existing = outfit.ID
				if tc.draft {
					_, err := pool.Exec(ctx, `UPDATE outfits SET is_draft = true WHERE id = $1`, existing)
					require.NoError(t, err)
				}
			}
			if tc.newest {
				_, err := pool.Exec(ctx, `UPDATE outfits SET created_at = '2020-01-01' WHERE id = $1`, existing)
				require.NoError(t, err)
				existing = createOutfitWith(t, ctx, db.New(pool), owner, "Newer", item.ID).ID
			}
			var chosen uuid.UUID
			if tc.override {
				other := createItem(t, ctx, gothreadstest.NewItemService(pool), owner)
				chosen = createOutfitWith(t, ctx, db.New(pool), owner, "Chosen", other.ID).ID
			}
			if tc.closest {
				createOutfitWith(t, ctx, db.New(pool), owner, "Close", look[:2]...)
			}
			if tc.emptyOverride {
				chosen = createOutfitWith(t, ctx, db.New(pool), owner, "Empty").ID
			}
			preview, err := trips.PreviewConfirm(ctx, owner, trip.ID)
			require.NoError(t, err)
			require.Len(t, preview, 1)
			if tc.closest {
				require.NotNil(t, preview[0].Closest)
				chosen = preview[0].Closest.ID
			}
			if tc.confirmed {
				other := createOutfitWith(t, ctx, db.New(pool), owner, "Calendar", item.ID)
				_, err := pool.Exec(ctx, `INSERT INTO outfit_days (user_id, worn_on, outfit_id, status) VALUES ($1, $2, $3, 'planned')`, owner, date, other.ID)
				require.NoError(t, err)
			}
			if tc.match {
				require.Equal(t, existing, preview[0].ReuseID)
			} else {
				require.Equal(t, uuid.Nil, preview[0].ReuseID)
			}
			today, version := date.AddDate(0, 0, -1), trip.PlanVersion
			if tc.worn {
				today = date
			}
			if tc.stale {
				version--
			}

			got, err := trips.ConfirmDays(ctx, service.ConfirmTripDaysInput{
				TripPlanEdit: service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: version},
				Today:        today, Days: []service.ConfirmTripDay{{Date: date, OutfitID: chosen}},
			})

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			if tc.stale {
				require.ErrorIs(t, err, service.ErrTripConflict)
				unchanged, err := trips.Get(ctx, owner, trip.ID)
				require.NoError(t, err)
				require.Equal(t, trip, unchanged)
				return
			}
			require.NoError(t, err)
			require.Len(t, got.Days, 1)
			day := got.Days[0]
			require.False(t, day.Proposed)
			if chosen != uuid.Nil {
				require.Equal(t, chosen, day.OutfitID)
			} else if tc.match {
				require.Equal(t, existing, day.OutfitID)
				require.Len(t, got.ReusedOutfits, 1)
				require.Equal(t, existing, got.ReusedOutfits[0].ID)
			} else {
				require.NotEqual(t, existing, day.OutfitID)
				require.Equal(t, "Dinner", day.Title)
			}
			var looks, wears int
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM trip_looks WHERE trip_id = $1`, trip.ID).Scan(&looks))
			require.Zero(t, looks)
			require.NoError(t, pool.QueryRow(ctx, `SELECT wears_since_wash FROM items WHERE id = $1`, item.ID).Scan(&wears))
			if tc.worn {
				require.Equal(t, service.OutfitDayWorn, day.Status)
				require.Equal(t, 1, wears)
			} else {
				require.Equal(t, service.OutfitDayPlanned, day.Status)
				require.Zero(t, wears)
			}
		})
	}
}

func TestIntegrationTripPreviewConfirm(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	for _, tc := range []struct {
		shared, total int
		wantMatch     bool
	}{
		{shared: 1, total: 4},
		{shared: 2, total: 4, wantMatch: true},
		{shared: 3, total: 4, wantMatch: true},
		{shared: 2, total: 5},
	} {
		shared := tc.shared
		t.Run(fmt.Sprintf("%d of %d", tc.shared, tc.total), func(t *testing.T) {
			owner := createUser(t, pool)
			ctx := authContext(t.Context(), owner)
			items := gothreadstest.NewItemService(pool)
			ids := make([]uuid.UUID, tc.total)
			for i := range ids {
				ids[i] = createItem(t, ctx, items, owner).ID
			}
			outfit := createOutfitWith(t, ctx, db.New(pool), owner, "Close", ids[:shared]...)
			trips := service.NewTripService(store.NewTripStore(pool))
			date := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
			trip, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: date, Return: date, Bag: service.TripBagCarryOn})
			require.NoError(t, err)
			_, err = trips.SetLook(ctx, owner, trip.ID, trip.PlanVersion, date, "Dinner", ids)
			require.NoError(t, err)

			preview, err := trips.PreviewConfirm(ctx, owner, trip.ID)

			require.NoError(t, err)
			require.Len(t, preview, 1)
			require.Equal(t, uuid.Nil, preview[0].ReuseID)
			if !tc.wantMatch {
				require.Nil(t, preview[0].Closest)
			} else {
				require.Equal(t, &service.OutfitMatch{ID: outfit.ID, Name: "Close", Shared: shared, Total: tc.total}, preview[0].Closest)
			}
		})
	}
}

func TestIntegrationTripDayActions(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	for _, tc := range []struct {
		name       string
		worn, swap bool
	}{
		{name: "planned"}, {name: "worn", worn: true}, {name: "swap with proposal", swap: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := createUser(t, pool)
			ctx := authContext(t.Context(), owner)
			trips := service.NewTripService(store.NewTripStore(pool))
			items := gothreadstest.NewItemService(pool)
			item, spare := createItem(t, ctx, items, owner), createItem(t, ctx, items, owner)
			outfit := createOutfitWith(t, ctx, db.New(pool), owner, "Dinner", item.ID)
			first := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
			last, today := first.AddDate(0, 0, 1), first.AddDate(0, 0, -1)
			if tc.worn {
				today = first
			}
			empty := last.AddDate(0, 0, 1)
			trip, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: first, Return: empty, Bag: service.TripBagCarryOn})
			require.NoError(t, err)
			edit := func() service.TripPlanEdit {
				return service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: trip.PlanVersion}
			}
			if tc.swap {
				trip, err = trips.SetLook(ctx, owner, trip.ID, trip.PlanVersion, last, "Walk", []uuid.UUID{spare.ID})
				require.NoError(t, err)
			}

			trip, err = trips.SetLookFromOutfit(ctx, service.SetTripOutfitInput{TripPlanEdit: edit(), Day: first, Today: today, OutfitID: outfit.ID})
			require.NoError(t, err)
			require.Equal(t, outfit.ID, trip.Days[0].OutfitID)
			require.Equal(t, service.OutfitDayStatusForDate(first, today), trip.Days[0].Status)
			_, err = trips.SetLook(ctx, owner, trip.ID, trip.PlanVersion, first, "Loose", []uuid.UUID{spare.ID})
			require.ErrorIs(t, err, service.ErrTripDayConfirmed)

			if tc.swap {
				for _, replace := range []bool{false, true} {
					trip, err = store.NewTripStore(pool).ApplyTripDraft(ctx, service.ApplyTripDraftInput{
						TripPlanEdit: edit(), Plan: trip.DraftPlan(), ReplaceOccupied: replace,
						Days: []service.TripDay{{Date: first, Title: "AI", ItemIDs: []uuid.UUID{spare.ID}}, {Date: last, Title: "AI", ItemIDs: []uuid.UUID{spare.ID}}, {Date: empty, Title: "AI", ItemIDs: []uuid.UUID{spare.ID}}},
					})
					require.NoError(t, err)
					require.Len(t, trip.Days, 3)
					require.Equal(t, outfit.ID, trip.Days[0].OutfitID)
					if !replace {
						require.Equal(t, "Walk", trip.Days[1].Title)
					} else {
						require.Equal(t, "AI", trip.Days[1].Title)
					}
					require.True(t, trip.Days[2].Proposed)
				}
			}
			wear := store.NewWearStore(pool)
			_, err = wear.SetCalendarEntryPieces(ctx, pieces(service.EntryRef{Day: first}, []uuid.UUID{spare.ID}...))
			require.NoError(t, err)
			require.NoError(t, wear.SetOutfitDayPhoto(ctx, first, "calendar-photo"))
			trip, err = trips.MoveLook(ctx, service.MoveTripLookInput{TripPlanEdit: edit(), From: first, To: last, Today: today})
			require.NoError(t, err)
			if tc.swap {
				require.True(t, trip.Days[0].Proposed)
				require.Equal(t, first, trip.Days[0].Date)
			}
			moved := trip.Days[0]
			if tc.swap {
				moved = trip.Days[1]
			}
			require.Equal(t, last, moved.Date)
			require.Equal(t, []uuid.UUID{spare.ID}, moved.ItemIDs)
			require.Equal(t, service.OutfitDayPlanned, moved.Status)
			var photo string
			require.NoError(t, pool.QueryRow(ctx, `SELECT photo_url FROM outfit_days WHERE worn_on = $1`, last).Scan(&photo))
			require.Equal(t, "calendar-photo", photo)
			var wears int
			require.NoError(t, pool.QueryRow(ctx, `SELECT wears_since_wash FROM items WHERE id = $1`, spare.ID).Scan(&wears))
			require.Zero(t, wears)

			trip, err = trips.ClearTripDay(ctx, service.ClearTripDayInput{TripPlanEdit: edit(), Day: last})
			require.NoError(t, err)
			for _, day := range trip.Days {
				require.True(t, day.Proposed)
			}
			_, err = db.New(pool).GetOutfit(ctx, outfit.ID)
			require.NoError(t, err)
		})
	}
}

func TestIntegrationTripLooksAndPacking(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	other := createUser(t, pool)
	ctx, otherCtx := authContext(t.Context(), owner), authContext(t.Context(), other)
	items := gothreadstest.NewItemService(pool)
	outfits := db.New(pool)
	trips := service.NewTripService(store.NewTripStore(pool))
	shoe, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Trainers", Category: "Shoes"})
	require.NoError(t, err)
	top := createItem(t, ctx, items, owner)
	foreign := createItem(t, otherCtx, items, other)
	source := createOutfitWith(t, ctx, outfits, owner, "Dinner", shoe.ID, top.ID)
	foreignOutfit := createOutfitWith(t, otherCtx, outfits, other, "Private", foreign.ID)
	mixedOutfit := createOutfitWith(t, ctx, outfits, owner, "Mixed", shoe.ID)
	_, err = pool.Exec(t.Context(), `INSERT INTO outfit_items (outfit_id, item_id, position) VALUES ($1, $2, 1)`, mixedOutfit.ID, foreign.ID)
	require.NoError(t, err)
	depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	middle, end := depart.AddDate(0, 0, 1), depart.AddDate(0, 0, 2)
	settings := service.TripSettings{Destination: "Lisbon", Depart: depart, Return: end, Bag: service.TripBagCarryOn}
	trip, err := trips.Create(ctx, owner, settings)
	require.NoError(t, err)
	id := trip.ID
	plan := func(updated service.Trip, err error) {
		t.Helper()
		require.NoError(t, err)
		require.Equal(t, trip.PlanVersion+1, updated.PlanVersion)
		trip = updated
	}
	piece := func(itemID uuid.UUID) service.TripPiece {
		t.Helper()
		for _, p := range trip.Pieces {
			if p.Item.ID == itemID {
				return p
			}
		}
		t.Fatalf("no piece for %s", itemID)
		return service.TripPiece{}
	}
	packing := func(itemID uuid.UUID, worn, packed bool) {
		t.Helper()
		updated, err := trips.SetPacking(ctx, owner, id, itemID, worn, packed)
		require.NoError(t, err)
		require.Equal(t, trip.PlanVersion, updated.PlanVersion)
		trip = updated
		require.Equal(t, worn, piece(itemID).Worn)
		require.Equal(t, packed && !worn, piece(itemID).Packed)
	}

	edit := func() service.TripPlanEdit {
		return service.TripPlanEdit{Owner: owner, TripID: id, ExpectedVersion: trip.PlanVersion}
	}
	today := depart.AddDate(0, 0, -1)
	pick := func(day time.Time, outfit uuid.UUID) (service.Trip, error) {
		return trips.SetLookFromOutfit(ctx, service.SetTripOutfitInput{TripPlanEdit: edit(), Day: day, Today: today, OutfitID: outfit})
	}
	move := func(from, to time.Time) (service.Trip, error) {
		return trips.MoveLook(ctx, service.MoveTripLookInput{TripPlanEdit: edit(), From: from, To: to, Today: today})
	}
	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, depart, "Dinner", []uuid.UUID{shoe.ID, top.ID}))
	require.Len(t, trip.Days, 1)
	require.Equal(t, "Dinner", trip.Days[0].Title)
	require.ElementsMatch(t, []uuid.UUID{shoe.ID, top.ID}, trip.Days[0].ItemIDs)
	packing(shoe.ID, false, true)
	localDepart := time.Date(2027, time.June, 12, 23, 0, 0, 0, time.FixedZone("west", -7*60*60))
	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, localDepart, "Walk", []uuid.UUID{shoe.ID, shoe.ID}))
	require.Equal(t, []service.TripDay{{Date: depart, Title: "Walk", ItemIDs: []uuid.UUID{shoe.ID}, Proposed: true}}, trip.Days)
	require.Len(t, trip.Pieces, 1)
	require.True(t, piece(shoe.ID).Packed, "replacing a look must not reset a retained piece")
	original, err := outfits.GetOutfit(ctx, source.ID)
	require.NoError(t, err)
	originalItems, err := outfits.GetOutfitItems(ctx, source.ID)
	require.NoError(t, err)
	require.Equal(t, "Dinner", original.Name)
	require.Len(t, originalItems, 2)
	require.ElementsMatch(t, []uuid.UUID{shoe.ID, top.ID}, []uuid.UUID{originalItems[0].Item.ID, originalItems[1].Item.ID})

	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, middle, "Lunch", []uuid.UUID{top.ID}))
	plan(move(depart, middle))
	require.Equal(t, []service.TripDay{
		{Date: depart, Title: "Lunch", ItemIDs: []uuid.UUID{top.ID}, Proposed: true},
		{Date: middle, Title: "Walk", ItemIDs: []uuid.UUID{shoe.ID}, Proposed: true},
	}, trip.Days)
	require.True(t, piece(shoe.ID).Packed, "swapping both occupied dates must preserve packing")

	t.Run("copying an empty outfit preserves the saved look", func(t *testing.T) {
		empty := createOutfitWith(t, ctx, outfits, owner, "Empty")
		_, err := pick(middle, empty.ID)
		assert.ErrorIs(t, err, service.ErrEmptyTripOutfit, "an empty saved outfit is not a request to clear the look")
		saved, err := trips.Get(ctx, owner, id)
		require.NoError(t, err)
		require.Equal(t, trip, saved, "the look, packing tick, and version must all survive")
	})

	for _, table := range []string{"trip_looks", "trip_items", "trip_look_items"} {
		var owned, visible int
		query := `SELECT count(*) FROM ` + table + ` WHERE trip_id = $1`
		require.NoError(t, pool.QueryRow(ctx, query, id).Scan(&owned))
		require.Positive(t, owned)
		require.NoError(t, pool.QueryRow(otherCtx, query, id).Scan(&visible))
		require.Zero(t, visible, table)
	}
	for _, tc := range []struct {
		name string
		call func() (service.Trip, error)
		want error
	}{
		{"foreign item", func() (service.Trip, error) {
			return trips.SetLook(ctx, owner, id, trip.PlanVersion, depart, "Wrong", []uuid.UUID{shoe.ID, foreign.ID})
		}, service.ErrNotFound},
		{"foreign outfit", func() (service.Trip, error) {
			return pick(depart, foreignOutfit.ID)
		}, service.ErrNotFound},
		{"owned outfit contains a foreign item", func() (service.Trip, error) {
			return pick(depart, mixedOutfit.ID)
		}, service.ErrNotFound},
		{"foreign extra", func() (service.Trip, error) {
			return trips.SetExtra(ctx, owner, id, trip.PlanVersion, foreign.ID, true)
		}, service.ErrNotFound},
		{"packing another owner's trip", func() (service.Trip, error) {
			return trips.SetPacking(otherCtx, owner, id, shoe.ID, true, false)
		}, service.ErrNotFound},
		{"stale plan version", func() (service.Trip, error) {
			return trips.SetLook(ctx, owner, id, trip.PlanVersion-1, depart, "Wrong", nil)
		}, service.ErrTripConflict},
		{"date outside trip", func() (service.Trip, error) {
			return move(depart, end.AddDate(0, 0, 1))
		}, service.ErrInvalidTripDay},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.call()
			require.ErrorIs(t, err, tc.want)
			reloaded, err := trips.Get(ctx, owner, id)
			require.NoError(t, err)
			require.Equal(t, trip, reloaded)
		})
	}

	plan(move(middle, end))
	require.Equal(t, end, trip.Days[1].Date)
	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, middle, "Walk again", []uuid.UUID{shoe.ID}))
	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, end, "", nil))
	require.True(t, piece(shoe.ID).Packed, "another look still uses the piece")
	plan(trips.SetExtra(ctx, owner, id, trip.PlanVersion, shoe.ID, true))
	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, middle, "", nil))
	require.True(t, piece(shoe.ID).Extra)
	require.True(t, piece(shoe.ID).Packed, "an extra remains when its last look is cleared")
	plan(trips.SetExtra(ctx, owner, id, trip.PlanVersion, shoe.ID, false))
	require.Len(t, trip.Pieces, 1)
	plan(trips.SetExtra(ctx, owner, id, trip.PlanVersion, shoe.ID, true))
	require.True(t, piece(shoe.ID).Extra, "a wardrobe item can be added without a look")
	require.False(t, piece(shoe.ID).Packed)
	packing(shoe.ID, false, true)
	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, end, "Walk", []uuid.UUID{shoe.ID}))
	plan(trips.SetExtra(ctx, owner, id, trip.PlanVersion, shoe.ID, false))
	require.True(t, piece(shoe.ID).Packed, "removing the extra flag preserves a planned item")
	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, end, "", nil))
	require.Len(t, trip.Pieces, 1)
	_, err = trips.SetPacking(ctx, owner, id, shoe.ID, false, true)
	require.ErrorIs(t, err, service.ErrNotFound, "an owned wardrobe item outside the plan cannot be marked")
	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, end, "Walk", []uuid.UUID{shoe.ID}))
	require.False(t, piece(shoe.ID).Packed, "re-adding after clearing the last look starts with no tick")
	packing(shoe.ID, false, true)
	packing(shoe.ID, true, true)
	packing(top.ID, false, true)

	_, err = items.UpdateItem(ctx, shoe.ID, service.UpdateItemInput{Name: "Reclassified", Category: "Accessories"})
	require.NoError(t, err)
	reloaded, err := trips.Get(ctx, owner, id)
	require.NoError(t, err)
	require.Equal(t, trip.PlanVersion, reloaded.PlanVersion)
	trip = reloaded
	require.Equal(t, "Reclassified", piece(shoe.ID).Item.Name)
	require.Zero(t, service.BuildPacking(trip).Shoes)
	require.NoError(t, items.DeleteItem(ctx, top.ID))
	_, err = trips.SetPacking(ctx, owner, id, top.ID, false, true)
	require.ErrorIs(t, err, service.ErrNotFound)
	var stale int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM trip_items WHERE trip_id = $1 AND item_id = $2`, id, top.ID).Scan(&stale))
	require.Zero(t, stale)

	orphan := createItem(t, ctx, items, owner)
	_, err = pool.Exec(ctx, `INSERT INTO trip_items (trip_id, item_id) VALUES ($1, $2)`, id, orphan.ID)
	require.NoError(t, err)
	_, err = trips.SetPacking(ctx, owner, id, orphan.ID, false, true)
	require.ErrorIs(t, err, service.ErrNotFound, "a piece row alone does not make an item packable")

	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, middle, "Keep", []uuid.UUID{shoe.ID}))
	settings.Return = middle
	_, err = trips.UpdateSettings(ctx, owner, id, trip.PlanVersion, settings, false)
	require.ErrorIs(t, err, service.ErrTripWouldDropLooks)
	reloaded, err = trips.Get(ctx, owner, id)
	require.NoError(t, err)
	require.Equal(t, trip, reloaded)
	plan(trips.UpdateSettings(ctx, owner, id, trip.PlanVersion, settings, true))
	require.Equal(t, []service.TripDay{{Date: middle, Title: "Keep", ItemIDs: []uuid.UUID{shoe.ID}, Proposed: true}}, trip.Days)
	require.Len(t, trip.Pieces, 1)
	require.True(t, piece(shoe.ID).Worn)
}

func TestIntegrationTripBatchActions(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	items := gothreadstest.NewItemService(pool)
	outfits := db.New(pool)
	trips := service.NewTripService(store.NewTripStore(pool))
	tee, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Tee", Category: "Tops"})
	require.NoError(t, err)
	chinos, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Chinos", Category: "Bottoms"})
	require.NoError(t, err)
	boots, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Boots", Category: "Shoes"})
	require.NoError(t, err)
	dinnerItems := []uuid.UUID{tee.ID, chinos.ID}
	dinner := createOutfitWith(t, ctx, outfits, owner, "Dinner", dinnerItems...)
	empty := createOutfitWith(t, ctx, outfits, owner, "Empty")
	depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	middle, end := depart.AddDate(0, 0, 1), depart.AddDate(0, 0, 2)
	outside := depart.AddDate(0, 0, 8)
	localDepart := time.Date(2027, time.June, 12, 23, 0, 0, 0, time.FixedZone("west", -7*60*60))
	localMiddle := localDepart.AddDate(0, 0, 1)
	settings := service.TripSettings{Destination: "Lisbon", Depart: depart, Return: end, Bag: service.TripBagCarryOn}
	newTrip := func(t *testing.T) service.TripPlanEdit {
		t.Helper()
		trip, err := trips.Create(ctx, owner, settings)
		require.NoError(t, err)
		t.Cleanup(func() {
			cleanup := context.WithoutCancel(ctx)
			require.NoError(t, trips.Delete(cleanup, owner, trip.ID))
			_, err := pool.Exec(cleanup, `DELETE FROM outfit_days WHERE user_id = $1 AND worn_on BETWEEN $2 AND $3`, owner, depart, end)
			require.NoError(t, err)
		})
		return service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: trip.PlanVersion}
	}
	setBootsLook := func(t *testing.T, edit *service.TripPlanEdit, day time.Time) {
		t.Helper()
		trip, err := trips.SetLook(ctx, owner, edit.TripID, edit.ExpectedVersion, day, "Walk", []uuid.UUID{boots.ID})
		require.NoError(t, err)
		edit.ExpectedVersion = trip.PlanVersion
	}
	seedCalendar := func(t *testing.T, day time.Time, status string, swapped ...uuid.UUID) {
		t.Helper()
		outfitID := dinner.ID
		if len(swapped) > 0 {
			outfitID = swappedOutfit(t, pool, ctx, swapOf{owner: owner, base: dinner.ID, itemIDs: swapped})
		}
		_, err := pool.Exec(ctx, `INSERT INTO outfit_days (user_id, worn_on, outfit_id, status) VALUES ($1, $2, $3, $4)`, owner, day, outfitID, status)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := pool.Exec(ctx, `DELETE FROM outfit_days WHERE user_id = $1 AND worn_on = $2`, owner, day)
			require.NoError(t, err)
		})
	}
	assertLooks := func(t *testing.T, trip service.Trip, want []service.TripDay) {
		t.Helper()
		require.Len(t, trip.Days, len(want))
		for i, day := range want {
			require.Equal(t, day.Date, trip.Days[i].Date)
			require.Equal(t, day.Title, trip.Days[i].Title)
			require.ElementsMatch(t, day.ItemIDs, trip.Days[i].ItemIDs)
		}
	}
	walk := service.TripDay{Date: middle, Title: "Walk", ItemIDs: []uuid.UUID{boots.ID}}
	firstDinner := service.TripDay{Date: depart, Title: "Dinner", ItemIDs: dinnerItems}
	middleDinner := service.TripDay{Date: middle, Title: "Dinner", ItemIDs: dinnerItems}
	lastDinner := service.TripDay{Date: end, Title: "Dinner", ItemIDs: dinnerItems}

	for _, tc := range []struct {
		name         string
		ids          []uuid.UUID
		packed       bool
		wornAlready  bool
		wantPacked   bool
		wantPieceIDs []uuid.UUID
	}{
		{name: "bag add marks packed", ids: []uuid.UUID{tee.ID, boots.ID}, packed: true, wantPacked: true, wantPieceIDs: []uuid.UUID{tee.ID, boots.ID}},
		{name: "bag add dedupes items", ids: []uuid.UUID{tee.ID, tee.ID}, packed: true, wantPacked: true, wantPieceIDs: []uuid.UUID{tee.ID}},
		{name: "bag add keeps worn items worn", ids: []uuid.UUID{boots.ID}, packed: true, wornAlready: true, wantPieceIDs: []uuid.UUID{boots.ID}},
		{name: "extra add unpacked", ids: []uuid.UUID{tee.ID}, wantPieceIDs: []uuid.UUID{tee.ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edit := newTrip(t)
			if tc.wornAlready {
				trip, err := trips.SetExtra(ctx, owner, edit.TripID, edit.ExpectedVersion, boots.ID, true)
				require.NoError(t, err)
				edit.ExpectedVersion = trip.PlanVersion
				_, err = trips.SetPacking(ctx, owner, edit.TripID, boots.ID, true, false)
				require.NoError(t, err)
			}
			trip, err := trips.AddTripExtras(ctx, service.AddTripExtrasInput{TripPlanEdit: edit, ItemIDs: tc.ids, Packed: tc.packed})
			require.NoError(t, err)
			require.Equal(t, edit.ExpectedVersion+1, trip.PlanVersion)
			var ids []uuid.UUID
			for _, piece := range trip.Pieces {
				ids = append(ids, piece.Item.ID)
				require.True(t, piece.Extra)
				require.Equal(t, tc.wantPacked, piece.Packed)
				require.Equal(t, tc.wornAlready, piece.Worn)
			}
			require.ElementsMatch(t, tc.wantPieceIDs, ids)
		})
	}

	for _, tc := range []struct {
		name       string
		outfitID   uuid.UUID
		days       []time.Time
		presetLook bool
		want       service.TripBatchResult
		looks      []service.TripDay
		err        error
	}{
		{name: "copy skips occupied days", days: []time.Time{depart, middle, end}, presetLook: true, want: service.TripBatchResult{Added: 2, Skipped: 1}, looks: []service.TripDay{firstDinner, walk, lastDinner}},
		{name: "copy leaves other occupied days unchanged", days: []time.Time{end}, presetLook: true, want: service.TripBatchResult{Added: 1}, looks: []service.TripDay{walk, lastDinner}},
		{name: "copy dedupes days", days: []time.Time{depart, depart}, want: service.TripBatchResult{Added: 1}, looks: []service.TripDay{firstDinner}},
		{name: "copy normalizes local days", days: []time.Time{depart, localDepart, localMiddle}, want: service.TripBatchResult{Added: 2}, looks: []service.TripDay{firstDinner, middleDinner}},
		{name: "copy rejects out-of-range day", days: []time.Time{outside}, err: service.ErrInvalidTripDay},
		{name: "copy validates every day", days: []time.Time{depart, outside}, err: service.ErrInvalidTripDay},
		{name: "copy rejects no days", err: service.ErrInvalidTripDay},
		{name: "copy empty outfit", outfitID: empty.ID, days: []time.Time{middle}, err: service.ErrEmptyTripOutfit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			edit := newTrip(t)
			if tc.presetLook {
				setBootsLook(t, &edit, middle)
			}
			outfitID := tc.outfitID
			if outfitID == uuid.Nil {
				outfitID = dinner.ID
			}
			before, err := trips.Get(ctx, owner, edit.TripID)
			require.NoError(t, err)
			trip, result, err := trips.CopyOutfitToDays(ctx, service.CopyOutfitToDaysInput{
				TripPlanEdit: edit, OutfitID: outfitID, Days: tc.days, Today: depart.AddDate(0, 0, -1),
			})
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				after, err := trips.Get(ctx, owner, edit.TripID)
				require.NoError(t, err)
				require.Equal(t, before, after)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, result)
			require.Equal(t, edit.ExpectedVersion+1, trip.PlanVersion)
			assertLooks(t, trip, tc.looks)
		})
	}

	t.Run("copy keeps the confirmed day but omits archived items", func(t *testing.T) {
		edit := newTrip(t)
		outfit := createOutfitWith(t, ctx, outfits, owner, "Boots only", boots.ID)
		_, err := pool.Exec(ctx, `UPDATE items SET archived_at = now(), left_on = CURRENT_DATE WHERE id = $1`, boots.ID)
		require.NoError(t, err)
		t.Cleanup(func() {
			_, err := pool.Exec(ctx, `UPDATE items SET archived_at = NULL, left_on = NULL WHERE id = $1`, boots.ID)
			require.NoError(t, err)
		})
		trip, result, err := trips.CopyOutfitToDays(ctx, service.CopyOutfitToDaysInput{TripPlanEdit: edit, OutfitID: outfit.ID, Days: []time.Time{depart}, Today: depart.AddDate(0, 0, -1)})
		require.NoError(t, err)
		require.Equal(t, service.TripBatchResult{Added: 1}, result)
		assertLooks(t, trip, []service.TripDay{{Date: depart, Title: "Boots only"}})
	})

	actions := []struct {
		name string
		run  func(context.Context, service.TripPlanEdit) error
	}{
		{"add extras", func(ctx context.Context, edit service.TripPlanEdit) error {
			_, err := trips.AddTripExtras(ctx, service.AddTripExtrasInput{TripPlanEdit: edit, ItemIDs: []uuid.UUID{tee.ID}, Packed: true})
			return err
		}},
		{"copy outfit", func(ctx context.Context, edit service.TripPlanEdit) error {
			_, _, err := trips.CopyOutfitToDays(ctx, service.CopyOutfitToDaysInput{TripPlanEdit: edit, OutfitID: dinner.ID, Days: []time.Time{depart, end}})
			return err
		}},
	}
	for _, tc := range []struct {
		name    string
		foreign bool
		wantErr error
	}{
		{name: "stale version writes nothing", wantErr: service.ErrTripConflict},
		{name: "other user", foreign: true, wantErr: service.ErrNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			seedCalendar(t, depart, "worn")
			edit := newTrip(t)
			setBootsLook(t, &edit, middle)
			before, err := trips.Get(ctx, owner, edit.TripID)
			require.NoError(t, err)
			actorCtx := ctx
			if tc.foreign {
				edit.Owner = createUser(t, pool)
				actorCtx = authContext(t.Context(), edit.Owner)
			} else {
				edit.ExpectedVersion--
			}
			for _, action := range actions {
				t.Run(action.name, func(t *testing.T) {
					require.ErrorIs(t, action.run(actorCtx, edit), tc.wantErr)
					after, err := trips.Get(ctx, owner, edit.TripID)
					require.NoError(t, err)
					require.Equal(t, before, after)
				})
			}
		})
	}
}

func TestIntegrationTripLookMutationDuringWardrobeDelete(t *testing.T) {
	for _, name := range []string{"clear", "shrink", "move", "fill-empty draft"} {
		t.Run(name, func(t *testing.T) {
			pool := gothreadstest.NewDB(t)
			owner := createUser(t, pool)
			ctx := authContext(t.Context(), owner)
			items := gothreadstest.NewItemService(pool)
			item := createItem(t, ctx, items, owner)
			tripStore := store.NewTripStore(pool)
			trips := service.NewTripService(tripStore)
			depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
			end := depart.AddDate(0, 0, 1)
			settings := service.TripSettings{Destination: "Lisbon", Depart: depart, Return: end, Bag: service.TripBagCarryOn}
			trip, err := trips.Create(ctx, owner, settings)
			require.NoError(t, err)
			trip, err = trips.SetLook(ctx, owner, trip.ID, trip.PlanVersion, end, "Dinner", []uuid.UUID{item.ID})
			require.NoError(t, err)
			if name == "move" {
				trip, err = trips.SetLook(ctx, owner, trip.ID, trip.PlanVersion, depart, "Lunch", []uuid.UUID{item.ID})
				require.NoError(t, err)
			}

			var draft service.ApplyTripDraftInput
			if name == "fill-empty draft" {
				candidate := createItem(t, ctx, items, owner)
				draft = service.ApplyTripDraftInput{
					TripPlanEdit: service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: trip.PlanVersion},
					Plan:         trip.DraftPlan(),
					Days: []service.TripDay{
						{Date: depart, ItemIDs: []uuid.UUID{candidate.ID}},
						{Date: end, ItemIDs: []uuid.UUID{candidate.ID}},
					},
				}
			}
			raceCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			deletion, err := pool.Begin(raceCtx)
			require.NoError(t, err)
			defer func() { _ = deletion.Rollback(ctx) }()
			// Pause the delete after the wardrobe and canonical rows are locked, before cascading to look links.
			_, err = deletion.Exec(raceCtx, `SELECT id FROM items WHERE id = $1 FOR UPDATE`, item.ID)
			require.NoError(t, err)
			_, err = deletion.Exec(raceCtx, `SELECT item_id FROM trip_items WHERE trip_id = $1 AND item_id = $2 FOR UPDATE`, trip.ID, item.ID)
			require.NoError(t, err)
			pid := deletion.Conn().PgConn().PID()

			result := make(chan error, 1)
			go func() {
				var err error
				switch name {
				case "clear":
					_, err = trips.SetLook(raceCtx, owner, trip.ID, trip.PlanVersion, end, "", nil)
				case "shrink":
					shorter := settings
					shorter.Return = depart
					_, err = trips.UpdateSettings(raceCtx, owner, trip.ID, trip.PlanVersion, shorter, true)
				case "move":
					_, err = trips.MoveLook(raceCtx, service.MoveTripLookInput{TripPlanEdit: service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: trip.PlanVersion}, From: end, To: depart, Today: depart})
				case "fill-empty draft":
					_, err = tripStore.ApplyTripDraft(raceCtx, draft)
				}
				result <- err
			}()
			require.EventuallyWithT(t, func(c *assert.CollectT) {
				var blocked bool
				err := pool.QueryRow(t.Context(), `SELECT EXISTS (
					SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))
				)`, pid).Scan(&blocked)
				require.NoError(c, err)
				require.True(c, blocked, "trip mutation must be waiting on the delete transaction")
			}, 5*time.Second, 10*time.Millisecond)

			deleteErr := db.New(deletion).DeleteItem(raceCtx, item.ID)
			if deleteErr == nil {
				deleteErr = deletion.Commit(raceCtx)
			} else {
				require.NoError(t, deletion.Rollback(ctx))
			}
			editErr := <-result
			require.NoError(t, deleteErr, "concurrent trip mutation returned %v", editErr)
			require.ErrorIs(t, editErr, service.ErrTripConflict)
			after, err := trips.Get(ctx, owner, trip.ID)
			require.NoError(t, err)
			require.Equal(t, trip.PlanVersion, after.PlanVersion)
			require.Empty(t, after.Days)
			require.Empty(t, after.Pieces)
		})
	}
}

func TestIntegrationTripWritesWaitForAccountDeletionBeforeLockingTrip(t *testing.T) {
	for _, name := range []string{"clear look", "shrink dates", "delete trip"} {
		t.Run(name, func(t *testing.T) {
			pool := gothreadstest.NewDB(t)
			owner := createUser(t, pool)
			ctx := authContext(t.Context(), owner)
			item := createItem(t, ctx, gothreadstest.NewItemService(pool), owner)
			trips := service.NewTripService(store.NewTripStore(pool))
			depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
			end := depart.AddDate(0, 0, 1)
			settings := service.TripSettings{Destination: "Lisbon", Depart: depart, Return: end, Bag: service.TripBagCarryOn}
			trip, err := trips.Create(ctx, owner, settings)
			require.NoError(t, err)
			trip, err = trips.SetLook(ctx, owner, trip.ID, trip.PlanVersion, end, "Dinner", []uuid.UUID{item.ID})
			require.NoError(t, err)

			raceCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			deletion, err := pool.Begin(raceCtx)
			defer cancel()
			require.NoError(t, err)
			defer func() { _ = deletion.Rollback(ctx) }()
			// Simulate the cascade in progress: the owner, wardrobe, and canonical piece are locked, but not the trip.
			var email string
			require.NoError(t, deletion.QueryRow(raceCtx, `SELECT email FROM users WHERE id = $1 FOR UPDATE`, owner).Scan(&email))
			_, err = deletion.Exec(raceCtx, `SELECT id FROM items WHERE id = $1 FOR UPDATE`, item.ID)
			require.NoError(t, err)
			_, err = deletion.Exec(raceCtx, `SELECT item_id FROM trip_items WHERE trip_id = $1 AND item_id = $2 FOR UPDATE`, trip.ID, item.ID)
			require.NoError(t, err)
			pid := deletion.Conn().PgConn().PID()
			result := make(chan error, 1)
			go func() {
				var err error
				switch name {
				case "clear look":
					_, err = trips.SetLook(raceCtx, owner, trip.ID, trip.PlanVersion, end, "", nil)
				case "shrink dates":
					shorter := settings
					shorter.Return = depart
					_, err = trips.UpdateSettings(raceCtx, owner, trip.ID, trip.PlanVersion, shorter, true)
				case "delete trip":
					err = trips.Delete(raceCtx, owner, trip.ID)
				}
				result <- err
			}()
			require.EventuallyWithT(t, func(c *assert.CollectT) {
				var blocked bool
				err := pool.QueryRow(t.Context(), `SELECT EXISTS (
					SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))
				)`, pid).Scan(&blocked)
				require.NoError(c, err)
				require.True(c, blocked, "trip write must be waiting on the account delete transaction")
			}, 5*time.Second, 10*time.Millisecond)

			var id uuid.UUID
			err = deletion.QueryRow(raceCtx, `SELECT id FROM trips WHERE id = $1 FOR UPDATE NOWAIT`, trip.ID).Scan(&id)
			require.NoError(t, err, "trip write locked the trip before the owner")
			deleted, err := db.New(deletion).DeleteCurrentUser(raceCtx, email)
			require.NoError(t, err)
			require.Equal(t, owner, deleted)
			require.NoError(t, deletion.Commit(raceCtx))
			if name == "delete trip" {
				require.ErrorIs(t, <-result, service.ErrNotFound)
			} else {
				require.ErrorIs(t, <-result, service.ErrTripConflict)
			}
			_, err = trips.Get(ctx, owner, trip.ID)
			require.ErrorIs(t, err, service.ErrNotFound)
		})
	}
}

func TestIntegrationTripChildConstraints(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	other := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	items := gothreadstest.NewItemService(pool)
	piece := createItem(t, ctx, items, owner)
	foreignPiece := createItem(t, authContext(t.Context(), other), items, other)
	trips := service.NewTripService(store.NewTripStore(pool))
	date := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	settings := service.TripSettings{Destination: "Lisbon", Depart: date, Return: date, Bag: service.TripBagPersonalItem}
	tripWithLook, err := trips.Create(ctx, owner, settings)
	require.NoError(t, err)
	settings.Depart, settings.Return = date.AddDate(0, 0, 1), date.AddDate(0, 0, 1)
	tripWithPiece, err := trips.Create(ctx, owner, settings)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO trip_looks (trip_id, look_date) VALUES ($1, $2)`, tripWithLook.ID, date)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO trip_items (trip_id, item_id) VALUES ($1, $2)`, tripWithPiece.ID, piece.ID)
	require.NoError(t, err)

	for _, tc := range []struct {
		name, sql, code string
		args            []any
	}{
		{"look cannot use a different trip's piece", `INSERT INTO trip_look_items (trip_id, look_date, item_id) VALUES ($1, $2, $3)`, "23503", []any{tripWithLook.ID, date, piece.ID}},
		{"piece cannot be worn and packed", `UPDATE trip_items SET worn = true, packed = true WHERE trip_id = $1`, "23514", []any{tripWithPiece.ID}},
		{"foreign wardrobe piece cannot be added", `INSERT INTO trip_items (trip_id, item_id) VALUES ($1, $2)`, "42501", []any{tripWithPiece.ID, foreignPiece.ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, tc.sql, tc.args...)
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			require.Equal(t, tc.code, pgErr.Code)
		})
	}
}

func TestIntegrationTripDayDraftsHiddenFromDrafts(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	day := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name        string
		act         func(t *testing.T, ctx context.Context, env builderEnv) service.Trip
		draftKept   bool
		wantOutfit  func(env builderEnv, draft uuid.UUID) uuid.UUID
		wantVersion bool
	}{
		{name: "clear", act: func(t *testing.T, ctx context.Context, env builderEnv) service.Trip {
			trip, err := env.trips.ClearTripDay(ctx, service.ClearTripDayInput{TripPlanEdit: env.input.TripPlanEdit, Day: day})
			require.NoError(t, err)
			return trip
		}},
		{name: "delete", act: func(t *testing.T, ctx context.Context, env builderEnv) service.Trip {
			require.NoError(t, env.trips.Delete(ctx, env.input.Owner, env.input.TripID))
			return service.Trip{}
		}},
		{name: "calendar plans the day", act: func(t *testing.T, ctx context.Context, env builderEnv) service.Trip {
			saved := createOutfitWith(t, ctx, db.New(pool), env.input.Owner, "Other", env.piece)
			_, err := store.NewWearStore(pool).SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: saved.ID, Status: service.OutfitDayPlanned})
			require.NoError(t, err)
			return service.Trip{}
		}},
		{
			name: "save with exact match",
			act: func(t *testing.T, ctx context.Context, env builderEnv) service.Trip {
				existing := createOutfitWith(t, ctx, db.New(pool), env.input.Owner, "Saved", env.piece)
				_, err := store.NewWearStore(pool).SetOutfitDay(ctx, worn(day.AddDate(0, 0, -1), existing.ID))
				require.NoError(t, err)
				createOutfitWith(t, ctx, db.New(pool), env.input.Owner, "Newer copy", env.piece)

				trip, err := env.trips.SaveBuilderLook(ctx, env.input)
				require.NoError(t, err)
				require.Equal(t, existing.ID, trip.Days[0].OutfitID)
				require.Equal(t, []service.Outfit{{ID: existing.ID, Name: "Saved", Reused: true}}, trip.ReusedOutfits)
				return trip
			},
			wantVersion: true,
		},
		{
			name: "save publishes draft",
			act: func(t *testing.T, ctx context.Context, env builderEnv) service.Trip {
				trip, err := env.trips.SaveBuilderLook(ctx, env.input)
				require.NoError(t, err)
				return trip
			},
			draftKept:   true,
			wantOutfit:  func(_ builderEnv, draft uuid.UUID) uuid.UUID { return draft },
			wantVersion: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, ctx := newBuilderEnv(t, pool, day)
			draft, err := env.trips.SaveBuilderDraft(ctx, env.input)
			require.NoError(t, err)
			again, err := env.trips.SaveBuilderDraft(ctx, env.input)
			require.NoError(t, err)
			require.Equal(t, draft, again)
			reopened, err := env.trips.BuilderDraft(ctx, service.TripBuilderDay{Owner: env.input.Owner, TripID: env.input.TripID, Day: day})
			require.NoError(t, err)
			require.Equal(t, draft, reopened)
			queries := db.New(pool)
			visible, err := queries.ListDraftOutfits(ctx, 50)
			require.NoError(t, err)
			require.Empty(t, visible)

			trip := tc.act(t, ctx, env)

			exists, err := queries.OutfitExists(ctx, draft)
			require.NoError(t, err)
			require.Equal(t, tc.draftKept, exists)
			if tc.wantVersion {
				require.Equal(t, env.input.ExpectedVersion+1, trip.PlanVersion)
				require.Equal(t, service.OutfitDayWorn, trip.Days[0].Status)
			}
			if tc.wantOutfit != nil {
				require.Equal(t, tc.wantOutfit(env, draft), trip.Days[0].OutfitID)
				published, err := queries.GetOutfit(ctx, draft)
				require.NoError(t, err)
				require.False(t, published.IsDraft)
				link, err := env.trips.BuilderDraft(ctx, service.TripBuilderDay{Owner: env.input.Owner, TripID: env.input.TripID, Day: day})
				require.NoError(t, err)
				require.Equal(t, uuid.Nil, link)
			}
		})
	}
}

func TestIntegrationTripBuilderEdit(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	day := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		planned bool
		edit    func(planned uuid.UUID) uuid.UUID
		wantErr error
	}{
		{name: "edits the planned outfit", planned: true, edit: func(planned uuid.UUID) uuid.UUID { return planned }},
		{name: "rejects another outfit", planned: true, edit: func(uuid.UUID) uuid.UUID { return uuid.Must(uuid.NewV4()) }, wantErr: service.ErrTripConflict},
		{name: "rejects new outfit when the day was planned meanwhile", planned: true, edit: func(uuid.UUID) uuid.UUID { return uuid.Nil }, wantErr: service.ErrTripConflict},
		{name: "rejects edit when the day was cleared meanwhile", edit: func(planned uuid.UUID) uuid.UUID { return planned }, wantErr: service.ErrTripConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, ctx := newBuilderEnv(t, pool, day)
			queries := db.New(pool)
			saved := createOutfitWith(t, ctx, queries, env.input.Owner, "Office", env.piece)
			if tc.planned {
				_, err := store.NewWearStore(pool).SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: saved.ID, Status: service.OutfitDayWorn})
				require.NoError(t, err)
			}
			second := createItem(t, ctx, gothreadstest.NewItemService(pool), env.input.Owner)
			env.input.EditOutfitID = tc.edit(saved.ID)
			env.input.Outfit = service.CreateOutfitInput{Name: "Office v2", ItemIDs: []uuid.UUID{env.piece, second.ID}}

			trip, err := env.trips.SaveBuilderLook(ctx, env.input)

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, saved.ID, trip.Days[0].OutfitID)
			require.ElementsMatch(t, []uuid.UUID{env.piece, second.ID}, trip.Days[0].ItemIDs)
			updated, err := queries.GetOutfit(ctx, saved.ID)
			require.NoError(t, err)
			require.Equal(t, "Office v2", updated.Name)
		})
	}
}

func TestIntegrationTripBuilderDraftOnConfirmedDay(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	day := time.Date(2027, 6, 10, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		confirmed bool
		wantErr   error
	}{
		{name: "saves on an open day"},
		{name: "rejects a day planned meanwhile", confirmed: true, wantErr: service.ErrTripDayConfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, ctx := newBuilderEnv(t, pool, day)
			if tc.confirmed {
				saved := createOutfitWith(t, ctx, db.New(pool), env.input.Owner, "Office", env.piece)
				_, err := store.NewWearStore(pool).SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: saved.ID, Status: service.OutfitDayPlanned})
				require.NoError(t, err)
			}

			_, err := env.trips.SaveBuilderDraft(ctx, env.input)

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				link, err := env.trips.BuilderDraft(ctx, service.TripBuilderDay{Owner: env.input.Owner, TripID: env.input.TripID, Day: day})
				require.NoError(t, err)
				require.Equal(t, uuid.Nil, link)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestIntegrationTripDayDraftsCascade(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	trips := service.NewTripService(store.NewTripStore(pool))
	date := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	trip, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: date, Return: date, Bag: service.TripBagPersonalItem})
	require.NoError(t, err)
	outfit := createOutfitWith(t, ctx, db.New(pool), owner, "Draft")
	_, err = pool.Exec(ctx, `INSERT INTO trip_day_drafts (trip_id, day, outfit_id) VALUES ($1, $2, $3)`, trip.ID, date, outfit.ID)
	require.NoError(t, err)

	require.NoError(t, trips.Delete(ctx, owner, trip.ID))

	var drafts, outfits int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM trip_day_drafts WHERE trip_id = $1`, trip.ID).Scan(&drafts))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM outfits WHERE id = $1`, outfit.ID).Scan(&outfits))
	require.Zero(t, drafts)
	require.Equal(t, 1, outfits)

	_, err = pool.Exec(ctx, `DELETE FROM outfits WHERE id = $1`, outfit.ID)
	require.NoError(t, err)
}

func TestIntegrationTripOverlaps(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	other := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	trips := service.NewTripService(store.NewTripStore(pool))
	queries := db.New(pool)
	day := func(n int) time.Time { return time.Date(2027, time.June, n, 0, 0, 0, 0, time.UTC) }
	existing, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: day(10), Return: day(14), Bag: service.TripBagCarryOn})
	require.NoError(t, err)
	_, err = trips.Create(authContext(t.Context(), other), other, service.TripSettings{Destination: "Porto", Depart: day(20), Return: day(22), Bag: service.TripBagCarryOn})
	require.NoError(t, err)

	for _, tc := range []struct {
		name         string
		user         uuid.UUID
		exclude      uuid.UUID
		depart, ret  time.Time
		wantOverlaps bool
	}{
		{name: "same dates", user: owner, exclude: uuid.Must(uuid.NewV4()), depart: day(10), ret: day(14), wantOverlaps: true},
		{name: "return touches depart", user: owner, exclude: uuid.Must(uuid.NewV4()), depart: day(14), ret: day(16), wantOverlaps: true},
		{name: "depart touches return", user: owner, exclude: uuid.Must(uuid.NewV4()), depart: day(8), ret: day(10), wantOverlaps: true},
		{name: "inside existing", user: owner, exclude: uuid.Must(uuid.NewV4()), depart: day(11), ret: day(13), wantOverlaps: true},
		{name: "contains existing", user: owner, exclude: uuid.Must(uuid.NewV4()), depart: day(8), ret: day(16), wantOverlaps: true},
		{name: "disjoint", user: owner, exclude: uuid.Must(uuid.NewV4()), depart: day(15), ret: day(17)},
		{name: "excluded self", user: owner, exclude: existing.ID, depart: day(10), ret: day(14)},
		{name: "other user's trip", user: owner, exclude: uuid.Must(uuid.NewV4()), depart: day(20), ret: day(22)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := queries.TripOverlaps(ctx, db.TripOverlapsParams{UserID: tc.user, ExcludeID: tc.exclude, ReturnOn: pgtype.Date{Time: tc.ret, Valid: true}, DepartOn: pgtype.Date{Time: tc.depart, Valid: true}})
			if !tc.wantOverlaps {
				require.ErrorIs(t, err, pgx.ErrNoRows)
				return
			}
			require.NoError(t, err)
			require.Equal(t, existing.ID, got.ID)
			require.Equal(t, "Lisbon", got.Destination)
		})
	}
}

func TestIntegrationTripMergedDays(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	items := gothreadstest.NewItemService(pool)
	queries := db.New(pool)
	trips := service.NewTripService(store.NewTripStore(pool))
	tee, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Tee", Category: "Tops"})
	require.NoError(t, err)
	chinos, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Chinos", Category: "Bottoms"})
	require.NoError(t, err)
	boots, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Boots", Category: "Shoes"})
	require.NoError(t, err)
	dinner := createOutfitWith(t, ctx, queries, owner, "Dinner", tee.ID, chinos.ID)
	dinnerBoots := createOutfitWith(t, ctx, queries, owner, "Dinner", boots.ID)
	dinnerTeeBoots := createOutfitWith(t, ctx, queries, owner, "Dinner", tee.ID, boots.ID)
	depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	middle, end := depart.AddDate(0, 0, 1), depart.AddDate(0, 0, 2)
	outside := end.AddDate(0, 0, 1)

	for _, tc := range []struct {
		name         string
		calendar     []calendarDay
		looks        []service.TripDay
		archive      []uuid.UUID
		setThenClear bool
		want         []service.TripDay
		wantPieceIDs []uuid.UUID
	}{
		{
			name:     "calendar day in range is confirmed",
			calendar: []calendarDay{{day: middle, status: service.OutfitDayPlanned}},
			want: []service.TripDay{
				{Date: middle, Title: "Dinner", ItemIDs: []uuid.UUID{tee.ID, chinos.ID}, OutfitID: dinner.ID, Status: service.OutfitDayPlanned},
			},
			wantPieceIDs: []uuid.UUID{tee.ID, chinos.ID},
		},
		{
			name:     "calendar day wins over a proposed look on the same date",
			calendar: []calendarDay{{day: middle, status: service.OutfitDayPlanned}},
			looks:    []service.TripDay{{Date: middle, Title: "Walk", ItemIDs: []uuid.UUID{boots.ID}}},
			want: []service.TripDay{
				{Date: middle, Title: "Dinner", ItemIDs: []uuid.UUID{tee.ID, chinos.ID}, OutfitID: dinner.ID, Status: service.OutfitDayPlanned},
			},
			wantPieceIDs: []uuid.UUID{tee.ID, chinos.ID},
		},
		{
			name:         "clearing a calendar day does not revive its proposal",
			looks:        []service.TripDay{{Date: middle, Title: "Walk", ItemIDs: []uuid.UUID{boots.ID}}},
			setThenClear: true,
		},
		{
			name:         "a look without a calendar day stays proposed",
			looks:        []service.TripDay{{Date: middle, Title: "Walk", ItemIDs: []uuid.UUID{boots.ID}}},
			want:         []service.TripDay{{Date: middle, Title: "Walk", ItemIDs: []uuid.UUID{boots.ID}, Proposed: true}},
			wantPieceIDs: []uuid.UUID{boots.ID},
		},
		{
			name:     "a swapped day shows its own outfit's items",
			calendar: []calendarDay{{day: middle, status: service.OutfitDayPlanned, outfit: dinnerBoots.ID}},
			want: []service.TripDay{
				{Date: middle, Title: "Dinner", ItemIDs: []uuid.UUID{boots.ID}, OutfitID: dinnerBoots.ID, Status: service.OutfitDayPlanned},
			},
			wantPieceIDs: []uuid.UUID{boots.ID},
		},
		{
			name:     "archived items drop out of days and pieces",
			calendar: []calendarDay{{day: middle, status: service.OutfitDayPlanned, outfit: dinnerTeeBoots.ID}},
			archive:  []uuid.UUID{boots.ID},
			want: []service.TripDay{
				{Date: middle, Title: "Dinner", ItemIDs: []uuid.UUID{tee.ID}, OutfitID: dinnerTeeBoots.ID, Status: service.OutfitDayPlanned},
			},
			wantPieceIDs: []uuid.UUID{tee.ID},
		},
		{
			name:     "calendar day stays confirmed without active items",
			calendar: []calendarDay{{day: middle, status: service.OutfitDayPlanned}},
			archive:  []uuid.UUID{tee.ID, chinos.ID},
			want: []service.TripDay{
				{Date: middle, Title: "Dinner", OutfitID: dinner.ID, Status: service.OutfitDayPlanned},
			},
		},
		{
			name:     "calendar day outside the trip is ignored",
			calendar: []calendarDay{{day: outside, status: service.OutfitDayPlanned}},
		},
		{
			name:     "a worn calendar day keeps its status",
			calendar: []calendarDay{{day: depart, status: service.OutfitDayWorn}},
			want: []service.TripDay{
				{Date: depart, Title: "Dinner", ItemIDs: []uuid.UUID{tee.ID, chinos.ID}, OutfitID: dinner.ID, Status: service.OutfitDayWorn},
			},
			wantPieceIDs: []uuid.UUID{tee.ID, chinos.ID},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trip, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: depart, Return: end, Bag: service.TripBagCarryOn})
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, trips.Delete(context.WithoutCancel(ctx), owner, trip.ID)) })

			for _, look := range tc.looks {
				updated, err := trips.SetLook(ctx, owner, trip.ID, trip.PlanVersion, look.Date, look.Title, look.ItemIDs)
				require.NoError(t, err)
				trip = updated
			}
			for _, day := range tc.calendar {
				seedCalendarDay(t, pool, owner, dinner.ID, day)
			}
			for _, id := range tc.archive {
				archiveItem(t, pool, ctx, id)
			}
			if tc.setThenClear {
				wear := store.NewWearStore(pool)
				_, err := wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: middle, OutfitID: dinner.ID, Status: service.OutfitDayPlanned})
				require.NoError(t, err)
				require.NoError(t, wear.ClearOutfitDay(ctx, middle))
			}

			listed, err := trips.List(ctx, owner)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			var listedPieces []uuid.UUID
			for _, piece := range listed[0].Pieces {
				listedPieces = append(listedPieces, piece.Item.ID)
			}
			require.ElementsMatch(t, tc.wantPieceIDs, listedPieces)

			got, err := trips.Get(ctx, owner, trip.ID)
			require.NoError(t, err)

			require.Len(t, got.Days, len(tc.want))
			for i, want := range tc.want {
				day := got.Days[i]
				assert.Equal(t, want.Date, day.Date)
				assert.Equal(t, want.Title, day.Title)
				assert.ElementsMatch(t, want.ItemIDs, day.ItemIDs)
				assert.Equal(t, want.Proposed, day.Proposed)
				assert.Equal(t, want.OutfitID, day.OutfitID)
				assert.Equal(t, want.Status, day.Status)
			}
			pieceIDs := make([]uuid.UUID, 0, len(got.Pieces))
			for _, piece := range got.Pieces {
				pieceIDs = append(pieceIDs, piece.Item.ID)
			}
			assert.ElementsMatch(t, tc.wantPieceIDs, pieceIDs)

			reloaded, err := trips.Get(ctx, owner, trip.ID)
			require.NoError(t, err)
			assert.Equal(t, got, reloaded, "reading a trip must be idempotent")
		})
	}
}

func TestIntegrationTripReadsProjectCalendarPieces(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	items := gothreadstest.NewItemService(pool)
	trips := service.NewTripService(store.NewTripStore(pool))
	tee := createItem(t, ctx, items, owner)
	boots := createItem(t, ctx, items, owner)
	lisbonDay := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	portoDay := time.Date(2027, time.September, 3, 0, 0, 0, 0, time.UTC)
	lisbon, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: lisbonDay, Return: lisbonDay, Bag: service.TripBagCarryOn})
	require.NoError(t, err)
	porto, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Porto", Depart: portoDay, Return: portoDay, Bag: service.TripBagCarryOn})
	require.NoError(t, err)
	seedCalendarDay(t, pool, owner, createOutfitWith(t, ctx, db.New(pool), owner, "Tee", tee.ID).ID, calendarDay{day: lisbonDay, status: service.OutfitDayPlanned})
	seedCalendarDay(t, pool, owner, createOutfitWith(t, ctx, db.New(pool), owner, "Boots", boots.ID).ID, calendarDay{day: portoDay, status: service.OutfitDayPlanned})

	listed, err := trips.List(ctx, owner)
	require.NoError(t, err)
	got, err := trips.Get(ctx, owner, lisbon.ID)
	require.NoError(t, err)

	pieces := make(map[uuid.UUID][]uuid.UUID)
	for _, trip := range listed {
		require.Len(t, trip.Days, 1)
		for _, piece := range trip.Pieces {
			pieces[trip.ID] = append(pieces[trip.ID], piece.Item.ID)
		}
	}
	require.Equal(t, map[uuid.UUID][]uuid.UUID{lisbon.ID: {tee.ID}, porto.ID: {boots.ID}}, pieces)
	require.Len(t, got.Pieces, 1)
	var stored int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM trip_items WHERE trip_id = $1`, lisbon.ID).Scan(&stored))
	require.Zero(t, stored, "reads must not write trip_items")

	packed, err := trips.SetPacking(ctx, owner, lisbon.ID, tee.ID, false, true)
	require.NoError(t, err)
	require.True(t, packed.Pieces[0].Packed)
}

func TestIntegrationTripPiecesCoverEveryCalendarEntry(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	items := gothreadstest.NewItemService(pool)
	queries := db.New(pool)
	trips := service.NewTripService(store.NewTripStore(pool))
	wear := store.NewWearStore(pool)
	tee := createItem(t, ctx, items, owner)
	boots := createItem(t, ctx, items, owner)
	day := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	morning := createOutfitWith(t, ctx, queries, owner, "Morning", tee.ID)
	evening := createOutfitWith(t, ctx, queries, owner, "Evening", boots.ID)
	_, err := wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: morning.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)
	_, err = wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: evening.ID, Status: service.OutfitDayPlanned, Append: true})
	require.NoError(t, err)
	trip, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: day, Return: day, Bag: service.TripBagCarryOn})
	require.NoError(t, err)

	listed, err := trips.List(ctx, owner)
	require.NoError(t, err)
	got, err := trips.Get(ctx, owner, trip.ID)
	require.NoError(t, err)

	require.Len(t, listed, 1)
	for _, read := range []service.Trip{listed[0], got} {
		var ids []uuid.UUID
		for _, piece := range read.Pieces {
			ids = append(ids, piece.Item.ID)
		}
		assert.ElementsMatch(t, []uuid.UUID{tee.ID, boots.ID}, ids)
	}
}

func TestIntegrationTripMainEntry(t *testing.T) {
	tests := []struct {
		name       string
		promoteDay bool
	}{
		{name: "main entry created second", promoteDay: true},
		{name: "earliest entry stays main", promoteDay: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool := gothreadstest.NewDB(t)
			owner := createUser(t, pool)
			ctx := authContext(t.Context(), owner)
			items := gothreadstest.NewItemService(pool)
			queries := db.New(pool)
			trips := service.NewTripService(store.NewTripStore(pool))
			wear := store.NewWearStore(pool)
			pjs := createItem(t, ctx, items, owner)
			tee := createItem(t, ctx, items, owner)
			jeans := createItem(t, ctx, items, owner)
			day := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
			sleep := createOutfitWith(t, ctx, queries, owner, "Sleep", pjs.ID)
			city := createOutfitWith(t, ctx, queries, owner, "City walk", tee.ID, jeans.ID)
			_, err := wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: sleep.ID, Status: service.OutfitDayPlanned, Append: true})
			require.NoError(t, err)
			second, err := wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: day, OutfitID: city.ID, Status: service.OutfitDayPlanned, Append: true})
			require.NoError(t, err)
			trip, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: day, Return: day, Bag: service.TripBagCarryOn})
			require.NoError(t, err)
			wantTitle, wantOutfit, wantItems := "Sleep", sleep.ID, []uuid.UUID{pjs.ID}
			if tt.promoteDay {
				require.NoError(t, wear.SetCalendarEntryMain(ctx, service.EntryRef{Day: day, ID: second.ID}))
				wantTitle, wantOutfit, wantItems = "City walk", city.ID, []uuid.UUID{tee.ID, jeans.ID}
			}

			listed, err := trips.List(ctx, owner)
			require.NoError(t, err)
			got, err := trips.Get(ctx, owner, trip.ID)
			require.NoError(t, err)

			require.Len(t, listed, 1)
			for _, read := range []service.Trip{listed[0], got} {
				require.Len(t, read.Days, 1)
				assert.Equal(t, wantTitle, read.Days[0].Title)
				assert.Equal(t, wantOutfit, read.Days[0].OutfitID)
				assert.ElementsMatch(t, wantItems, read.Days[0].OutfitItemIDs)
				assert.ElementsMatch(t, []uuid.UUID{pjs.ID, tee.ID, jeans.ID}, read.Days[0].ItemIDs)
				var pieces []uuid.UUID
				for _, piece := range read.Pieces {
					pieces = append(pieces, piece.Item.ID)
				}
				assert.Contains(t, pieces, pjs.ID)
			}
		})
	}
}

func TestIntegrationTripLaundry(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	items := gothreadstest.NewItemService(pool)
	queries := db.New(pool)
	trips := service.NewTripService(store.NewTripStore(pool))
	tee, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Tee", Category: "Tops"})
	require.NoError(t, err)
	chinos, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Chinos", Category: "Bottoms"})
	require.NoError(t, err)
	boots, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Boots", Category: "Shoes"})
	require.NoError(t, err)
	dinner := createOutfitWith(t, ctx, queries, owner, "Dinner", tee.ID, chinos.ID)
	today := time.Date(2027, time.June, 1, 0, 0, 0, 0, time.UTC)
	depart := today.AddDate(0, 0, 5)

	seedCalendarDay(t, pool, owner, dinner.ID, calendarDay{day: today.AddDate(0, 0, 1), status: service.OutfitDayPlanned})
	seedCalendarDay(t, pool, owner, dinner.ID, calendarDay{day: today.AddDate(0, 0, 2), status: service.OutfitDayPlanned, swapped: []uuid.UUID{boots.ID}})
	seedCalendarDay(t, pool, owner, dinner.ID, calendarDay{day: today.AddDate(0, 0, 3), status: service.OutfitDayWorn})
	seedCalendarDay(t, pool, owner, dinner.ID, calendarDay{day: today, status: service.OutfitDayPlanned})
	seedCalendarDay(t, pool, owner, dinner.ID, calendarDay{day: depart, status: service.OutfitDayPlanned})

	tripStore := store.NewTripStore(pool)
	planned, err := tripStore.CountPlannedWears(ctx, service.PlannedWearsInput{Owner: owner, From: today.AddDate(0, 0, 1), To: depart.AddDate(0, 0, -1)})
	require.NoError(t, err)
	require.Equal(t, map[uuid.UUID]int{tee.ID: 1, chinos.ID: 1, boots.ID: 1}, planned)

	other := createUser(t, pool)
	_, err = tripStore.CountPlannedWears(authContext(t.Context(), other), service.PlannedWearsInput{Owner: owner, From: today, To: depart})
	require.ErrorIs(t, err, service.ErrNotFound)

	trip, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 1), Bag: service.TripBagCarryOn})
	require.NoError(t, err)
	trip, err = trips.Get(ctx, owner, trip.ID)
	require.NoError(t, err)

	_, err = trips.IgnoreLaundry(ctx, service.TripIgnoreLaundryInput{TripPlanEdit: service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: trip.PlanVersion}, ItemID: boots.ID})
	require.ErrorIs(t, err, service.ErrNotFound, "items not on the trip can't be ignored")
	_, err = trips.IgnoreLaundry(ctx, service.TripIgnoreLaundryInput{TripPlanEdit: service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: trip.PlanVersion - 1}, ItemID: tee.ID})
	require.ErrorIs(t, err, service.ErrTripConflict)

	updated, err := trips.IgnoreLaundry(ctx, service.TripIgnoreLaundryInput{TripPlanEdit: service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: trip.PlanVersion}, ItemID: tee.ID})
	require.NoError(t, err)
	require.Greater(t, updated.PlanVersion, trip.PlanVersion)
	ignored := map[uuid.UUID]bool{}
	for _, piece := range updated.Pieces {
		ignored[piece.Item.ID] = piece.LaundryIgnored
	}
	require.Equal(t, map[uuid.UUID]bool{tee.ID: true, chinos.ID: false}, ignored)
}

func TestIntegrationTripWashPrompt(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	items := gothreadstest.NewItemService(pool)
	queries := db.New(pool)
	trips := store.NewTripStore(pool)
	tee, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Tee", Category: "Tops"})
	require.NoError(t, err)
	jeans, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Jeans", Category: "Bottoms"})
	require.NoError(t, err)
	boots, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Boots", Category: "Shoes"})
	require.NoError(t, err)
	walk := createOutfitWith(t, ctx, queries, owner, "Walk", tee.ID, jeans.ID)
	depart := time.Date(2027, time.June, 10, 0, 0, 0, 0, time.UTC)
	ret := depart.AddDate(0, 0, 2)
	trip, err := trips.CreateTrip(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: depart, Return: ret, Bag: service.TripBagCarryOn})
	require.NoError(t, err)
	seedCalendarDay(t, pool, owner, walk.ID, calendarDay{day: depart, status: service.OutfitDayWorn})
	seedCalendarDay(t, pool, owner, walk.ID, calendarDay{day: depart.AddDate(0, 0, 1), status: service.OutfitDayWorn, swapped: []uuid.UUID{boots.ID}})
	seedCalendarDay(t, pool, owner, walk.ID, calendarDay{day: ret, status: service.OutfitDayPlanned, swapped: []uuid.UUID{tee.ID}})

	for _, tc := range []struct {
		name  string
		today time.Time
		want  bool
	}{
		{name: "on the return date", today: ret},
		{name: "the day after return", today: ret.AddDate(0, 0, 1), want: true},
		{name: "two weeks after return", today: ret.AddDate(0, 0, 14), want: true},
		{name: "more than two weeks after return", today: ret.AddDate(0, 0, 15)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := trips.TripWashPrompt(ctx, service.TripWashPromptQuery{Owner: owner, Today: tc.today, Since: tc.today.AddDate(0, 0, -service.TripWashPromptDays)})
			require.NoError(t, err)
			if !tc.want {
				require.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			require.Equal(t, trip.ID, got.TripID)
			require.Equal(t, "Lisbon", got.Destination)
			require.ElementsMatch(t, []uuid.UUID{tee.ID, jeans.ID, boots.ID}, got.ItemIDs)
		})
	}

	spans, err := trips.TripSpans(ctx, service.TripSpansQuery{Owner: owner, From: ret, To: ret.AddDate(0, 0, 30)})
	require.NoError(t, err)
	require.Equal(t, []service.TripSpan{{ID: trip.ID, Destination: "Lisbon", Depart: depart, Return: ret}}, spans)
	spans, err = trips.TripSpans(ctx, service.TripSpansQuery{Owner: owner, From: ret.AddDate(0, 0, 1), To: ret.AddDate(0, 0, 30)})
	require.NoError(t, err)
	require.Empty(t, spans)

	other := createUser(t, pool)
	require.ErrorIs(t, trips.DismissTripWashPrompt(authContext(t.Context(), other), other, trip.ID), service.ErrNotFound)
	require.NoError(t, trips.DismissTripWashPrompt(ctx, owner, trip.ID))
	got, err := trips.TripWashPrompt(ctx, service.TripWashPromptQuery{Owner: owner, Today: ret.AddDate(0, 0, 1), Since: ret.AddDate(0, 0, -13)})
	require.NoError(t, err)
	require.Nil(t, got, "dismissed prompts stay hidden")
}

func TestIntegrationTripPieceFlags(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	items := gothreadstest.NewItemService(pool)
	trips := store.NewTripStore(pool)
	tee, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Tee", Category: "Tops"})
	require.NoError(t, err)
	jumper, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Jumper", Category: "Tops"})
	require.NoError(t, err)
	boots, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Boots", Category: "Shoes"})
	require.NoError(t, err)
	depart := time.Date(2026, time.May, 14, 0, 0, 0, 0, time.UTC)
	trip, err := trips.CreateTrip(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 3), Bag: service.TripBagCarryOn})
	require.NoError(t, err)
	trip, err = trips.AddTripExtras(ctx, service.AddTripExtrasInput{TripPlanEdit: service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: trip.PlanVersion}, ItemIDs: []uuid.UUID{tee.ID, jumper.ID}, Packed: true})
	require.NoError(t, err)
	_, err = trips.AddTripExtras(ctx, service.AddTripExtrasInput{TripPlanEdit: service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: trip.PlanVersion}, ItemIDs: []uuid.UUID{boots.ID}})
	require.NoError(t, err)
	_, err = trips.SetTripPacking(ctx, service.SetTripPackingInput{Owner: owner, TripID: trip.ID, ItemID: boots.ID, Worn: true})
	require.NoError(t, err)
	coat, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Coat", Category: "Outerwear"})
	require.NoError(t, err)
	outfit := createOutfitWith(t, ctx, db.New(pool), owner, "Coat day", coat.ID)
	seedCalendarDay(t, pool, owner, outfit.ID, calendarDay{day: depart.AddDate(0, 0, 1), status: service.OutfitDayWorn})
	_, err = pool.Exec(ctx, `INSERT INTO trip_items (trip_id, item_id, packed) VALUES ($1, $2, true)`, trip.ID, coat.ID)
	require.NoError(t, err)
	archiveItem(t, pool, ctx, coat.ID)
	empty, err := trips.CreateTrip(ctx, owner, service.TripSettings{Destination: "Leeds", Depart: depart.AddDate(0, 1, 0), Return: depart.AddDate(0, 1, 1), Bag: service.TripBagCarryOn})
	require.NoError(t, err)

	got, err := trips.TripPieceFlags(ctx, service.TripPieceFlagsQuery{Owner: owner, TripIDs: []uuid.UUID{trip.ID, empty.ID}})

	require.NoError(t, err)
	require.ElementsMatch(t, []service.TripPieceFlag{
		{TripID: trip.ID, ItemID: tee.ID, Packed: true},
		{TripID: trip.ID, ItemID: jumper.ID, Packed: true},
		{TripID: trip.ID, ItemID: boots.ID, Worn: true},
		{TripID: trip.ID, ItemID: coat.ID, Packed: true},
	}, got, "a piece worn on the trip and archived since still counts")

	other := createUser(t, pool)
	_, err = trips.TripPieceFlags(authContext(t.Context(), other), service.TripPieceFlagsQuery{Owner: owner, TripIDs: []uuid.UUID{trip.ID}})
	require.ErrorIs(t, err, service.ErrNotFound)
	got, err = trips.TripPieceFlags(authContext(t.Context(), other), service.TripPieceFlagsQuery{Owner: other, TripIDs: []uuid.UUID{trip.ID}})
	require.NoError(t, err)
	require.Empty(t, got, "another user's trip has no pieces for them")
}

type calendarDay struct {
	day     time.Time
	status  service.OutfitDayStatus
	swapped []uuid.UUID
	outfit  uuid.UUID
}

func seedCalendarDay(t *testing.T, pool *pgxpool.Pool, owner, outfitID uuid.UUID, day calendarDay) {
	t.Helper()

	ctx := authContext(t.Context(), owner)
	switch {
	case day.outfit != uuid.Nil:
		outfitID = day.outfit
	case len(day.swapped) > 0:
		outfitID = swappedOutfit(t, pool, ctx, swapOf{owner: owner, base: outfitID, itemIDs: day.swapped})
	}
	_, err := pool.Exec(ctx, `INSERT INTO outfit_days (user_id, worn_on, outfit_id, status) VALUES ($1, $2, $3, $4)`, owner, day.day, outfitID, string(day.status))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := pool.Exec(authContext(context.WithoutCancel(ctx), owner), `DELETE FROM outfit_days WHERE user_id = $1 AND worn_on = $2`, owner, day.day)
		require.NoError(t, err)
	})
}

type swapOf struct {
	owner   uuid.UUID
	base    uuid.UUID
	itemIDs []uuid.UUID
}

func swappedOutfit(t *testing.T, pool *pgxpool.Pool, ctx context.Context, in swapOf) uuid.UUID {
	t.Helper()

	q := db.New(pool)
	name, err := q.GetOutfitName(ctx, in.base)
	require.NoError(t, err)
	outfit, err := q.CreateOutfit(ctx, db.CreateOutfitParams{UserID: in.owner, Name: name, ItemIds: in.itemIDs, Tags: []string{}, Seasons: []string{}})
	require.NoError(t, err)
	return outfit.ID
}

func archiveItem(t *testing.T, pool *pgxpool.Pool, ctx context.Context, id uuid.UUID) {
	t.Helper()

	_, err := pool.Exec(ctx, `UPDATE items SET archived_at = now(), left_on = CURRENT_DATE WHERE id = $1`, id)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := pool.Exec(context.WithoutCancel(ctx), `UPDATE items SET archived_at = NULL, left_on = NULL WHERE id = $1`, id)
		require.NoError(t, err)
	})
}

type builderEnv struct {
	trips *service.TripService
	input service.TripBuilderSaveInput
	piece uuid.UUID
}

func newBuilderEnv(t *testing.T, pool *pgxpool.Pool, day time.Time) (builderEnv, context.Context) {
	t.Helper()
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	trips := service.NewTripService(store.NewTripStore(pool))
	piece := createItem(t, ctx, gothreadstest.NewItemService(pool), owner)
	trip, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: day, Return: day, Bag: service.TripBagCarryOn})
	require.NoError(t, err)
	return builderEnv{
		trips: trips,
		piece: piece.ID,
		input: service.TripBuilderSaveInput{
			TripPlanEdit: service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: trip.PlanVersion},
			Day:          day, Today: day,
			Outfit: service.CreateOutfitInput{Name: "Trip draft", ItemIDs: []uuid.UUID{piece.ID}},
		},
	}, ctx
}
