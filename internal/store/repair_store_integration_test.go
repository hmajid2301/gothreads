package store_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationItemRepairsTrigger(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	ctx := env.ctx
	dec := func(day int) *time.Time { return toDate(2026, time.December, day) }

	first, err := env.repairs.CreateRepair(ctx, service.RepairWrite{ItemID: env.item.ID, Kind: "repair", Description: "Hem", DroppedOn: dec(1), DueOn: dec(10)})
	require.NoError(t, err)
	env.assertItem(t, repairState{atRepair: true, due: dec(10), next: dec(10)})

	second, err := env.repairs.CreateRepair(ctx, service.RepairWrite{ItemID: env.item.ID, Kind: "alteration", Description: "Take in", DroppedOn: dec(2), DueOn: dec(14)})
	require.NoError(t, err)
	env.assertItem(t, repairState{atRepair: true, due: dec(14), next: dec(10)})

	undated, err := env.repairs.CreateRepair(ctx, service.RepairWrite{ItemID: env.item.ID, Kind: "care", Description: "Polish", DroppedOn: dec(3)})
	require.NoError(t, err)
	env.assertItem(t, repairState{atRepair: true, next: dec(10)})

	require.NoError(t, env.repairs.DeleteRepair(ctx, undated.ID))
	env.assertItem(t, repairState{atRepair: true, due: dec(14), next: dec(10)})

	for _, r := range []service.Repair{first, second} {
		write := service.RepairWrite{ID: r.ID, Kind: r.Kind, Description: r.Description, DroppedOn: r.DroppedOn, DueOn: r.DueOn, DoneOn: dec(15)}
		_, err := env.repairs.UpdateRepair(ctx, write)
		require.NoError(t, err)
	}
	env.assertItem(t, repairState{})

	var updatedAt time.Time
	require.NoError(t, env.pool.QueryRow(ctx, `SELECT updated_at FROM items WHERE id = $1`, env.item.ID).Scan(&updatedAt))
	_, err = env.repairs.CreateRepair(ctx, service.RepairWrite{ItemID: env.item.ID, Kind: "repair", Description: "Again", DroppedOn: dec(16)})
	require.NoError(t, err)
	var after time.Time
	require.NoError(t, env.pool.QueryRow(ctx, `SELECT updated_at FROM items WHERE id = $1`, env.item.ID).Scan(&after))
	assert.Equal(t, updatedAt, after, "the trigger doesn't touch items.updated_at")
}

func TestIntegrationItemRepairsConstraints(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	insert := `INSERT INTO item_repairs (user_id, item_id, kind, description, cost_minor, currency, done_by, dropped_on, due_on, done_on) VALUES ($1, $2, %s)`

	tests := []struct {
		name       string
		values     string
		constraint string
	}{
		{name: "unknown kind", values: `'patch', 'x', NULL, NULL, NULL, '2026-12-01', NULL, NULL`, constraint: "item_repairs_kind_check"},
		{name: "empty description", values: `'repair', '', NULL, NULL, NULL, '2026-12-01', NULL, NULL`, constraint: "item_repairs_description_check"},
		{name: "negative cost", values: `'repair', 'x', -1, 'GBP', NULL, '2026-12-01', NULL, NULL`, constraint: "item_repairs_cost_minor_check"},
		{name: "lowercase currency", values: `'repair', 'x', 1, 'gbp', NULL, '2026-12-01', NULL, NULL`, constraint: "item_repairs_currency_check"},
		{name: "long done by", values: fmt.Sprintf(`'repair', 'x', NULL, NULL, '%s', '2026-12-01', NULL, NULL`, longText(101)), constraint: "item_repairs_done_by_check"},
		{name: "cost without currency", values: `'repair', 'x', 1, NULL, NULL, '2026-12-01', NULL, NULL`, constraint: "item_repairs_cost_pair"},
		{name: "open without dropped", values: `'repair', 'x', NULL, NULL, NULL, NULL, NULL, NULL`, constraint: "item_repairs_open_needs_dropped"},
		{name: "due before dropped", values: `'repair', 'x', NULL, NULL, NULL, '2026-12-05', '2026-12-04', NULL`, constraint: "item_repairs_due_after_dropped"},
		{name: "done before dropped", values: `'repair', 'x', NULL, NULL, NULL, '2026-12-05', NULL, '2026-12-04'`, constraint: "item_repairs_done_after_dropped"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := env.pool.Exec(env.ctx, fmt.Sprintf(insert, tt.values), env.owner, env.item.ID)

			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			assert.Equal(t, tt.constraint, pgErr.ConstraintName)
		})
	}

	t.Run("unknown photo stage", func(t *testing.T) {
		repair := env.openRepair(t, nil)

		_, err := env.pool.Exec(env.ctx, `INSERT INTO item_repair_photos (user_id, repair_id, stage, image_url) VALUES ($1, $2, 'during', '/images/x.png')`, env.owner, repair.ID)

		var pgErr *pgconn.PgError
		require.ErrorAs(t, err, &pgErr)
		assert.Equal(t, "item_repair_photos_stage_check", pgErr.ConstraintName)
	})
}

func TestIntegrationItemRepairsRLS(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	repair := env.openRepair(t, nil)
	require.NoError(t, env.repairs.RecordReplacementImage(env.ctx, "rls.png"))
	_, err := env.repairs.AddRepairPhoto(env.ctx, service.AddRepairPhotoParams{RepairID: repair.ID, Stage: "before", UploadKey: "rls.png", MaxPhotos: 4})
	require.NoError(t, err)
	other := createUser(t, env.pool)
	otherCtx := authContext(t.Context(), other)

	tests := []struct {
		name string
		run  func(t *testing.T)
	}{
		{name: "get repair", run: func(t *testing.T) {
			_, err := env.repairs.GetRepair(otherCtx, repair.ID)
			require.ErrorIs(t, err, service.ErrNotFound)
		}},
		{name: "list repairs", run: func(t *testing.T) {
			got, err := env.repairs.ListRepairs(otherCtx, service.RepairFilter{IncludeArchived: true})
			require.NoError(t, err)
			assert.Empty(t, got)
		}},
		{name: "update repair", run: func(t *testing.T) {
			_, err := env.repairs.UpdateRepair(otherCtx, service.RepairWrite{ID: repair.ID, Kind: "repair", Description: "Mine", DroppedOn: repair.DroppedOn})
			require.ErrorIs(t, err, service.ErrNotFound)
		}},
		{name: "delete repair", run: func(t *testing.T) {
			require.ErrorIs(t, env.repairs.DeleteRepair(otherCtx, repair.ID), service.ErrNotFound)
		}},
		{name: "see photos", run: func(t *testing.T) {
			var n int
			require.NoError(t, env.pool.QueryRow(otherCtx, `SELECT count(*) FROM item_repair_photos`).Scan(&n))
			assert.Zero(t, n)
		}},
		{name: "log a repair on another user's item", run: func(t *testing.T) {
			_, err := env.repairs.CreateRepair(otherCtx, service.RepairWrite{ItemID: env.item.ID, Kind: "repair", Description: "Sneaky", DroppedOn: toDate(2026, time.December, 1)})
			require.ErrorIs(t, err, service.ErrNotFound)
		}},
		{name: "insert a repair row for another user's item", run: func(t *testing.T) {
			_, err := env.pool.Exec(otherCtx, `INSERT INTO item_repairs (user_id, item_id, kind, description, dropped_on) VALUES ($1, $2, 'repair', 'x', '2026-12-01')`, other, env.item.ID)
			require.Error(t, err)
		}},
		{name: "insert a photo row on another user's repair", run: func(t *testing.T) {
			_, err := env.pool.Exec(otherCtx, `INSERT INTO item_repair_photos (user_id, repair_id, stage, image_url) VALUES ($1, $2, 'before', '/images/x.png')`, other, repair.ID)
			require.Error(t, err)
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, tt.run)
	}

	got, err := env.repairs.GetRepair(env.ctx, repair.ID)
	require.NoError(t, err)
	assert.Equal(t, "Hem", got.Description)
	assert.Len(t, got.Photos, 1)
	env.assertItem(t, repairState{atRepair: true})

	listed, err := env.repairs.ListRepairs(env.ctx, service.RepairFilter{})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Len(t, listed[0].Photos, 1)
	listed, err = env.repairs.ListRepairs(env.ctx, service.RepairFilter{WithoutPhotos: true})
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Empty(t, listed[0].Photos)
}

func TestIntegrationRepairStore(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	ctx := env.ctx
	cost := &service.Money{Minor: 2500, Currency: "GBP"}

	created, err := env.repairs.CreateRepair(ctx, service.RepairWrite{
		ItemID: env.item.ID, Kind: "alteration", Description: "Take in waist", Cost: cost, DoneBy: "Tailor Joe",
		DroppedOn: toDate(2026, time.December, 3), DueOn: toDate(2026, time.December, 10),
	})
	require.NoError(t, err)
	assert.Equal(t, cost, created.Cost)
	assert.Equal(t, "Tailor Joe", created.DoneBy)
	assert.True(t, created.Open())

	done, err := env.repairs.CreateRepair(ctx, service.RepairWrite{ItemID: env.item.ID, Kind: "care", Description: "Wax", DoneOn: toDate(2026, time.December, 4)})
	require.NoError(t, err)
	assert.False(t, done.Open())

	list, err := env.repairs.ListItemRepairs(ctx, env.item.ID)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, done.ID, list[0].ID, "newest first")

	open := true
	openRepairs, err := env.repairs.ListRepairs(ctx, service.RepairFilter{Open: &open})
	require.NoError(t, err)
	require.Len(t, openRepairs, 1)
	assert.Equal(t, env.item.Name, openRepairs[0].ItemName)
	assert.Equal(t, created.ID, openRepairs[0].ID)

	closed := false
	doneRepairs, err := env.repairs.ListRepairs(ctx, service.RepairFilter{Open: &closed})
	require.NoError(t, err)
	require.Len(t, doneRepairs, 1)
	assert.Equal(t, done.ID, doneRepairs[0].ID)

	archiveItem(t, env.pool, ctx, env.item.ID)
	openRepairs, err = env.repairs.ListRepairs(ctx, service.RepairFilter{Open: &open})
	require.NoError(t, err)
	assert.Empty(t, openRepairs, "archived items' open repairs are left out")
	all, err := env.repairs.ListRepairs(ctx, service.RepairFilter{IncludeArchived: true})
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.True(t, all[0].ItemArchived)

	require.NoError(t, env.repairs.DeleteRepair(ctx, created.ID))
	_, err = env.repairs.GetRepair(ctx, created.ID)
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestIntegrationRepairStore_PhotoLimit(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	repair := env.openRepair(t, nil)
	const attempts = 6
	for i := range attempts {
		require.NoError(t, env.repairs.RecordReplacementImage(env.ctx, fmt.Sprintf("limit-%d.png", i)))
	}

	var wg sync.WaitGroup
	errs := make([]error, attempts)
	for i := range attempts {
		wg.Go(func() {
			_, errs[i] = env.repairs.AddRepairPhoto(env.ctx, service.AddRepairPhotoParams{RepairID: repair.ID, Stage: "after", UploadKey: fmt.Sprintf("limit-%d.png", i), MaxPhotos: service.MaxRepairPhotos})
		})
	}
	wg.Wait()

	limited := 0
	for _, err := range errs {
		if err != nil {
			require.ErrorIs(t, err, service.ErrRepairPhotoLimit)
			limited++
		}
	}
	assert.Equal(t, attempts-service.MaxRepairPhotos, limited)
	got, err := env.repairs.GetRepair(env.ctx, repair.ID)
	require.NoError(t, err)
	assert.Len(t, got.Photos, service.MaxRepairPhotos)
}

func TestIntegrationUploadObjects_RepairPhotos(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		remove func(t *testing.T, env repairEnv, repairID, photoID uuid.UUID)
	}{
		{name: "photo delete", remove: func(t *testing.T, env repairEnv, repairID, photoID uuid.UUID) {
			require.NoError(t, env.repairs.DeleteRepairPhoto(env.ctx, service.DeleteRepairPhotoInput{RepairID: repairID, PhotoID: photoID}))
		}},
		{name: "repair delete", remove: func(t *testing.T, env repairEnv, repairID, _ uuid.UUID) {
			require.NoError(t, env.repairs.DeleteRepair(env.ctx, repairID))
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newRepairEnv(t)
			q := db.New(env.pool)
			repair := env.openRepair(t, nil)
			const key = "repair-photo.png"
			require.NoError(t, env.repairs.RecordReplacementImage(env.ctx, key))
			photo, err := env.repairs.AddRepairPhoto(env.ctx, service.AddRepairPhotoParams{RepairID: repair.ID, Stage: "before", UploadKey: key, MaxPhotos: 4})
			require.NoError(t, err)
			assert.Equal(t, "/images/"+key, photo.ImageURL)

			require.NoError(t, q.RetireItemImage(env.ctx, key))
			state, err := q.GetUploadObjectState(env.ctx, key)
			require.NoError(t, err)
			assert.Equal(t, "adopted", state, "a referenced repair photo isn't retired")

			tt.remove(t, env, repair.ID, photo.ID)

			state, err = q.GetUploadObjectState(env.ctx, key)
			require.NoError(t, err)
			assert.Equal(t, "claimed_for_delete", state)
		})
	}
}

func TestIntegrationRepairConflicts(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	ctx := env.ctx
	q := db.New(env.pool)
	other := createItem(t, ctx, env.items, env.owner)
	outfit := createOutfitWith(t, ctx, q, env.owner, "Office", env.item.ID)
	otherOutfit := createOutfitWith(t, ctx, q, env.owner, "Weekend", other.ID)
	jan := func(day int) time.Time { return *toDate(2027, time.January, day) }

	seedCalendarDay(t, env.pool, env.owner, outfit.ID, calendarDay{day: jan(2), status: service.OutfitDayPlanned})
	seedCalendarDay(t, env.pool, env.owner, outfit.ID, calendarDay{day: jan(3), status: service.OutfitDayWorn})
	seedCalendarDay(t, env.pool, env.owner, otherOutfit.ID, calendarDay{day: jan(20), status: service.OutfitDayPlanned, swapped: []uuid.UUID{env.item.ID}})
	seedCalendarDay(t, env.pool, env.owner, outfit.ID, calendarDay{day: jan(21), status: service.OutfitDayPlanned, swapped: []uuid.UUID{other.ID}})

	lisbon := insertTrip(t, env.pool, ctx, tripRow{owner: env.owner, destination: "Lisbon", depart: jan(4), ret: jan(9)})
	_, err := env.pool.Exec(ctx, `INSERT INTO trip_items (trip_id, item_id) VALUES ($1, $2), ($1, $3)`, lisbon, env.item.ID, other.ID)
	require.NoError(t, err)
	_, err = env.pool.Exec(ctx, `INSERT INTO trip_looks (trip_id, look_date) VALUES ($1, $2)`, lisbon, jan(5))
	require.NoError(t, err)
	_, err = env.pool.Exec(ctx, `INSERT INTO trip_look_items (trip_id, look_date, item_id) VALUES ($1, $2, $3)`, lisbon, jan(5), env.item.ID)
	require.NoError(t, err)
	_, err = env.pool.Exec(ctx, `INSERT INTO trip_day_drafts (trip_id, day, outfit_id) VALUES ($1, $2, $3), ($1, $4, $5)`, lisbon, jan(6), outfit.ID, jan(7), otherOutfit.ID)
	require.NoError(t, err)
	rome := insertTrip(t, env.pool, ctx, tripRow{owner: env.owner, destination: "Rome", depart: jan(25), ret: jan(27)})
	_, err = env.pool.Exec(ctx, `INSERT INTO trip_items (trip_id, item_id) VALUES ($1, $2)`, rome, env.item.ID)
	require.NoError(t, err)

	svc := service.NewRepairService(service.NewRepairServiceInput{Store: env.repairs, Now: func() time.Time { return jan(1) }})

	tests := []struct {
		name        string
		from, until *time.Time
		want        []service.RepairConflict
	}{
		{
			name: "within range", until: toDate(2027, time.January, 6),
			want: []service.RepairConflict{
				{Date: toDate(2027, time.January, 2), Kind: "calendar", Label: "Sat 2 Jan · Office", URL: "/calendar?view=week&date=2027-01-02"},
				{Date: toDate(2027, time.January, 5), Kind: "trip_day", Label: "Tue 5 Jan · Lisbon", URL: fmt.Sprintf("/trips/%s", lisbon)},
				{Date: toDate(2027, time.January, 6), Kind: "trip_day", Label: "Wed 6 Jan · Lisbon", URL: fmt.Sprintf("/trips/%s", lisbon)},
				{Kind: "trip_bag", Label: "Packed for Lisbon (4–9 Jan)", URL: fmt.Sprintf("/trips/%s", lisbon)},
			},
		},
		{
			name: "open ended from a later day", from: toDate(2027, time.January, 10),
			want: []service.RepairConflict{
				{Date: toDate(2027, time.January, 20), Kind: "calendar", Label: "Wed 20 Jan · Weekend", URL: "/calendar?view=week&date=2027-01-20"},
				{Kind: "trip_bag", Label: "Packed for Rome (25–27 Jan)", URL: fmt.Sprintf("/trips/%s", rome)},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := svc.RepairConflicts(ctx, service.RepairConflictsInput{ItemID: env.item.ID, From: tt.from, Until: tt.until})

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestIntegrationRepairCalendarConflictsForItems(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	ctx := env.ctx
	q := db.New(env.pool)
	other := createItem(t, ctx, env.items, env.owner)
	unrelated := createItem(t, ctx, env.items, env.owner)
	office := createOutfitWith(t, ctx, q, env.owner, "Office", env.item.ID, other.ID)
	weekend := createOutfitWith(t, ctx, q, env.owner, "Weekend", unrelated.ID)
	jan := func(day int) time.Time { return *toDate(2027, time.January, day) }

	seedCalendarDay(t, env.pool, env.owner, office.ID, calendarDay{day: *toDate(2026, time.December, 31), status: service.OutfitDayPlanned})
	seedCalendarDay(t, env.pool, env.owner, office.ID, calendarDay{day: jan(2), status: service.OutfitDayPlanned})
	seedCalendarDay(t, env.pool, env.owner, office.ID, calendarDay{day: jan(3), status: service.OutfitDayWorn})
	seedCalendarDay(t, env.pool, env.owner, office.ID, calendarDay{day: jan(4), status: service.OutfitDayPlanned, swapped: []uuid.UUID{other.ID}})
	seedCalendarDay(t, env.pool, env.owner, weekend.ID, calendarDay{day: jan(5), status: service.OutfitDayPlanned, swapped: []uuid.UUID{env.item.ID}})
	in := service.RepairCalendarConflictsInput{ItemIDs: []uuid.UUID{env.item.ID, other.ID}, From: jan(1)}
	outsider := authContext(t.Context(), createUser(t, env.pool))

	tests := []struct {
		name string
		ctx  context.Context
		want []service.RepairCalendarConflictRow
	}{
		{
			name: "owner sees planned days for every item in one query",
			ctx:  ctx,
			want: []service.RepairCalendarConflictRow{
				{ItemID: env.item.ID, Date: jan(2), Name: "Office"},
				{ItemID: env.item.ID, Date: jan(5), Name: "Weekend"},
				{ItemID: other.ID, Date: jan(2), Name: "Office"},
				{ItemID: other.ID, Date: jan(4), Name: "Office"},
			},
		},
		{name: "another user sees nothing", ctx: outsider},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.repairs.ListRepairCalendarConflicts(tt.ctx, in)

			require.NoError(t, err)
			assert.ElementsMatch(t, tt.want, got)
		})
	}
}

func TestIntegrationSearchItems_AtRepair(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	other := createItem(t, env.ctx, env.items, env.owner)
	env.openRepair(t, nil)

	tests := []struct {
		name   string
		filter service.ItemFilter
		want   []uuid.UUID
	}{
		{name: "at repair only", filter: service.ItemFilter{AtRepair: true}, want: []uuid.UUID{env.item.ID}},
		{name: "everything", filter: service.ItemFilter{}, want: []uuid.UUID{other.ID, env.item.ID}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.items.SearchItems(env.ctx, tt.filter)

			require.NoError(t, err)
			ids := make([]uuid.UUID, 0, len(got))
			for _, item := range got {
				ids = append(ids, item.ID)
			}
			assert.ElementsMatch(t, tt.want, ids)
		})
	}
}

func TestIntegrationListTripDraftWardrobe(t *testing.T) {
	t.Parallel()

	env := newRepairEnv(t)
	env.openRepair(t, toDate(2026, time.December, 20))
	_, err := env.pool.Exec(env.ctx, `UPDATE items SET in_wash = true WHERE id = $1`, env.item.ID)
	require.NoError(t, err)

	got, err := store.NewTripStore(env.pool).ListTripDraftWardrobe(env.ctx, env.owner)

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.True(t, got[0].InWash)
	assert.True(t, got[0].AtRepair)
	assert.Equal(t, toDate(2026, time.December, 20), got[0].RepairDueOn)
}

type repairEnv struct {
	pool    *pgxpool.Pool
	ctx     context.Context
	owner   uuid.UUID
	items   *service.ItemService
	repairs *store.RepairStore
	item    service.Item
}

type repairState struct {
	atRepair  bool
	due, next *time.Time
}

type tripRow struct {
	owner       uuid.UUID
	destination string
	depart, ret time.Time
}

func newRepairEnv(t *testing.T) repairEnv {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	owner := createUser(t, pool)
	ctx := authContext(t.Context(), owner)
	items := gothreadstest.NewItemService(pool)
	return repairEnv{pool: pool, ctx: ctx, owner: owner, items: items, repairs: store.NewRepairStore(pool), item: createItem(t, ctx, items, owner)}
}

func (e repairEnv) openRepair(t *testing.T, due *time.Time) service.Repair {
	t.Helper()

	repair, err := e.repairs.CreateRepair(e.ctx, service.RepairWrite{ItemID: e.item.ID, Kind: "repair", Description: "Hem", DroppedOn: toDate(2026, time.December, 1), DueOn: due})
	require.NoError(t, err)
	return repair
}

func (e repairEnv) assertItem(t *testing.T, want repairState) {
	t.Helper()

	item, err := e.items.GetItem(e.ctx, e.item.ID)
	require.NoError(t, err)
	assert.Equal(t, want.atRepair, item.AtRepair, "at_repair")
	assert.Equal(t, want.due, item.RepairDueOn, "repair_due_on")
	assert.Equal(t, want.next, item.RepairNextDueOn, "repair_next_due_on")
}

func insertTrip(t *testing.T, pool *pgxpool.Pool, ctx context.Context, row tripRow) uuid.UUID {
	t.Helper()

	var id uuid.UUID
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO trips (user_id, destination, depart_on, return_on, bag) VALUES ($1, $2, $3, $4, 'carry_on') RETURNING id`,
		row.owner, row.destination, row.depart, row.ret).Scan(&id))
	return id
}

func toDate(y int, m time.Month, d int) *time.Time {
	day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &day
}

func longText(n int) string {
	out := make([]byte, n)
	for i := range out {
		out[i] = 'a'
	}
	return string(out)
}
