package processors_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/store/queue"
)

func TestIntegrationSuggestJobsStoreTheZone(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		kind    string
		enqueue func(t *testing.T, enqueuer *processors.JobEnqueuer, in service.CreateJobInput)
	}{
		{
			name: "outfit suggest",
			kind: service.OutfitSuggestJobKind,
			enqueue: func(t *testing.T, enqueuer *processors.JobEnqueuer, in service.CreateJobInput) {
				_, err := enqueuer.EnqueueOutfitSuggest(zoneContext(t, in), service.EnqueueOutfitSuggestInput{Job: in})
				require.NoError(t, err)
			},
		},
		{
			name: "trip suggest",
			kind: service.TripSuggestJobKind,
			enqueue: func(t *testing.T, enqueuer *processors.JobEnqueuer, in service.CreateJobInput) {
				_, err := enqueuer.EnqueueTripSuggest(zoneContext(t, in), service.EnqueueTripSuggestInput{Job: in})
				require.NoError(t, err)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool := gothreadstest.NewDB(t)
			queueStore, err := queue.New(pool)
			require.NoError(t, err)
			owner := createProcessorUser(t, pool)

			tt.enqueue(t, processors.NewJobEnqueuer(pool, queueStore), service.CreateJobInput{UserID: owner, Label: "Suggest", Payload: []byte(`{}`)})

			var timezone string
			require.NoError(t, gothreadstest.OwnerPool(t, pool).QueryRow(t.Context(),
				`SELECT args->'payload'->>'timezone' FROM river_job WHERE args->>'kind' = $1`, tt.kind).Scan(&timezone))
			assert.Equal(t, "Pacific/Auckland", timezone)
		})
	}
}

func zoneContext(t *testing.T, in service.CreateJobInput) context.Context {
	t.Helper()

	ctx := identity.SetInContext(t.Context(), identity.User{UserID: in.UserID, IsAuthenticated: true})
	return clock.WithLocation(ctx, clock.Resolve("Pacific/Auckland"))
}
