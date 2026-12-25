package store_test

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationInsightStateStore(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	snoozedOn := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	states := service.NewInsightStateService(store.NewInsightStateStore(pool)).WithNow(func() time.Time { return snoozedOn })
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	strangerID := createUser(t, pool)
	strangerCtx := authContext(t.Context(), strangerID)
	yesterday := clock.Today(t.Context()).AddDate(0, 0, -1)

	first, err := states.Set(ctx, service.SetInsightStateInput{Key: "never_worn:a", State: service.InsightCleared, Action: "styled"})
	require.NoError(t, err)
	assert.Equal(t, "never_worn", first.Rule)
	assert.Equal(t, "styled", first.Action)
	assert.Nil(t, first.SnoozeUntil)
	_, err = states.Set(ctx, service.SetInsightStateInput{Key: "spend_spike:2026-12", State: service.InsightDismissed})
	require.NoError(t, err)
	snoozed, err := states.Set(ctx, service.SetInsightStateInput{Key: "high_cpw:b:2026-12", State: service.InsightSnoozed})
	require.NoError(t, err)
	require.NotNil(t, snoozed.SnoozeUntil)
	assert.Equal(t, "2027-01-01", snoozed.SnoozeUntil.Format(time.DateOnly))

	tests := []struct {
		name  string
		today time.Time
		want  map[string]bool
	}{
		{
			name:  "snoozed before snooze_until",
			today: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
			want:  map[string]bool{"never_worn:a": true, "spend_spike:2026-12": true, "high_cpw:b:2026-12": true},
		},
		{
			name:  "snooze ends on snooze_until",
			today: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
			want:  map[string]bool{"never_worn:a": true, "spend_spike:2026-12": true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := states.Suppressed(ctx, tt.today)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	changed, err := states.Set(ctx, service.SetInsightStateInput{Key: "never_worn:a", State: service.InsightDismissed})
	require.NoError(t, err)
	assert.Equal(t, service.InsightDismissed, changed.State)
	assert.Empty(t, changed.Action)
	assert.True(t, first.CreatedAt.Equal(changed.CreatedAt), "an update keeps created_at")
	assert.False(t, changed.UpdatedAt.Before(first.UpdatedAt))

	_, err = states.Set(ctx, service.SetInsightStateInput{Key: "stuck_wash:2026-12-20", State: service.InsightCleared, Action: "marked_washed"})
	require.NoError(t, err)
	cleared, err := states.ClearedSince(ctx, yesterday)
	require.NoError(t, err)
	require.Len(t, cleared, 1)
	assert.Equal(t, "stuck_wash:2026-12-20", cleared[0].Key)
	assert.Equal(t, "marked_washed", cleared[0].Action)
	later, err := states.ClearedSince(ctx, yesterday.AddDate(0, 0, 3))
	require.NoError(t, err)
	assert.Empty(t, later)

	theirs, err := states.Suppressed(strangerCtx, yesterday)
	require.NoError(t, err)
	assert.Empty(t, theirs, "RLS hides other users' states")
	_, err = states.Set(strangerCtx, service.SetInsightStateInput{Key: "never_worn:a", State: service.InsightCleared})
	require.NoError(t, err)
	require.NoError(t, states.Undo(strangerCtx, "spend_spike:2026-12"))
	require.NoError(t, states.Undo(strangerCtx, "stuck_wash:2026-12-20"))

	theirCleared, err := states.ClearedSince(strangerCtx, yesterday)
	require.NoError(t, err)
	require.Len(t, theirCleared, 1)
	assert.Equal(t, "never_worn:a", theirCleared[0].Key)
	mine, err := states.Suppressed(ctx, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"never_worn:a": true, "spend_spike:2026-12": true, "stuck_wash:2026-12-20": true}, mine,
		"a stranger's writes don't touch the owner's rows")

	require.NoError(t, states.Undo(ctx, "stuck_wash:2026-12-20"))

	cleared, err = states.ClearedSince(ctx, yesterday)
	require.NoError(t, err)
	assert.Empty(t, cleared)
}

func TestIntegrationInsightStateChecks(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	queries := db.New(pool)
	until := pgtype.Date{Time: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), Valid: true}

	tests := []struct {
		name    string
		params  db.UpsertInsightStateParams
		wantErr bool
	}{
		{name: "valid snooze", params: db.UpsertInsightStateParams{InsightKey: "never_worn:a", Rule: "never_worn", State: "snoozed", SnoozeUntil: until}},
		{name: "snoozed without a date", params: db.UpsertInsightStateParams{InsightKey: "never_worn:b", Rule: "never_worn", State: "snoozed"}, wantErr: true},
		{name: "cleared with a date", params: db.UpsertInsightStateParams{InsightKey: "never_worn:c", Rule: "never_worn", State: "cleared", SnoozeUntil: until}, wantErr: true},
		{name: "unknown state", params: db.UpsertInsightStateParams{InsightKey: "never_worn:d", Rule: "never_worn", State: "hidden"}, wantErr: true},
		{name: "rule not the key prefix", params: db.UpsertInsightStateParams{InsightKey: "never_worn:e", Rule: "high_cpw", State: "cleared"}, wantErr: true},
		{name: "key too long", params: db.UpsertInsightStateParams{InsightKey: "never_worn:" + strings.Repeat("x", 190), Rule: "never_worn", State: "cleared"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := queries.UpsertInsightState(ctx, tt.params)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}
