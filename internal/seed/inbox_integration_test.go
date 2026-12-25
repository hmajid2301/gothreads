//go:build integration

package seed

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIntegrationSeedLoadInbox(t *testing.T) {
	t.Parallel()

	env := setupSeedTest(t)

	for _, run := range []string{"first load", "reload"} {
		t.Run(run, func(t *testing.T) {
			require.NoError(t, env.load(t))
			require.NoError(t, LoadInbox(t.Context(), env.pool, env.photos, env.userID))

			assert.Equal(t, len(Items)+len(Archived)+len(InboxItems), env.countForUser(t, "items", env.userID))
			assert.Equal(t, len(InboxInWash), env.scalar(t, "SELECT COUNT(*) FROM items WHERE user_id = $1 AND in_wash AND in_wash_since <= now() - interval '5 days'"))
			assert.Equal(t, len(InboxItems), env.scalar(t, "SELECT COUNT(*) FROM items WHERE user_id = $1 AND acquired_on <= current_date - 30 AND wear_count = 0 AND archived_at IS NULL"))
			assert.Equal(t, 1, env.scalar(t, "SELECT COUNT(*) FROM outfit_days WHERE user_id = $1 AND status = 'planned' AND worn_on = current_date + 4"))
			assert.Equal(t, len(InboxStates), env.scalar(t, "SELECT COUNT(*) FROM insight_states WHERE user_id = $1 AND state = 'cleared'"))
			assert.Zero(t, env.scalar(t, "SELECT COUNT(*) FROM items WHERE user_id = $1 AND acquired_on IS NULL AND created_at > now() - interval '300 days'"))
		})
	}
}

func (e *seedTestEnv) scalar(t *testing.T, query string) int {
	t.Helper()

	var n int
	require.NoError(t, e.adminPool.QueryRow(t.Context(), query, e.userID).Scan(&n))
	return n
}
