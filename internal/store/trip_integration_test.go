package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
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

	// Seed saved looks directly; plan and checklist mutations are out of scope.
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
