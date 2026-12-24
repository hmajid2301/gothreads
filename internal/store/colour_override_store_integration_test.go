package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/service/outfitformula"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationColourOverrideStore(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	overrides := service.NewColourOverrideService(store.NewColourOverrideStore(pool))
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	otherID := createUser(t, pool)
	otherCtx := authContext(t.Context(), otherID)

	_, err := overrides.Set(ctx, service.SetColourOverrideInput{UserID: userID, A: "Navy", B: "Black", Verdict: "fine"})
	require.NoError(t, err)
	_, err = overrides.Set(ctx, service.SetColourOverrideInput{UserID: userID, A: "Red", B: "Green", Verdict: "fine"})
	require.NoError(t, err)
	_, err = overrides.Set(ctx, service.SetColourOverrideInput{UserID: userID, A: "Black", B: "Navy", Verdict: "clash"})
	require.NoError(t, err)

	got, err := overrides.List(ctx)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, []string{"Black", "Navy", "clash"}, []string{got[0].A, got[0].B, got[0].Verdict})
	assert.Equal(t, outfitformula.LevelOK, got[0].Default)
	assert.Equal(t, []string{"Green", "Red", "fine"}, []string{got[1].A, got[1].B, got[1].Verdict})
	assert.False(t, got[0].CreatedAt.IsZero())

	other, err := overrides.List(otherCtx)
	require.NoError(t, err)
	assert.Empty(t, other)
	require.NoError(t, overrides.Remove(otherCtx, "Black", "Navy"))
	_, err = overrides.Set(otherCtx, service.SetColourOverrideInput{UserID: userID, A: "Green", B: "Red", Verdict: "clash"})
	require.Error(t, err)

	require.NoError(t, overrides.Remove(ctx, "Navy", "Black"))
	require.NoError(t, overrides.Remove(ctx, "Navy", "Black"))
	got, err = overrides.List(ctx)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "fine", got[0].Verdict)
}

func TestIntegrationColourOverrideChecks(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	queries := db.New(pool)

	tests := []struct {
		name    string
		params  db.UpsertColourOverrideParams
		wantErr bool
	}{
		{name: "valid pair", params: db.UpsertColourOverrideParams{SwatchA: "Light blue", SwatchB: "Pattern", Verdict: "clash"}},
		{name: "unknown swatch a", params: db.UpsertColourOverrideParams{SwatchA: "Teal", SwatchB: "Navy", Verdict: "fine"}, wantErr: true},
		{name: "unknown swatch b", params: db.UpsertColourOverrideParams{SwatchA: "Navy", SwatchB: "teal", Verdict: "fine"}, wantErr: true},
		{name: "pattern pair", params: db.UpsertColourOverrideParams{SwatchA: "Pattern", SwatchB: "Stripes", Verdict: "fine"}, wantErr: true},
		{name: "same pattern", params: db.UpsertColourOverrideParams{SwatchA: "Stripes", SwatchB: "Stripes", Verdict: "fine"}, wantErr: true},
		{name: "bad verdict", params: db.UpsertColourOverrideParams{SwatchA: "Navy", SwatchB: "Navy", Verdict: "ok"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.params.UserID = userID

			err := queries.UpsertColourOverride(ctx, tt.params)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}
