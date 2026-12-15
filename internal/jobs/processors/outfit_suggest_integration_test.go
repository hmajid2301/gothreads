package processors_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationOutfitSuggest_Process(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	queries := db.New(pool)
	itemUploadStore := appstore.NewItemUploadStore(queries)
	itemService := service.NewItemService(service.NewItemServiceInput{
		Logger:       logger,
		Queries:      queries,
		Transactions: appstore.NewItemTransactions(pool),
		Uploads:      itemUploadStore,
	})
	outfitService := service.NewOutfitService(logger, queries, itemService, integrationOutfitSuggester{}, integrationOutfitRater{}, itemUploadStore, nil)
	processor := &jobprocessors.OutfitSuggest{Svc: outfitService}

	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})

	_, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{Name: "Oxford Shirt", Category: "Tops"})
	require.NoError(t, err)
	_, err = itemService.CreateItem(ctx, userID, service.CreateItemInput{Name: "Chinos", Category: "Bottoms"})
	require.NoError(t, err)

	jobID := createProcessorJob(t, ctx, queries, userID, service.OutfitSuggestJobKind, "date night")
	raw := mustJSON(t, jobpayloads.OutfitSuggestJob{JobID: jobID, Tags: []string{"date night"}})

	err = processor.Process(ctx, raw)
	require.NoError(t, err)

	job := fetchProcessorJob(t, ctx, pool, jobID)
	require.Equal(t, string(db.JobStatusCompleted), job.Status)

	var result ai.OutfitSuggestion
	require.NoError(t, json.Unmarshal(job.Result, &result))
	require.Equal(t, "date night Fit", result.Name)
	require.Equal(t, "Picked for date night", result.Description)
	require.Equal(t, "Works well together", result.Reasoning)
	require.Len(t, result.Items, 2)
	names := []string{result.Items[0].Name, result.Items[1].Name}
	require.Contains(t, names, "Oxford Shirt")
	require.Contains(t, names, "Chinos")
}

func TestIntegrationOutfitSuggest_ProcessEmptySuggestionCancels(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	queries := db.New(pool)
	itemUploadStore := appstore.NewItemUploadStore(queries)
	itemService := service.NewItemService(service.NewItemServiceInput{Logger: logger, Queries: queries})
	outfitService := service.NewOutfitService(logger, queries, itemService, emptyOutfitSuggester{}, integrationOutfitRater{}, itemUploadStore, nil)
	processor := &jobprocessors.OutfitSuggest{Svc: outfitService}

	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	jobID := createProcessorJob(t, ctx, queries, userID, service.OutfitSuggestJobKind, "casual")

	err := processor.Process(ctx, mustJSON(t, jobpayloads.OutfitSuggestJob{JobID: jobID}))

	var cancelErr *rivertype.JobCancelError
	require.ErrorAs(t, err, &cancelErr)
	require.ErrorIs(t, err, service.ErrEmptySuggestion)
	job := fetchProcessorJob(t, ctx, pool, jobID)
	require.Equal(t, string(db.JobStatusFailed), job.Status)
}

func TestIntegrationOutfitSuggest_ProcessKeepsPickedItems(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	queries := db.New(pool)
	itemUploadStore := appstore.NewItemUploadStore(queries)
	itemService := service.NewItemService(service.NewItemServiceInput{
		Logger:       logger,
		Queries:      queries,
		Transactions: appstore.NewItemTransactions(pool),
		Uploads:      itemUploadStore,
	})
	outfitService := service.NewOutfitService(logger, queries, itemService, emptyOutfitSuggester{}, integrationOutfitRater{}, itemUploadStore, nil)
	processor := &jobprocessors.OutfitSuggest{Svc: outfitService}

	otherID := createProcessorUser(t, pool)
	otherCtx := identity.SetInContext(t.Context(), identity.User{UserID: otherID, IsAuthenticated: true})
	foreign, err := itemService.CreateItem(otherCtx, otherID, service.CreateItemInput{Name: "Someone Else's Coat", Category: "Outerwear"})
	require.NoError(t, err)

	userID := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	shirt, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{Name: "Oxford Shirt", Category: "Tops"})
	require.NoError(t, err)
	chinos, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{Name: "Chinos", Category: "Bottoms"})
	require.NoError(t, err)

	jobID := createProcessorJob(t, ctx, queries, userID, service.OutfitSuggestJobKind, "casual")
	raw := mustJSON(t, jobpayloads.OutfitSuggestJob{JobID: jobID, KeepItemIDs: []uuid.UUID{shirt.ID, foreign.ID, chinos.ID}})

	require.NoError(t, processor.Process(ctx, raw))

	job := fetchProcessorJob(t, ctx, pool, jobID)
	require.Equal(t, string(db.JobStatusCompleted), job.Status)

	var result ai.OutfitSuggestion
	require.NoError(t, json.Unmarshal(job.Result, &result))
	ids := make([]string, len(result.Items))
	for i, item := range result.Items {
		ids[i] = item.ID
	}
	require.Equal(t, []string{shirt.ID.String(), chinos.ID.String()}, ids)
}

func TestIntegrationOutfitSuggest_ProcessInvalidPayload(t *testing.T) {
	t.Parallel()

	processor := &jobprocessors.OutfitSuggest{Svc: &service.OutfitService{}}

	err := processor.Process(t.Context(), json.RawMessage(`{"job_id":`))
	require.Error(t, err)
	require.ErrorContains(t, err, "failed to unmarshal outfit suggest payload")
}

type emptyOutfitSuggester struct{}

func (emptyOutfitSuggester) SuggestOutfit(_ context.Context, _ ai.SuggestOutfitInput) (ai.OutfitSuggestion, error) {
	return ai.OutfitSuggestion{Name: "Nothing fits"}, nil
}
