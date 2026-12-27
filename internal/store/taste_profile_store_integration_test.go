package store_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationTasteStore_SignalData(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	taste := store.NewTasteStore(pool)
	userID, strangerID := createUser(t, pool), createUser(t, pool)
	ctx, strangerCtx := authContext(t.Context(), userID), authContext(t.Context(), strangerID)
	shirt := insertTasteItemWith(t, ctx, pool, tasteItemRow{UserID: userID, Name: "Navy oxford shirt", Swatch: "Navy", Formality: "smart_casual"})
	chinos := insertTasteItemWith(t, ctx, pool, tasteItemRow{UserID: userID, Name: "Stone chinos", Swatch: "Beige"})
	unrelated := insertTasteItemWith(t, ctx, pool, tasteItemRow{UserID: userID, Name: "Grey hoodie", Swatch: "Grey"})
	outfitID := insertTasteOutfit(t, ctx, pool, userID)
	addOutfitItems(t, ctx, pool, outfitItemsRow{OutfitID: outfitID, ItemIDs: []uuid.UUID{shirt, chinos}})
	require.NoError(t, taste.InsertTasteSignals(ctx, []service.TasteSignal{
		{Kind: service.TasteSwapOut, ItemID: shirt, OutfitID: outfitID, Weight: 1},
		{Kind: service.TasteRating, OutfitID: outfitID, Weight: 3},
	}))
	require.NoError(t, taste.InsertTasteSignals(strangerCtx, []service.TasteSignal{{Kind: service.TasteSkipSuggestion, Weight: 1}}))

	data, err := taste.ListTasteSignalData(ctx)
	require.NoError(t, err)

	require.Len(t, data.Signals, 2)
	slices.SortFunc(data.Signals, func(a, b service.TasteSignalRow) int { return strings.Compare(a.Kind, b.Kind) })
	assert.Equal(t, service.TasteRating, data.Signals[0].Kind)
	assert.Equal(t, 3, data.Signals[0].Weight)
	assert.Equal(t, service.TasteSwapOut, data.Signals[1].Kind)
	assert.Equal(t, shirt, data.Signals[1].ItemID)
	assert.Equal(t, outfitID, data.Signals[1].OutfitID)
	assert.Equal(t, map[uuid.UUID]service.TasteItem{
		shirt:  {ID: shirt, Name: "Navy oxford shirt", Colour: "Navy", Formality: "smart_casual"},
		chinos: {ID: chinos, Name: "Stone chinos", Colour: "Beige"},
	}, data.Items)
	assert.NotContains(t, data.Items, unrelated)
	assert.Equal(t, map[uuid.UUID]service.TasteOutfit{
		outfitID: {ID: outfitID, Name: "Office Monday", ItemIDs: []uuid.UUID{shirt, chinos}},
	}, data.Outfits)

	stats, err := taste.GetTasteSignalStats(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, stats.Count)
	require.NotNil(t, stats.LatestAt)

	strangerStats, err := taste.GetTasteSignalStats(authContext(t.Context(), createUser(t, pool)))
	require.NoError(t, err)
	assert.Equal(t, service.TasteSignalStats{}, strangerStats)
}

func TestIntegrationTasteStore_ProfileLifecycle(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	taste := store.NewTasteStore(pool)
	userID, strangerID := createUser(t, pool), createUser(t, pool)
	ctx, strangerCtx := authContext(t.Context(), userID), authContext(t.Context(), strangerID)
	facts := service.TasteFacts{SkippedOutfits: []service.TasteCount{{Label: "Office Monday", Count: 3}}}
	require.NoError(t, taste.InsertTasteSignals(ctx, []service.TasteSignal{{Kind: service.TasteSkipSuggestion, Weight: 1}}))
	stats, err := taste.GetTasteSignalStats(ctx)
	require.NoError(t, err)
	require.NotNil(t, stats.LatestAt)
	latestAt := *stats.LatestAt

	empty, err := taste.GetTasteProfile(ctx)
	require.NoError(t, err)
	assert.Equal(t, service.TasteProfile{}, empty)

	generated, err := taste.SaveGeneratedTasteProfile(ctx, service.SaveGeneratedTasteInput{Summary: "- Prefers navy", Facts: facts, SignalCount: 7, LatestAt: latestAt})
	require.NoError(t, err)
	assert.Equal(t, "- Prefers navy", generated.Summary)
	assert.Empty(t, generated.PendingSummary)
	assert.Equal(t, facts, generated.Facts)
	assert.Equal(t, 7, generated.SignalCount)
	require.NotNil(t, generated.GeneratedAt)
	assert.Nil(t, generated.EditedAt)

	edited, err := taste.SaveTasteSummary(ctx, "- Likes navy\n- Avoids loafers")
	require.NoError(t, err)
	assert.Equal(t, "- Likes navy\n- Avoids loafers", edited.Summary)
	require.NotNil(t, edited.EditedAt)

	pending, err := taste.SaveGeneratedTasteProfile(ctx, service.SaveGeneratedTasteInput{Summary: "- Skips suits", Facts: facts, SignalCount: 9, LatestAt: latestAt})
	require.NoError(t, err)
	assert.Equal(t, "- Likes navy\n- Avoids loafers", pending.Summary, "an edited summary is never overwritten")
	assert.Equal(t, "- Skips suits", pending.PendingSummary)
	assert.Equal(t, 9, pending.SignalCount)

	again, err := taste.SaveGeneratedTasteProfile(ctx, service.SaveGeneratedTasteInput{Summary: "- Skips ties", Facts: facts, SignalCount: 10, LatestAt: latestAt})
	require.NoError(t, err)
	assert.Equal(t, "- Likes navy\n- Avoids loafers", again.Summary, "the edit survives later runs too")
	assert.Equal(t, "- Skips ties", again.PendingSummary)

	stranger, err := taste.GetTasteProfile(strangerCtx)
	require.NoError(t, err)
	assert.Equal(t, service.TasteProfile{}, stranger)
	accepted, err := taste.AcceptPendingTasteSummary(strangerCtx)
	require.NoError(t, err)
	assert.False(t, accepted)

	accepted, err = taste.AcceptPendingTasteSummary(ctx)
	require.NoError(t, err)
	assert.True(t, accepted)
	got, err := taste.GetTasteProfile(ctx)
	require.NoError(t, err)
	assert.Equal(t, "- Skips ties", got.Summary)
	assert.Empty(t, got.PendingSummary)
	assert.Nil(t, got.EditedAt)

	_, err = taste.SaveTasteSummary(ctx, "- Mine")
	require.NoError(t, err)
	_, err = taste.SaveGeneratedTasteProfile(ctx, service.SaveGeneratedTasteInput{Summary: "- Theirs", Facts: facts, SignalCount: 11, LatestAt: latestAt})
	require.NoError(t, err)
	dismissed, err := taste.DismissPendingTasteSummary(ctx)
	require.NoError(t, err)
	assert.True(t, dismissed)
	got, err = taste.GetTasteProfile(ctx)
	require.NoError(t, err)
	assert.Equal(t, "- Mine", got.Summary)
	assert.Empty(t, got.PendingSummary)
	dismissed, err = taste.DismissPendingTasteSummary(ctx)
	require.NoError(t, err)
	assert.False(t, dismissed)
}

func TestIntegrationTasteStore_GetTastePrompt(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	taste := store.NewTasteStore(pool)
	settings := store.NewSettingsStore(db.New(pool))
	userID, strangerID := createUser(t, pool), createUser(t, pool)
	ctx, strangerCtx := authContext(t.Context(), userID), authContext(t.Context(), strangerID)

	got, err := taste.GetTastePrompt(ctx)
	require.NoError(t, err)
	assert.Equal(t, service.TastePrompt{Enabled: true}, got, "no profile or settings row")

	_, err = taste.SaveTasteSummary(ctx, "- You lean towards navy")
	require.NoError(t, err)
	got, err = taste.GetTastePrompt(ctx)
	require.NoError(t, err)
	assert.Equal(t, service.TastePrompt{Summary: "- You lean towards navy", Enabled: true}, got)

	require.NoError(t, settings.SetTasteEnabled(ctx, userID, false))
	got, err = taste.GetTastePrompt(ctx)
	require.NoError(t, err)
	assert.Equal(t, service.TastePrompt{Summary: "- You lean towards navy"}, got)

	stranger, err := taste.GetTastePrompt(strangerCtx)
	require.NoError(t, err)
	assert.Equal(t, service.TastePrompt{Enabled: true}, stranger, "another user's profile and setting stay private")
}

func TestIntegrationTasteStore_SummaryLength(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	taste := store.NewTasteStore(pool)

	tests := []struct {
		name    string
		summary string
		wantErr bool
	}{
		{name: "accepts 1500 characters", summary: strings.Repeat("é", 1500)},
		{name: "rejects 1501 characters", summary: strings.Repeat("x", 1501), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := authContext(t.Context(), createUser(t, pool))

			got, err := taste.SaveTasteSummary(ctx, tt.summary)

			if !tt.wantErr {
				require.NoError(t, err)
				assert.Equal(t, tt.summary, got.Summary)
				return
			}
			assertCheckViolation(t, err, "taste_profiles_summary_check")
		})
	}
}

func TestIntegrationTasteStore_ForgetDuringRefresh(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	taste := store.NewTasteStore(pool)
	ctx := authContext(t.Context(), createUser(t, pool))
	require.NoError(t, taste.InsertTasteSignals(ctx, []service.TasteSignal{{Kind: service.TasteSkipSuggestion, Weight: 1}}))
	data, err := taste.ListTasteSignalData(ctx)
	require.NoError(t, err)
	require.Len(t, data.Signals, 1)

	require.NoError(t, taste.ForgetTaste(ctx))
	require.NoError(t, taste.InsertTasteSignals(ctx, []service.TasteSignal{{Kind: service.TasteSkipSuggestion, Weight: 1}}))
	_, err = taste.SaveGeneratedTasteProfile(ctx, service.SaveGeneratedTasteInput{
		Summary: "- Skips suits", SignalCount: 1, LatestAt: data.Signals[0].CreatedAt,
	})

	require.ErrorIs(t, err, service.ErrTasteSignalsForgotten)
	profile, err := taste.GetTasteProfile(ctx)
	require.NoError(t, err)
	assert.Equal(t, service.TasteProfile{}, profile)
}

func TestIntegrationTasteStore_Forget(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	taste := store.NewTasteStore(pool)
	userID, strangerID := createUser(t, pool), createUser(t, pool)
	ctx, strangerCtx := authContext(t.Context(), userID), authContext(t.Context(), strangerID)
	for _, u := range []struct {
		ctx context.Context
		id  uuid.UUID
	}{{ctx, userID}, {strangerCtx, strangerID}} {
		require.NoError(t, taste.InsertTasteSignals(u.ctx, []service.TasteSignal{{Kind: service.TasteSkipSuggestion, Weight: 1}}))
		_, err := taste.SaveTasteSummary(u.ctx, "- Likes navy")
		require.NoError(t, err)
		_, err = pool.Exec(u.ctx, `INSERT INTO jobs (user_id, kind, status) VALUES ($1, $2, 'processing')`, u.id, service.TasteProfileRefreshJobKind)
		require.NoError(t, err)
	}

	require.NoError(t, taste.ForgetTaste(ctx))

	stats, err := taste.GetTasteSignalStats(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, stats.Count)
	profile, err := taste.GetTasteProfile(ctx)
	require.NoError(t, err)
	assert.Equal(t, service.TasteProfile{}, profile)

	assert.True(t, tasteRefreshJobDismissed(t, ctx, pool, userID), "an in-flight refresh is dismissed")

	strangerStats, err := taste.GetTasteSignalStats(strangerCtx)
	require.NoError(t, err)
	assert.Equal(t, 1, strangerStats.Count)
	assert.False(t, tasteRefreshJobDismissed(t, strangerCtx, pool, strangerID))
	strangerProfile, err := taste.GetTasteProfile(strangerCtx)
	require.NoError(t, err)
	assert.Equal(t, "- Likes navy", strangerProfile.Summary)
}

type tasteItemRow struct {
	UserID    uuid.UUID
	Name      string
	Swatch    string
	Formality string
}

func insertTasteItemWith(t *testing.T, ctx context.Context, pool *pgxpool.Pool, row tasteItemRow) uuid.UUID {
	t.Helper()

	var id uuid.UUID
	require.NoError(t, pool.QueryRow(ctx,
		`INSERT INTO items (user_id, name, category, color_swatch, formality) VALUES ($1, $2, 'Tops', NULLIF($3, ''), NULLIF($4, '')) RETURNING id`,
		row.UserID, row.Name, row.Swatch, row.Formality,
	).Scan(&id))
	return id
}

type outfitItemsRow struct {
	OutfitID uuid.UUID
	ItemIDs  []uuid.UUID
}

func addOutfitItems(t *testing.T, ctx context.Context, pool *pgxpool.Pool, row outfitItemsRow) {
	t.Helper()

	for i, id := range row.ItemIDs {
		_, err := pool.Exec(ctx, `INSERT INTO outfit_items (outfit_id, item_id, position) VALUES ($1, $2, $3)`, row.OutfitID, id, i)
		require.NoError(t, err)
	}
}

func tasteRefreshJobDismissed(t *testing.T, ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID) bool {
	t.Helper()

	var dismissed bool
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT payload ? 'ai_dismissed' FROM jobs WHERE user_id = $1 AND kind = $2`, userID, service.TasteProfileRefreshJobKind,
	).Scan(&dismissed))
	return dismissed
}
