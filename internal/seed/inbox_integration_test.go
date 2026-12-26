//go:build integration

package seed

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestIntegrationSeedLoadInbox(t *testing.T) {
	t.Parallel()

	env := setupSeedTest(t)

	for _, run := range []string{"first load", "reload"} {
		t.Run(run, func(t *testing.T) {
			require.NoError(t, env.load(t))
			require.NoError(t, LoadInbox(t.Context(), LoadInboxInput{Pool: env.pool, Photos: env.photos, UserID: env.userID}))

			assert.Equal(t, len(Items)+len(Archived)+len(InboxItems), env.countForUser(t, "items", env.userID))
			assert.Equal(t, len(InboxInWash), env.scalar(t, "SELECT COUNT(*) FROM items WHERE user_id = $1 AND in_wash AND in_wash_since <= now() - interval '5 days'"))
			assert.Equal(t, 2, env.scalar(t, "SELECT COUNT(*) FROM items WHERE user_id = $1 AND acquired_on <= current_date - 30 AND wear_count = 0 AND archived_at IS NULL"))
			assert.Equal(t, 2, env.scalar(t, "SELECT COUNT(*) FROM items WHERE user_id = $1 AND acquired_on = current_date AND price_minor IS NOT NULL"))
			assert.Equal(t, InboxResole.WearsSince, env.scalar(t, `SELECT COUNT(*) FROM wear_history w JOIN items i ON i.id = w.item_id
				JOIN item_repairs r ON r.item_id = i.id AND r.kind = 'shoe_repair' AND r.done_on IS NOT NULL
				WHERE w.user_id = $1 AND i.name = 'Dark Brown Chelsea Boots' AND w.worn_on > r.done_on`))
			assert.Equal(t, 1, env.scalar(t, "SELECT COUNT(*) FROM items WHERE user_id = $1 AND name = 'Dark Brown Chelsea Boots' AND wear_count = (SELECT COUNT(*) FROM wear_history WHERE item_id = items.id)"))
			assert.Equal(t, 1, env.scalar(t, "SELECT COUNT(*) FROM outfit_days d JOIN outfit_day_occasions o ON o.entry_id = d.id JOIN occasions n ON n.id = o.occasion_id WHERE d.user_id = $1 AND d.status = 'planned' AND d.worn_on = current_date + 4 AND n.name = 'Smart'"))
			assert.Equal(t, 3, env.scalar(t, "SELECT COUNT(*) FROM wear_history w JOIN items i ON i.id = w.item_id WHERE w.user_id = $1 AND i.name = 'Navy Check Suit' AND w.worn_on > current_date - 90"))
			assert.Equal(t, countStates(service.InsightCleared), env.scalar(t, "SELECT COUNT(*) FROM insight_states WHERE user_id = $1 AND state = 'cleared'"))
			assert.Equal(t, countStates(service.InsightDismissed), env.scalar(t, "SELECT COUNT(*) FROM insight_states WHERE user_id = $1 AND state = 'dismissed'"))
			assert.Zero(t, env.scalar(t, "SELECT COUNT(*) FROM items WHERE user_id = $1 AND acquired_on IS NULL AND created_at > now() - interval '300 days'"))
		})
	}
}

func countStates(state string) int {
	n := 0
	for _, s := range InboxStates {
		if s.State == state {
			n++
		}
	}
	return n
}

func (e *seedTestEnv) scalar(t *testing.T, query string) int {
	t.Helper()

	var n int
	require.NoError(t, e.adminPool.QueryRow(t.Context(), query, e.userID).Scan(&n))
	return n
}
