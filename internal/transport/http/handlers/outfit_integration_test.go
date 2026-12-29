package handlers_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
	"gothreads/internal/transport/http/handlers"
)

type integrationOutfitRater struct{}

func (integrationOutfitRater) RateOutfit(context.Context, ai.RateOutfitInput) (ai.OutfitRating, error) {
	return ai.OutfitRating{
		Score:        8,
		Feedback:     "Integration rater likes this outfit.",
		Strengths:    []string{"Works well together"},
		Improvements: []string{"Add an accessory"},
	}, nil
}

func setupOutfitIntegration(t *testing.T) (*pgxpool.Pool, *slog.Logger, *service.OutfitService, *service.ItemService, func()) {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))

	queries := db.New(pool)
	itemUploadStore := store.NewItemUploadStore(queries)

	queueStore, err := storequeue.New(pool)
	require.NoError(t, err)
	jobEnqueuer := processors.NewJobEnqueuer(pool, queueStore)
	itemService := service.NewItemService(service.NewItemServiceInput{
		Objects:      store.NewUploadObjectStore(pool),
		Logger:       logger,
		Queries:      queries,
		Transactions: store.NewItemTransactions(pool),
		Uploads:      itemUploadStore,
	})
	outfitService := service.NewOutfitService(logger, queries, itemService, nil, integrationOutfitRater{}, itemUploadStore, jobEnqueuer).
		WithDraftWriter(store.NewOutfitDraftWriter(pool))

	teardown := func() {
		pool.Close()
	}

	return pool, logger, outfitService, itemService, teardown
}

func TestIntegrationOutfitHandler_CreateOutfit(t *testing.T) {
	t.Parallel()

	pool, logger, outfitSvc, itemSvc, teardown := setupOutfitIntegration(t)
	t.Cleanup(teardown)

	handler := handlers.NewOutfitHandler(logger, outfitSvc)

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	item, err := itemSvc.CreateItem(ctx, userID, service.CreateItemInput{
		Name:     "Blue Shirt",
		Category: "Tops",
	})
	require.NoError(t, err)

	body := url.Values{
		"name":        {"Weekend Casual"},
		"description": {"A relaxed weekend look"},
		"tags":        {"Weekend", "rainy"},
		"item_ids":    {item.ID.String()},
	}.Encode()

	req := httptest.NewRequest(http.MethodPost, "/outfits", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	handler.CreateOutfit(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("HX-Redirect"), "/outfits/")

	outfits, err := outfitSvc.FilterOutfits(ctx, service.OutfitFilter{Tags: []string{"weekend"}})
	require.NoError(t, err)
	require.Len(t, outfits, 1)
	assert.Equal(t, []string{"rainy", "weekend"}, outfits[0].Tags)
}

func TestIntegrationOutfitHandler_UpdateOutfit(t *testing.T) {
	t.Parallel()

	pool, logger, outfitSvc, itemSvc, teardown := setupOutfitIntegration(t)
	t.Cleanup(teardown)

	handler := handlers.NewOutfitHandler(logger, outfitSvc)

	ownerID := createUser(t, pool)
	ownerCtx := authContext(t.Context(), ownerID)
	otherCtx := authContext(t.Context(), createUser(t, pool))

	shirt, err := itemSvc.CreateItem(ownerCtx, ownerID, service.CreateItemInput{Name: "Shirt", Category: "Tops"})
	require.NoError(t, err)
	jeans, err := itemSvc.CreateItem(ownerCtx, ownerID, service.CreateItemInput{Name: "Jeans", Category: "Bottoms"})
	require.NoError(t, err)
	boots, err := itemSvc.CreateItem(ownerCtx, ownerID, service.CreateItemInput{Name: "Boots", Category: "Shoes"})
	require.NoError(t, err)

	outfit, err := outfitSvc.CreateOutfit(ownerCtx, ownerID, service.CreateOutfitInput{
		Name:        "Weekend",
		Description: "Relaxed",
		ItemIDs:     []uuid.UUID{shirt.ID, jeans.ID},
	})
	require.NoError(t, err)

	body := url.Values{"name": {"Office"}, "description": {""}, "item_ids": {jeans.ID.String(), boots.ID.String()}}.Encode()

	tests := []struct {
		name       string
		ctx        context.Context
		wantStatus int
	}{
		{name: "other user cannot update", ctx: otherCtx, wantStatus: http.StatusNotFound},
		{name: "owner replaces details and items", ctx: ownerCtx, wantStatus: http.StatusOK},
	}

	for _, tt := range tests {
		req := httptest.NewRequest(http.MethodPut, "/outfits/"+outfit.ID.String(), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("id", outfit.ID.String())
		req = req.WithContext(tt.ctx)
		w := httptest.NewRecorder()

		handler.UpdateOutfit(w, req)

		assert.Equal(t, tt.wantStatus, w.Code, tt.name)
	}

	got, err := outfitSvc.GetOutfit(ownerCtx, outfit.ID)
	require.NoError(t, err)
	assert.Equal(t, "Office", got.Name)
	assert.Empty(t, got.Description)
	gotIDs := make([]uuid.UUID, 0, len(got.Items))
	for _, item := range got.Items {
		gotIDs = append(gotIDs, item.ID)
	}
	assert.ElementsMatch(t, []uuid.UUID{jeans.ID, boots.ID}, gotIDs)
}

func TestIntegrationOutfitHandler_ShowOutfits(t *testing.T) {
	t.Parallel()

	pool, logger, outfitSvc, itemSvc, teardown := setupOutfitIntegration(t)
	t.Cleanup(teardown)

	handler := handlers.NewOutfitHandler(logger, outfitSvc)

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	item, err := itemSvc.CreateItem(ctx, userID, service.CreateItemInput{
		Name:     "Jeans",
		Category: "Bottoms",
	})
	require.NoError(t, err)

	_, err = outfitSvc.CreateOutfit(ctx, userID, service.CreateOutfitInput{
		Name:    "Casual Friday",
		ItemIDs: []uuid.UUID{item.ID},
	})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/outfits", nil)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	handler.ShowOutfits(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Casual Friday")
}

func TestIntegrationOutfitHandler_GetOutfit(t *testing.T) {
	t.Parallel()

	pool, logger, outfitSvc, itemSvc, teardown := setupOutfitIntegration(t)
	t.Cleanup(teardown)

	handler := handlers.NewOutfitHandler(logger, outfitSvc)

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	item, err := itemSvc.CreateItem(ctx, userID, service.CreateItemInput{
		Name:     "Blazer",
		Category: "Outerwear",
	})
	require.NoError(t, err)

	outfit, err := outfitSvc.CreateOutfit(ctx, userID, service.CreateOutfitInput{
		Name:    "Date Night",
		ItemIDs: []uuid.UUID{item.ID},
	})
	require.NoError(t, err)

	t.Run("success", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/outfits/%s", outfit.ID.String()), nil)
		req.SetPathValue("id", outfit.ID.String())
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		handler.GetOutfit(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "Date Night")
		assert.Contains(t, w.Body.String(), "Blazer")
	})

	t.Run("not_found", func(t *testing.T) {
		t.Parallel()

		randomID := uuid.Must(uuid.NewV7())

		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/outfits/%s", randomID.String()), nil)
		req.SetPathValue("id", randomID.String())
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		handler.GetOutfit(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("other_user_cannot_see", func(t *testing.T) {
		t.Parallel()

		otherUserID := createUser(t, pool)
		otherCtx := authContext(t.Context(), otherUserID)

		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/outfits/%s", outfit.ID.String()), nil)
		req.SetPathValue("id", outfit.ID.String())
		req = req.WithContext(otherCtx)
		w := httptest.NewRecorder()

		handler.GetOutfit(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}

func TestIntegrationOutfitHandler_DeleteOutfit(t *testing.T) {
	t.Parallel()

	pool, logger, outfitSvc, itemSvc, teardown := setupOutfitIntegration(t)
	t.Cleanup(teardown)

	handler := handlers.NewOutfitHandler(logger, outfitSvc)

	ownerID := createUser(t, pool)
	ownerCtx := authContext(t.Context(), ownerID)
	otherCtx := authContext(t.Context(), createUser(t, pool))

	item, err := itemSvc.CreateItem(ownerCtx, ownerID, service.CreateItemInput{
		Name:     "Sneakers",
		Category: "Shoes",
	})
	require.NoError(t, err)

	outfit, err := outfitSvc.CreateOutfit(ownerCtx, ownerID, service.CreateOutfitInput{
		Name:    "Gym Look",
		ItemIDs: []uuid.UUID{item.ID},
	})
	require.NoError(t, err)

	steps := []struct {
		name         string
		ctx          context.Context
		id           uuid.UUID
		wantStatus   int
		wantRedirect bool
	}{
		{name: "another user's outfit is not found", ctx: otherCtx, id: outfit.ID, wantStatus: http.StatusNotFound},
		{name: "a missing id is not found", ctx: ownerCtx, id: uuid.Must(uuid.NewV7()), wantStatus: http.StatusNotFound},
		{name: "the owner deletes it", ctx: ownerCtx, id: outfit.ID, wantStatus: http.StatusOK, wantRedirect: true},
		{name: "deleting it again is not found", ctx: ownerCtx, id: outfit.ID, wantStatus: http.StatusNotFound},
	}

	for _, step := range steps {
		req := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/outfits/%s", step.id), nil)
		req.SetPathValue("id", step.id.String())
		req = req.WithContext(step.ctx)
		w := httptest.NewRecorder()

		handler.DeleteOutfit(w, req)

		assert.Equal(t, step.wantStatus, w.Code, step.name)
		if step.wantRedirect {
			assert.Equal(t, "/outfits", w.Header().Get("HX-Redirect"), step.name)
		} else {
			assert.Empty(t, w.Header().Get("HX-Redirect"), step.name)
		}
	}

	_, err = outfitSvc.GetOutfit(ownerCtx, outfit.ID)
	require.ErrorIs(t, err, service.ErrOutfitNotFound)
}

func TestIntegrationOutfitHandler_ShowOutfitBuilder(t *testing.T) {
	t.Parallel()

	pool, logger, outfitSvc, itemSvc, teardown := setupOutfitIntegration(t)
	t.Cleanup(teardown)

	handler := handlers.NewOutfitHandler(logger, outfitSvc)

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	_, err := itemSvc.CreateItem(ctx, userID, service.CreateItemInput{
		Name:     "T-Shirt",
		Category: "Tops",
	})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/outfits/new", nil)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	handler.ShowOutfitBuilder(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `data-slot="Tops"`)

	req = httptest.NewRequest(http.MethodGet, "/outfits/new/picker?slot=Tops", nil)
	req = req.WithContext(ctx)
	w = httptest.NewRecorder()

	handler.ShowBuilderPicker(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "T-Shirt")
}

func TestIntegrationOutfitHandler_SuggestOutfit(t *testing.T) {
	t.Parallel()

	pool, logger, outfitSvc, itemSvc, teardown := setupOutfitIntegration(t)
	t.Cleanup(teardown)

	handler := handlers.NewOutfitHandler(logger, outfitSvc)

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	_, err := itemSvc.CreateItem(ctx, userID, service.CreateItemInput{
		Name:     "Suggest Shirt",
		Category: "Tops",
	})
	require.NoError(t, err)

	body := strings.NewReader("tags=Date+Night&tags=work")
	req := httptest.NewRequest(http.MethodPost, "/outfits/suggest", body)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	handler.SuggestOutfit(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "toast-container")
	assert.Contains(t, w.Body.String(), "Outfit suggestion started")

	jobs, err := db.New(pool).ListRecentJobsByKind(ctx, db.ListRecentJobsByKindParams{UserID: userID, Kind: service.OutfitSuggestJobKind, Limit: 10})
	require.NoError(t, err)
	require.NotEmpty(t, jobs)
	assert.Equal(t, service.OutfitSuggestJobKind, jobs[0].Kind)
	assert.Contains(t, []string{string(db.JobStatusPending), string(db.JobStatusQueued)}, string(jobs[0].Status))
}

func TestIntegrationOutfitHandler_RateOutfit(t *testing.T) {
	t.Parallel()

	pool, logger, outfitSvc, itemSvc, teardown := setupOutfitIntegration(t)
	t.Cleanup(teardown)

	handler := handlers.NewOutfitHandler(logger, outfitSvc)

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	item, err := itemSvc.CreateItem(ctx, userID, service.CreateItemInput{
		Name:     "Rating Shirt",
		Category: "Tops",
	})
	require.NoError(t, err)

	outfit, err := outfitSvc.CreateDraft(ctx, userID, service.CreateOutfitInput{ItemIDs: []uuid.UUID{item.ID}})
	require.NoError(t, err)
	body := strings.NewReader(fmt.Sprintf("item_ids=%s", item.ID.String()))
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/outfits/%s/rate", outfit.ID), body)
	req.SetPathValue("id", outfit.ID.String())
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	handler.RateOutfit(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Queued")

	jobs, err := db.New(pool).ListRecentJobsByKind(ctx, db.ListRecentJobsByKindParams{UserID: userID, Kind: service.OutfitRateJobKind, Limit: 10})
	require.NoError(t, err)
	require.NotEmpty(t, jobs)
	assert.Equal(t, service.OutfitRateJobKind, jobs[0].Kind)
	assert.Contains(t, []string{string(db.JobStatusPending), string(db.JobStatusQueued)}, string(jobs[0].Status))
}
