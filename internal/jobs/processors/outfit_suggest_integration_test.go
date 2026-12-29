package processors_test

import (
	"context"
	"encoding/json"
	"fmt"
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
		Objects:      appstore.NewUploadObjectStore(pool),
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

func TestIntegrationOutfitSuggest_BriefCanReuseEligibleSavedLook(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	queries := db.New(pool)
	logger := slog.New(slog.DiscardHandler)
	items := gothreadstest.NewItemService(pool)
	jobs := appstore.NewItemUploadStore(queries)
	owner := createProcessorUser(t, pool)
	other := createProcessorUser(t, pool)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	otherCtx := identity.SetInContext(t.Context(), identity.User{UserID: other, IsAuthenticated: true})

	shirt, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Chambray Shirt", Category: "Tops"})
	require.NoError(t, err)
	shoes, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Loafers", Category: "Shoes"})
	require.NoError(t, err)
	archived, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Retired scarf", Category: "Accessories"})
	require.NoError(t, err)
	foreign, err := items.CreateItem(otherCtx, other, service.CreateItemInput{Name: "Someone else's coat", Category: "Outerwear"})
	require.NoError(t, err)

	const brief = "Rainy dinner, no heels"
	suggester := capturedOutfitSuggester{suggest: func(in ai.SuggestOutfitInput) ai.OutfitSuggestion {
		require.Equal(t, brief, in.Brief)
		require.Len(t, in.SavedLooks, 5)
		require.Equal(t, ai.SavedLook{Name: "Dinner favourite", ItemIDs: []string{shirt.ID.String(), shoes.ID.String()}}, in.SavedLooks[0])
		for _, look := range in.SavedLooks {
			require.NotContains(t, []string{"Archived combination", "Other user's outfit", "Unpublished outfit"}, look.Name)
		}
		return ai.OutfitSuggestion{Name: "Rainy Dinner", Items: []ai.SuggestedItem{{ID: shirt.ID.String()}, {ID: foreign.ID.String()}, {ID: shoes.ID.String()}}}
	}}
	svc := service.NewOutfitService(logger, queries, items, suggester, nil, jobs, nil).WithDraftWriter(appstore.NewOutfitDraftWriter(pool))
	create := func(ctx context.Context, user uuid.UUID, in service.CreateOutfitInput) service.Outfit {
		outfit, err := svc.CreateOutfit(ctx, user, in)
		require.NoError(t, err)
		return outfit
	}
	for i := range 6 {
		create(ctx, owner, service.CreateOutfitInput{Name: fmt.Sprintf("Other saved look %d", i), ItemIDs: []uuid.UUID{shirt.ID, shoes.ID}, AllowDuplicate: true})
	}
	original := create(ctx, owner, service.CreateOutfitInput{Name: "Dinner favourite", Tags: []string{"evening"}, ItemIDs: []uuid.UUID{shirt.ID, shoes.ID}, AllowDuplicate: true})
	create(otherCtx, other, service.CreateOutfitInput{Name: "Other user's outfit", Tags: []string{"evening"}, ItemIDs: []uuid.UUID{foreign.ID}})
	create(ctx, owner, service.CreateOutfitInput{Name: "Archived combination", Tags: []string{"evening"}, ItemIDs: []uuid.UUID{archived.ID, shoes.ID}})
	_, err = items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: archived.ID, Archived: true})
	require.NoError(t, err)
	_, err = svc.CreateDraft(ctx, owner, service.CreateOutfitInput{Name: "Unpublished outfit", Tags: []string{"evening"}, ItemIDs: []uuid.UUID{shirt.ID, shoes.ID}})
	require.NoError(t, err)

	jobID := createProcessorJob(t, ctx, queries, owner, service.OutfitSuggestJobKind, "evening")
	processor := &jobprocessors.OutfitSuggest{Svc: svc}
	require.NoError(t, processor.Process(ctx, mustJSON(t, jobpayloads.OutfitSuggestJob{JobID: jobID, Tags: []string{"evening"}, Brief: brief})))

	job := fetchProcessorJob(t, ctx, pool, jobID)
	var result ai.OutfitSuggestion
	require.NoError(t, json.Unmarshal(job.Result, &result))
	require.Equal(t, []ai.SuggestedItem{{ID: shirt.ID.String(), Name: shirt.Name, Category: shirt.Category}, {ID: shoes.ID.String(), Name: shoes.Name, Category: shoes.Category}}, result.Items)
	unchanged, err := svc.GetOutfit(ctx, original.ID)
	require.NoError(t, err)
	require.Equal(t, original.Name, unchanged.Name)
	require.Equal(t, []uuid.UUID{shirt.ID, shoes.ID}, []uuid.UUID{unchanged.Items[0].ID, unchanged.Items[1].ID})
}

func TestIntegrationOutfitSuggest_ProcessEmptySuggestionCancels(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	queries := db.New(pool)
	itemUploadStore := appstore.NewItemUploadStore(queries)
	itemService := service.NewItemService(service.NewItemServiceInput{Objects: appstore.NewUploadObjectStore(pool), Logger: logger, Queries: queries})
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
		Objects:      appstore.NewUploadObjectStore(pool),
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

type capturedOutfitSuggester struct {
	suggest func(ai.SuggestOutfitInput) ai.OutfitSuggestion
}

func (s capturedOutfitSuggester) SuggestOutfit(_ context.Context, in ai.SuggestOutfitInput) (ai.OutfitSuggestion, error) {
	return s.suggest(in), nil
}

type emptyOutfitSuggester struct{}

func (emptyOutfitSuggester) SuggestOutfit(_ context.Context, _ ai.SuggestOutfitInput) (ai.OutfitSuggestion, error) {
	return ai.OutfitSuggestion{Name: "Nothing fits"}, nil
}
