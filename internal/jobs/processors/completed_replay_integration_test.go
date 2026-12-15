package processors_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationCompletedAIJobReplay(t *testing.T) {
	t.Parallel()
	pool := gothreadstest.NewDB(t)
	ctx, input := queueTestJob(t, pool)
	other := createProcessorUser(t, pool)
	otherCtx := identity.SetInContext(t.Context(), identity.User{UserID: other, IsAuthenticated: true})
	jobs := store.NewItemUploadStore(db.New(pool))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	outfits := service.NewOutfitService(logger, nil, nil, nil, nil, jobs, nil)
	wardrobe := service.NewWardrobeAnalysisService(service.WardrobeAnalysisServiceInput{Jobs: jobs})

	for _, tt := range []struct {
		kind    string
		process func(context.Context, json.RawMessage) error
	}{
		{service.OutfitSuggestJobKind, (&processors.OutfitSuggest{Svc: outfits}).Process},
		{service.OutfitRateJobKind, (&processors.OutfitRate{Svc: outfits}).Process},
		{service.WardrobeAnalyzeJobKind, (&processors.WardrobeAnalyze{Svc: wardrobe}).Process},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			input.Kind = tt.kind
			input.Status = service.JobStatusProcessing
			job, err := jobs.CreateJob(ctx, input)
			require.NoError(t, err)
			result := []byte(`{"saved":true}`)
			require.NoError(t, jobs.MarkJobCompleted(ctx, service.MarkJobCompletedInput{ID: job.ID, Result: result}))

			payload := mustJSON(t, map[string]uuid.UUID{"job_id": job.ID})
			require.NoError(t, tt.process(ctx, payload))
			after, err := jobs.GetJob(ctx, input.UserID, job.ID)
			require.NoError(t, err)
			require.Equal(t, service.JobStatusCompleted, after.Status)
			require.JSONEq(t, string(result), string(after.Result))
			require.ErrorIs(t, tt.process(otherCtx, payload), service.ErrNotFound)
			require.ErrorIs(t, tt.process(ctx, mustJSON(t, map[string]uuid.UUID{"job_id": uuid.Must(uuid.NewV7())})), service.ErrNotFound)
		})
	}
}
