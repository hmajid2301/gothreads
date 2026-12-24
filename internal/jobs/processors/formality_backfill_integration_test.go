package processors_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

func TestIntegrationJobEnqueuer_EnqueueFormalityBackfill(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	store, err := storequeue.New(pool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(pool, store)
	ctx, input := queueTestJob(t, pool)

	queued, err := enqueuer.EnqueueFormalityBackfill(ctx, service.EnqueueFormalityBackfillInput{Job: input})
	require.NoError(t, err)

	job := fetchStoredJob(t, ctx, pool, queued.RiverJobID)
	require.Equal(t, "ai", job.Queue)
	require.Equal(t, int16(1), job.MaxAttempts)
	envelope := decodeEnvelope(t, job.Args)
	require.Equal(t, service.FormalityBackfillJobKind, envelope.Kind)
	require.Equal(t, queued.ID.String(), envelope.Payload["job_id"])
}

func TestIntegrationFormalityBackfill_Process(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	queries := db.New(pool)
	jobStore := appstore.NewItemUploadStore(queries)
	items := gothreadstest.NewItemService(pool)
	svc := service.NewFormalityBackfillService(service.FormalityBackfillServiceInput{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Items:     appstore.NewFormalityStore(pool),
		Suggester: integrationFormalitySuggester{},
		Jobs:      jobStore,
	})
	processor := &jobprocessors.FormalityBackfill{Svc: svc}

	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	suit, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Navy Check Suit", Category: "Outerwear", OuterwearType: "Suit"})
	require.NoError(t, err)
	tee, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Grey Tee", Category: "Tops"})
	require.NoError(t, err)

	jobID := createProcessorJob(t, ctx, queries, userID, service.FormalityBackfillJobKind, "formality")
	require.NoError(t, processor.Process(ctx, mustJSON(t, jobpayloads.FormalityBackfillJob{JobID: jobID})))

	state, err := svc.Latest(ctx, userID)
	require.NoError(t, err)
	require.Equal(t, service.FormalityBackfillDone, state.Status)
	assert.ElementsMatch(t, []service.FormalitySuggestion{{ItemID: suit.ID, Formality: "smart"}, {ItemID: tee.ID}}, state.Suggestions)

	for _, id := range []any{suit.ID, tee.ID} {
		var formality *string
		require.NoError(t, gothreadstest.OwnerPool(t, pool).QueryRow(t.Context(), `SELECT formality FROM items WHERE id = $1`, id).Scan(&formality))
		assert.Nil(t, formality, "the job only suggests")
	}
}

type integrationFormalitySuggester struct{}

func (integrationFormalitySuggester) SuggestFormality(_ context.Context, items []ai.FormalityItem) (map[string]string, error) {
	out := map[string]string{}
	for _, item := range items {
		if item.Type == "Suit" {
			out[item.ID] = "smart"
		}
	}
	return out, nil
}
