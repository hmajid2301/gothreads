package store_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationOutfitService_WearStats(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)
	outfits := newOutfitService(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, queries, userID, "Work", shirt.ID)
	gym := createOutfitWith(t, ctx, queries, userID, "Gym", shirt.ID)
	never := createOutfitWith(t, ctx, queries, userID, "Never", shirt.ID)

	first := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	last := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	_, err := env.wear.SetOutfitDay(ctx, worn(first, work.ID))
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, worn(last, work.ID))
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: last.AddDate(0, 0, 5), OutfitID: work.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, worn(first.AddDate(0, 0, 1), gym.ID))
	require.NoError(t, err)

	tests := []struct {
		name      string
		outfitID  uuid.UUID
		wantCount int
		wantLast  time.Time
	}{
		{name: "planned days do not count", outfitID: work.ID, wantCount: 2, wantLast: last},
		{name: "one wear", outfitID: gym.ID, wantCount: 1, wantLast: first.AddDate(0, 0, 1)},
		{name: "never worn", outfitID: never.ID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outfit, err := outfits.GetOutfit(ctx, tt.outfitID)
			require.NoError(t, err)
			assert.Equal(t, tt.wantCount, outfit.WornCount)
			assert.True(t, tt.wantLast.Equal(outfit.LastWorn), "last worn %s, want %s", outfit.LastWorn, tt.wantLast)
		})
	}
}

func TestIntegrationOutfitService_ListOutfitWearStats(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, queries, userID, "Work", shirt.ID)
	gym := createOutfitWith(t, ctx, queries, userID, "Gym", shirt.ID)
	never := createOutfitWith(t, ctx, queries, userID, "Never", shirt.ID)

	first := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	last := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	_, err := env.wear.SetOutfitDay(ctx, worn(first, work.ID))
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, worn(last, work.ID))
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: last.AddDate(0, 0, 5), OutfitID: work.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)
	_, err = env.wear.SetOutfitDay(ctx, worn(first.AddDate(0, 0, 1), gym.ID))
	require.NoError(t, err)

	rows, err := queries.ListOutfitWearStats(ctx)
	require.NoError(t, err)
	assert.Len(t, rows, 2)

	stats := make(map[uuid.UUID]db.ListOutfitWearStatsRow, len(rows))
	for _, row := range rows {
		stats[row.OutfitID] = row
	}

	tests := []struct {
		name      string
		outfitID  uuid.UUID
		wantCount int32
		wantLast  time.Time
	}{
		{name: "planned days do not count", outfitID: work.ID, wantCount: 2, wantLast: last},
		{name: "one wear", outfitID: gym.ID, wantCount: 1, wantLast: first.AddDate(0, 0, 1)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row, ok := stats[tt.outfitID]
			require.True(t, ok)
			assert.Equal(t, tt.wantCount, row.WornCount)
			assert.True(t, row.LastWorn.Valid)
			assert.True(t, row.LastWorn.Time.Equal(tt.wantLast), "last worn %s, want %s", row.LastWorn.Time, tt.wantLast)
		})
	}

	assert.NotContains(t, stats, never.ID, "never-worn outfits have no row")
}

func TestIntegrationOutfitService_Tags(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	outfits := newOutfitService(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt := createItem(t, ctx, env.items, userID)

	office, err := outfits.CreateOutfit(ctx, userID, service.CreateOutfitInput{Name: "Office", Tags: []string{"work", "rainy"}, ItemIDs: []uuid.UUID{shirt.ID}})
	require.NoError(t, err)
	assert.Equal(t, []string{"rainy", "work"}, office.Tags)
	gym, err := outfits.CreateOutfit(ctx, userID, service.CreateOutfitInput{Name: "Gym", Tags: []string{"work"}, ItemIDs: []uuid.UUID{shirt.ID}})
	require.NoError(t, err)
	plain, err := outfits.CreateOutfit(ctx, userID, service.CreateOutfitInput{Name: "Plain", ItemIDs: []uuid.UUID{shirt.ID}})
	require.NoError(t, err)
	assert.Empty(t, plain.Tags)

	_, err = env.pool.Exec(t.Context(), "INSERT INTO outfit_tags (user_id, outfit_id, tag) VALUES ($1, $2, 'Work')", userID, plain.ID)
	require.Error(t, err, "uppercase tags violate the CHECK constraint")

	tests := []struct {
		name string
		tag  string
		want []uuid.UUID
	}{
		{name: "no tag lists all", tag: "", want: []uuid.UUID{office.ID, gym.ID, plain.ID}},
		{name: "filters by tag", tag: "rainy", want: []uuid.UUID{office.ID}},
		{name: "shared tag", tag: "work", want: []uuid.UUID{office.ID, gym.ID}},
		{name: "unknown tag", tag: "travel", want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := outfits.FilterOutfits(ctx, service.OutfitFilter{Tag: tt.tag})
			require.NoError(t, err)
			assert.ElementsMatch(t, tt.want, outfitIDs(got))
			for _, o := range got {
				if o.ID == office.ID {
					assert.Equal(t, []string{"rainy", "work"}, o.Tags)
				}
			}
		})
	}

	counts, err := outfits.ListTagCounts(ctx)
	require.NoError(t, err)
	assert.Equal(t, []service.TagCount{{Tag: "work", N: 2}, {Tag: "rainy", N: 1}}, counts)

	updated, err := outfits.UpdateOutfit(ctx, office.ID, service.CreateOutfitInput{Name: "Office", Tags: []string{"work"}, ItemIDs: []uuid.UUID{shirt.ID}})
	require.NoError(t, err)
	assert.Equal(t, []string{"work"}, updated.Tags, "saving with fewer tags drops the others")

	updated, err = outfits.UpdateOutfit(ctx, gym.ID, service.CreateOutfitInput{Name: "Gym", ItemIDs: []uuid.UUID{shirt.ID}})
	require.NoError(t, err)
	assert.Empty(t, updated.Tags, "saving without tags clears them")

	got, err := outfits.GetOutfit(ctx, office.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"work"}, got.Tags)
}

func TestIntegrationOutfitTags_RLS(t *testing.T) {
	t.Parallel()

	env := setupShareRLS(t)
	_, err := env.outfits.UpdateOutfit(env.ownerCtx, env.outfit.ID, service.CreateOutfitInput{Name: env.outfit.Name, Tags: []string{"weekend"}, ItemIDs: []uuid.UUID{env.item.ID}})
	require.NoError(t, err)
	other, err := env.outfits.CreateOutfit(env.ownerCtx, env.ownerID, service.CreateOutfitInput{Name: "Office", Tags: []string{"work"}, ItemIDs: []uuid.UUID{env.item.ID}})
	require.NoError(t, err)

	stranger := authContext(t.Context(), createUser(t, env.pool))
	strangerCounts, err := env.outfits.ListTagCounts(stranger)
	require.NoError(t, err)
	assert.Empty(t, strangerCounts, "another user sees no tags")

	outfitID := env.outfit.ID
	_, err = env.shares.CreateShareLink(env.ownerCtx, service.CreateShareLinkParams{UserID: env.ownerID, TokenHash: service.HashShareToken("one"), OutfitID: &outfitID})
	require.NoError(t, err)

	tests := []struct {
		name  string
		token string
		want  []service.TagCount
	}{
		{name: "outfit link sees only that outfit's tags", token: "one", want: []service.TagCount{{Tag: "weekend", N: 1}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := env.outfits.ListTagCounts(shareContext(t.Context(), tt.token))
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	_, err = env.outfits.GetOutfit(shareContext(t.Context(), "one"), other.ID)
	require.ErrorIs(t, err, service.ErrOutfitNotFound)
}

func TestIntegrationMigration_OccasionToTags(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))
	gothreadstest.MigrateDownTo(t, pool, 20261211000005)

	userID := createUser(t, pool)
	var dinnerID, plainID uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(), "INSERT INTO outfits (user_id, name, occasion) VALUES ($1, 'Dinner', 'Date Night') RETURNING id", userID).Scan(&dinnerID))
	require.NoError(t, pool.QueryRow(t.Context(), "INSERT INTO outfits (user_id, name) VALUES ($1, 'Plain') RETURNING id", userID).Scan(&plainID))

	gothreadstest.MigrateUpTo(t, pool, 20261211000006)
	assert.Equal(t, []string{"date night"}, rawTags(t, pool, dinnerID))
	assert.Empty(t, rawTags(t, pool, plainID))

	_, err := pool.Exec(t.Context(), "INSERT INTO outfit_tags (user_id, outfit_id, tag) VALUES ($1, $2, 'my own tag')", userID, plainID)
	require.NoError(t, err)

	gothreadstest.MigrateDownTo(t, pool, 20261211000005)
	var dinner, plain *string
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT occasion FROM outfits WHERE id = $1", dinnerID).Scan(&dinner))
	require.NoError(t, pool.QueryRow(t.Context(), "SELECT occasion FROM outfits WHERE id = $1", plainID).Scan(&plain))
	require.NotNil(t, dinner)
	assert.Equal(t, "Date Night", *dinner)
	assert.Nil(t, plain, "a tag outside the old occasions is dropped on the way down")
}

func newOutfitService(pool *pgxpool.Pool) *service.OutfitService {
	return service.NewOutfitService(nil, db.New(pool), nil, nil, nil, nil, nil).
		WithDraftWriter(store.NewOutfitDraftWriter(pool))
}

func outfitIDs(outfits []service.Outfit) []uuid.UUID {
	ids := make([]uuid.UUID, len(outfits))
	for i, o := range outfits {
		ids[i] = o.ID
	}
	return ids
}

func rawTags(t *testing.T, pool *pgxpool.Pool, outfitID uuid.UUID) []string {
	t.Helper()

	rows, err := pool.Query(t.Context(), "SELECT tag FROM outfit_tags WHERE outfit_id = $1 ORDER BY tag", outfitID)
	require.NoError(t, err)
	tags, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return tags
}
