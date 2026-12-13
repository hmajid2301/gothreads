package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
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
				_, err := store.NewShareStore(db.New(pool)).CreateShareLink(ctx, service.CreateShareLinkParams{UserID: owner, TokenHash: service.HashShareToken("trip-share")})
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
	items := store.NewItemStore(db.New(pool))
	removed := createItem(t, ctx, items, owner)
	kept := createItem(t, ctx, items, owner)
	extra := createItem(t, ctx, items, owner)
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

	updated, err := trips.UpdateSettings(ctx, owner, trip.ID, before.PlanVersion, settings, true)
	require.NoError(t, err)
	require.Equal(t, before.PlanVersion+1, updated.PlanVersion)
	require.Equal(t, settings, updated.Settings)
	require.Equal(t, []service.TripDay{{Date: middle, Title: "Dinner", ItemIDs: []uuid.UUID{kept.ID}}}, updated.Days)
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
}

func TestIntegrationTripLooksAndPacking(t *testing.T) {
	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	other := createUser(t, pool)
	ctx, otherCtx := authContext(t.Context(), owner), authContext(t.Context(), other)
	items := store.NewItemStore(db.New(pool))
	outfits := store.NewOutfitStore(db.New(pool))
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

	plan(trips.SetLookFromOutfit(ctx, owner, id, trip.PlanVersion, depart, source.ID))
	require.Len(t, trip.Days, 1)
	require.Equal(t, "Dinner", trip.Days[0].Title)
	require.ElementsMatch(t, []uuid.UUID{shoe.ID, top.ID}, trip.Days[0].ItemIDs)
	packing(shoe.ID, false, true)
	localDepart := time.Date(2027, time.June, 12, 23, 0, 0, 0, time.FixedZone("west", -7*60*60))
	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, localDepart, "Walk", []uuid.UUID{shoe.ID, shoe.ID}))
	require.Equal(t, []service.TripDay{{Date: depart, Title: "Walk", ItemIDs: []uuid.UUID{shoe.ID}}}, trip.Days)
	require.Len(t, trip.Pieces, 1)
	require.True(t, piece(shoe.ID).Packed, "replacing a look must not reset a retained piece")
	original, err := outfits.GetOutfit(ctx, source.ID)
	require.NoError(t, err)
	originalItems, err := outfits.GetOutfitItems(ctx, source.ID)
	require.NoError(t, err)
	require.Equal(t, "Dinner", original.Name)
	require.Len(t, originalItems, 2)
	require.ElementsMatch(t, []uuid.UUID{shoe.ID, top.ID}, []uuid.UUID{originalItems[0].ID, originalItems[1].ID})

	plan(trips.SetLook(ctx, owner, id, trip.PlanVersion, middle, "Lunch", []uuid.UUID{top.ID}))
	plan(trips.MoveLook(ctx, owner, id, trip.PlanVersion, depart, middle))
	require.Equal(t, []service.TripDay{
		{Date: depart, Title: "Lunch", ItemIDs: []uuid.UUID{top.ID}},
		{Date: middle, Title: "Walk", ItemIDs: []uuid.UUID{shoe.ID}},
	}, trip.Days)
	require.True(t, piece(shoe.ID).Packed, "swapping both occupied dates must preserve packing")

	t.Run("copying an empty outfit preserves the saved look", func(t *testing.T) {
		empty := createOutfitWith(t, ctx, outfits, owner, "Empty")
		_, err := trips.SetLookFromOutfit(ctx, owner, id, trip.PlanVersion, middle, empty.ID)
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
			return trips.SetLookFromOutfit(ctx, owner, id, trip.PlanVersion, depart, foreignOutfit.ID)
		}, service.ErrNotFound},
		{"owned outfit contains a foreign item", func() (service.Trip, error) {
			return trips.SetLookFromOutfit(ctx, owner, id, trip.PlanVersion, depart, mixedOutfit.ID)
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
			return trips.MoveLook(ctx, owner, id, trip.PlanVersion, depart, end.AddDate(0, 0, 1))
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

	plan(trips.MoveLook(ctx, owner, id, trip.PlanVersion, middle, end))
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
	require.Equal(t, []service.TripDay{{Date: middle, Title: "Keep", ItemIDs: []uuid.UUID{shoe.ID}}}, trip.Days)
	require.Len(t, trip.Pieces, 1)
	require.True(t, piece(shoe.ID).Worn)
}

func TestIntegrationTripLookMutationDuringWardrobeDelete(t *testing.T) {
	for _, name := range []string{"clear", "shrink", "move", "fill-empty draft"} {
		t.Run(name, func(t *testing.T) {
			pool := gothreadstest.NewDB(t)
			owner := createUser(t, pool)
			ctx := authContext(t.Context(), owner)
			items := store.NewItemStore(db.New(pool))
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
					_, err = trips.MoveLook(raceCtx, owner, trip.ID, trip.PlanVersion, end, depart)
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
			item := createItem(t, ctx, store.NewItemStore(db.New(pool)), owner)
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
	items := store.NewItemStore(db.New(pool))
	piece := createItem(t, ctx, items, owner)
	foreignPiece := createItem(t, authContext(t.Context(), other), items, other)
	trips := service.NewTripService(store.NewTripStore(pool))
	date := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	settings := service.TripSettings{Destination: "Lisbon", Depart: date, Return: date, Bag: service.TripBagPersonalItem}
	tripWithLook, err := trips.Create(ctx, owner, settings)
	require.NoError(t, err)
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
