package store_test

import (
	"context"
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

func TestIntegrationOutfitManualRating(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	look := createOutfitWith(t, ctx, db.New(env.pool), userID, "Weekender", item.ID)
	draft := createOutfitWith(t, ctx, db.New(env.pool), userID, "Draft", item.ID)
	_, err := env.owner.Exec(t.Context(), `UPDATE outfits SET is_draft = true, manual_rating = 3 WHERE id = $1`, draft.ID)
	require.NoError(t, err)
	otherID := createUser(t, env.pool)
	otherCtx := authContext(t.Context(), otherID)
	svc := newOutfitService(env.pool)

	steps := []struct {
		name    string
		ctx     context.Context
		id      uuid.UUID
		score   *int
		wantErr error
		want    *int
	}{
		{name: "zero is stored", ctx: ctx, id: look.ID, score: ptr(0), want: ptr(0)},
		{name: "replace", ctx: ctx, id: look.ID, score: ptr(8), want: ptr(8)},
		{name: "below range", ctx: ctx, id: look.ID, score: ptr(-1), wantErr: service.ErrInvalidOutfitRating, want: ptr(8)},
		{name: "above range", ctx: ctx, id: look.ID, score: ptr(11), wantErr: service.ErrInvalidOutfitRating, want: ptr(8)},
		{name: "other owner", ctx: otherCtx, id: look.ID, score: ptr(2), wantErr: service.ErrOutfitNotFound, want: ptr(8)},
		{name: "clear", ctx: ctx, id: look.ID, want: nil},
		{name: "draft", ctx: ctx, id: draft.ID, score: ptr(9), wantErr: service.ErrOutfitNotFound},
	}
	for _, step := range steps {
		err := svc.SetManualRating(step.ctx, service.SetManualRatingInput{OutfitID: step.id, Score: step.score})

		if step.wantErr != nil {
			require.ErrorIs(t, err, step.wantErr, step.name)
		} else {
			require.NoError(t, err, step.name)
		}
		if step.id == draft.ID {
			assert.Equal(t, ptr(3), storedManualRating(t, env.owner, draft.ID), step.name)
			continue
		}
		assert.Equal(t, step.want, storedManualRating(t, env.owner, look.ID), step.name)
	}

	require.NoError(t, svc.SetManualRating(ctx, service.SetManualRatingInput{OutfitID: look.ID, Score: ptr(0)}))
	got, err := svc.GetOutfit(ctx, look.ID)
	require.NoError(t, err)
	assert.Equal(t, ptr(0), got.ManualRating)
}

func TestIntegrationOutfitAIRatingSummaries(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	item := createItem(t, ctx, env.items, userID)
	queries := db.New(env.pool)
	first := createOutfitWith(t, ctx, queries, userID, "First", item.ID)
	second := createOutfitWith(t, ctx, queries, userID, "Second", item.ID)
	unrated := createOutfitWith(t, ctx, queries, userID, "Unrated", item.ID)
	jobs := store.NewItemUploadStore(queries)

	completeRating(t, ctx, jobs, userID, first.ID, `{"score":4,"feedback":"Legacy v0"}`)
	completeRating(t, ctx, jobs, userID, first.ID, `{"v":1,"score":7,"feedback":"Sharp"}`)
	completeRating(t, ctx, jobs, userID, first.ID, `{"score":"high"}`)
	completeRating(t, ctx, jobs, userID, second.ID, `{"v":1,"score":6,"feedback":"Fine"}`)
	completeRating(t, ctx, jobs, userID, second.ID, `{"v":1,"score":0,"feedback":"Unable to rate outfit"}`)
	completeRating(t, ctx, jobs, userID, second.ID, `{"v":1,"score":12,"feedback":"Out of range"}`)
	_, err := jobs.CreateJob(ctx, service.CreateJobInput{UserID: userID, Kind: service.OutfitRateJobKind, Status: "failed", Payload: []byte(`{}`), ResourceType: "outfit", ResourceID: second.ID})
	require.NoError(t, err)
	svc := service.NewOutfitService(nil, queries, nil, nil, nil, jobs, nil)

	got, err := svc.FilterOutfits(ctx, service.OutfitFilter{Ratings: true})

	require.NoError(t, err)
	scores := map[uuid.UUID]*int{}
	for _, o := range got {
		scores[o.ID] = o.AIRatingScore
	}
	assert.Equal(t, map[uuid.UUID]*int{first.ID: ptr(7), second.ID: ptr(6), unrated.ID: nil}, scores)
}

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

func TestIntegrationOutfitService_CountOutfitWornDaysByMonth(t *testing.T) {
	t.Parallel()

	env := setupWearStore(t)
	queries := db.New(env.pool)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	shirt := createItem(t, ctx, env.items, userID)
	work := createOutfitWith(t, ctx, queries, userID, "Work", shirt.ID)

	march := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	for _, day := range []time.Time{march, march.AddDate(0, 0, 1), march.AddDate(0, 1, 0)} {
		_, err := env.wear.SetOutfitDay(ctx, worn(day, work.ID))
		require.NoError(t, err)
	}
	_, err := env.wear.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: march.AddDate(0, 0, 2), OutfitID: work.ID, Status: service.OutfitDayPlanned})
	require.NoError(t, err)

	rows, err := queries.CountOutfitWornDaysByMonth(ctx)
	require.NoError(t, err)

	got := map[string]int32{}
	for _, row := range rows {
		assert.Equal(t, work.ID, row.OutfitID)
		got[row.Month.Time.Format(time.DateOnly)] = row.WornDays
	}
	assert.Equal(t, map[string]int32{"2026-03-01": 2, "2026-04-01": 1}, got)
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
		tags []string
		want []uuid.UUID
	}{
		{name: "no tag lists all", want: []uuid.UUID{office.ID, gym.ID, plain.ID}},
		{name: "filters by tag", tags: []string{"rainy"}, want: []uuid.UUID{office.ID}},
		{name: "shared tag", tags: []string{"work"}, want: []uuid.UUID{office.ID, gym.ID}},
		{name: "unknown tag", tags: []string{"travel"}, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := outfits.FilterOutfits(ctx, service.OutfitFilter{Tags: tt.tags})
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
	_, err = env.shares.CreateShareLink(env.ownerCtx, service.CreateShareLinkParams{UserID: env.ownerID, Token: "one", OutfitID: &outfitID})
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

func storedManualRating(t *testing.T, pool *pgxpool.Pool, outfitID uuid.UUID) *int {
	t.Helper()

	var score *int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT manual_rating FROM outfits WHERE id = $1`, outfitID).Scan(&score))
	return score
}

func completeRating(t *testing.T, ctx context.Context, jobs *store.ItemUploadStore, userID, outfitID uuid.UUID, result string) {
	t.Helper()

	job, err := jobs.CreateJob(ctx, service.CreateJobInput{UserID: userID, Kind: service.OutfitRateJobKind, Status: "queued", Payload: []byte(`{}`), ResourceType: "outfit", ResourceID: outfitID})
	require.NoError(t, err)
	require.NoError(t, jobs.MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: job.ID, Result: []byte(result), ResourceType: "outfit", ResourceID: outfitID}))
}

func ptr[T any](v T) *T {
	return &v
}
