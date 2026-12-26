package store_test

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
)

func TestIntegrationTasteStore_InsertAndRLS(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	taste := store.NewTasteStore(pool)
	userID, strangerID := createUser(t, pool), createUser(t, pool)
	ctx, strangerCtx := authContext(t.Context(), userID), authContext(t.Context(), strangerID)
	itemID := insertTasteItem(t, ctx, pool, userID)
	outfitID := insertTasteOutfit(t, ctx, pool, userID)
	strangerItemID := insertTasteItem(t, strangerCtx, pool, strangerID)

	err := taste.InsertTasteSignals(ctx, []service.TasteSignal{
		{Kind: service.TasteSwapOut, ItemID: itemID, OutfitID: outfitID, Weight: 1, Context: map[string]string{"day": "2026-12-24"}},
		{Kind: service.TasteRating, OutfitID: outfitID, Weight: -3},
		{Kind: service.TasteSwapIn, ItemID: strangerItemID, OutfitID: outfitID, Weight: 1},
	})
	require.NoError(t, err)

	tests := []struct {
		name string
		ctx  context.Context
		want []tasteRow
	}{
		{
			name: "owner sees own signals; refs to another user's item are skipped",
			ctx:  ctx,
			want: []tasteRow{
				{Kind: service.TasteRating, OutfitID: uuid.NullUUID{UUID: outfitID, Valid: true}, Weight: -3, Context: "{}", UserID: userID},
				{Kind: service.TasteSwapOut, ItemID: uuid.NullUUID{UUID: itemID, Valid: true}, OutfitID: uuid.NullUUID{UUID: outfitID, Valid: true}, Weight: 1, Context: `{"day": "2026-12-24"}`, UserID: userID},
			},
		},
		{name: "stranger sees nothing", ctx: strangerCtx, want: []tasteRow{}},
		{name: "anonymous sees nothing", ctx: t.Context(), want: []tasteRow{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, listTasteRows(t, tt.ctx, pool))
		})
	}
}

func TestIntegrationTasteStore_Prune(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	taste := store.NewTasteStore(pool)
	userA, userB := createUser(t, pool), createUser(t, pool)
	ctxA, ctxB := authContext(t.Context(), userA), authContext(t.Context(), userB)
	for _, ctx := range []context.Context{ctxA, ctxB} {
		require.NoError(t, taste.InsertTasteSignals(ctx, []service.TasteSignal{
			{Kind: service.TasteSkipSuggestion, Weight: 1},
			{Kind: service.TastePickSuggestion, Weight: 1},
		}))
	}
	ageSignals(t, ctxA, pool, service.TasteSkipSuggestion, "400 days")
	ageSignals(t, ctxB, pool, service.TasteSkipSuggestion, "366 days")
	ageSignals(t, ctxB, pool, service.TastePickSuggestion, "364 days")

	pruned, err := taste.PruneTasteSignals(t.Context())
	require.NoError(t, err)
	assert.Equal(t, int64(2), pruned)

	assert.Equal(t, []string{service.TastePickSuggestion}, tasteKinds(listTasteRows(t, ctxA, pool)))
	assert.Equal(t, []string{service.TastePickSuggestion}, tasteKinds(listTasteRows(t, ctxB, pool)))
}

type tasteRow struct {
	Kind     string
	ItemID   uuid.NullUUID
	OutfitID uuid.NullUUID
	Weight   int16
	Context  string
	UserID   uuid.UUID
}

func insertTasteItem(t *testing.T, ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID) uuid.UUID {
	t.Helper()

	var id uuid.UUID
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO items (user_id, name, category) VALUES ($1, 'Oxford shirt', 'Tops') RETURNING id`, userID).Scan(&id))
	return id
}

func insertTasteOutfit(t *testing.T, ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID) uuid.UUID {
	t.Helper()

	var id uuid.UUID
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO outfits (user_id, name) VALUES ($1, 'Office Monday') RETURNING id`, userID).Scan(&id))
	return id
}

func listTasteRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool) []tasteRow {
	t.Helper()

	rows, err := pool.Query(ctx, `SELECT kind, item_id, outfit_id, weight, context::text, user_id FROM taste_signals ORDER BY kind`)
	require.NoError(t, err)
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[tasteRow])
	require.NoError(t, err)
	return out
}

func ageSignals(t *testing.T, ctx context.Context, pool *pgxpool.Pool, kind, age string) {
	t.Helper()

	_, err := pool.Exec(ctx, `UPDATE taste_signals SET created_at = now() - $2::interval WHERE kind = $1`, kind, age)
	require.NoError(t, err)
}

func tasteKinds(rows []tasteRow) []string {
	kinds := make([]string, len(rows))
	for i, r := range rows {
		kinds[i] = r.Kind
	}
	return kinds
}
