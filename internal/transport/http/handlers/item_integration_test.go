package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/config"
	"gothreads/internal/gothreadstest"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/store/queue"
	"gothreads/internal/store/s3"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers"
)

func setupHandlerTest(t *testing.T) (*pgxpool.Pool, *slog.Logger, *service.ItemService, func()) {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))

	queries := db.New(pool)
	itemUploadStore := store.NewItemUploadStore(queries)

	conf, err := config.LoadConfig(t.Context())
	require.NoError(t, err)

	s3Client, err := s3.NewS3Client(conf.S3, logger)
	require.NoError(t, err)

	aiClient := ai.NewAIClient("http://localhost:5800", "llama3.2-vision", "llama3.2", logger)
	rembgClient := ai.NewRembgClient("http://localhost:5001", "u2net")
	queueStore, err := queue.New(pool)
	require.NoError(t, err)

	itemJobEnqueuer := jobprocessors.NewJobEnqueuer(pool, queueStore)

	itemService := service.NewItemService(service.NewItemServiceInput{
		Objects:      store.NewUploadObjectStore(pool),
		Logger:       logger,
		Queries:      queries,
		Transactions: store.NewItemTransactions(pool),
		Uploads:      itemUploadStore,
		Images: service.ItemImagePipeline{
			Storage:           s3Client,
			BackgroundRemover: rembgClient,
		},
		AI: service.ItemAI{
			Analyzer: aiClient,
			Matcher:  aiClient,
		},
		Jobs: itemJobEnqueuer,
	})

	teardown := func() {
		pool.Close()
	}

	return pool, logger, itemService, teardown
}

func createUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()

	id := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(),
		`INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, $3, $4, $5)`,
		id, id.String()+"@test.com", "Test User", "test-sub-"+id.String(), "test",
	)
	require.NoError(t, err)
	return id
}

func authContext(ctx context.Context, userID uuid.UUID) context.Context {
	return auth.SetInContext(ctx, auth.User{UserID: userID, IsAuthenticated: true})
}

func TestIntegrationItemHandler_CreateItem(t *testing.T) {
	t.Parallel()

	pool, logger, itemService, teardown := setupHandlerTest(t)
	t.Cleanup(teardown)

	handler := handlers.NewItemHandler(logger, itemService)

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	reqBody := map[string]any{
		"name":        "Blue T-Shirt",
		"description": "Classic cotton t-shirt",
		"category":    "Tops",
		"brand":       "Uniqlo",
		"color":       "Blue",
	}
	body, err := json.Marshal(reqBody)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/api/items", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	handler.CreateItem(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)

	var response map[string]any
	err = json.Unmarshal(w.Body.Bytes(), &response)
	require.NoError(t, err)
	assert.Equal(t, "Blue T-Shirt", response["name"])
	assert.Equal(t, "Tops", response["category"])
}

func TestIntegrationItemHandler_ListItems(t *testing.T) {
	t.Parallel()

	pool, logger, itemService, teardown := setupHandlerTest(t)
	t.Cleanup(teardown)

	handler := handlers.NewItemHandler(logger, itemService)

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	_, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{
		Name:     "Test Item",
		Category: "Tops",
	})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/api/items", nil)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	handler.ListItems(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var response []map[string]any
	err = json.Unmarshal(w.Body.Bytes(), &response)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(response), 1)
}

func TestIntegrationItemHandler_GetItem(t *testing.T) {
	t.Parallel()

	pool, logger, itemService, teardown := setupHandlerTest(t)
	t.Cleanup(teardown)

	handler := handlers.NewItemHandler(logger, itemService)

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	t.Run("success", func(t *testing.T) {
		t.Parallel()

		item, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "Green Hoodie",
			Category: "Outerwear",
		})
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/items/%s", item.ID.String()), nil)
		req.SetPathValue("id", item.ID.String())
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		handler.GetItem(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "Green Hoodie")
	})

	t.Run("invalid_uuid", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequest(http.MethodGet, "/api/items/not-a-uuid", nil)
		req.SetPathValue("id", "not-a-uuid")
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		handler.GetItem(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("not_found", func(t *testing.T) {
		t.Parallel()

		randomID := uuid.Must(uuid.NewV7())

		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/items/%s", randomID.String()), nil)
		req.SetPathValue("id", randomID.String())
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		handler.GetItem(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})
}

func TestIntegrationItemHandler_UpdateItem(t *testing.T) {
	t.Parallel()

	pool, logger, itemService, teardown := setupHandlerTest(t)
	t.Cleanup(teardown)

	handler := handlers.NewItemHandler(logger, itemService)

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	t.Run("success", func(t *testing.T) {
		t.Parallel()

		item, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "Original Item",
			Category: "Tops",
		})
		require.NoError(t, err)

		body, err := json.Marshal(map[string]any{
			"name":        "Updated Name",
			"description": "Updated description",
			"category":    "Bottoms",
			"price":       "79.99",
			"currency":    "GBP",
			"source_url":  "https://shop.example/shirt",
		})
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/items/%s", item.ID.String()), bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("id", item.ID.String())
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var response map[string]any
		err = json.Unmarshal(w.Body.Bytes(), &response)
		require.NoError(t, err)
		assert.Equal(t, "Updated Name", response["name"])
		assert.Equal(t, "Updated description", response["description"])
		assert.Equal(t, "Bottoms", response["category"])
		assert.Equal(t, "79.99", response["price"])
		assert.Equal(t, "GBP", response["currency"])
		assert.Equal(t, "https://shop.example/shirt", response["source_url"])

		got, err := itemService.GetItem(ctx, item.ID)
		require.NoError(t, err)
		assert.Equal(t, &service.Money{Minor: 7999, Currency: "GBP"}, got.Price)
	})

	t.Run("invalid_uuid", func(t *testing.T) {
		t.Parallel()

		body, err := json.Marshal(map[string]any{
			"name":     "Updated",
			"category": "Tops",
		})
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPut, "/api/items/not-a-uuid", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("id", "not-a-uuid")
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("validation_error", func(t *testing.T) {
		t.Parallel()

		item, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "Test Item",
			Category: "Tops",
		})
		require.NoError(t, err)

		body, err := json.Marshal(map[string]any{
			"name":     "Updated",
			"category": "InvalidCategory",
		})
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/items/%s", item.ID.String()), bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("id", item.ID.String())
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestIntegrationItemHandler_DeleteItem(t *testing.T) {
	t.Parallel()

	pool, logger, itemService, teardown := setupHandlerTest(t)
	t.Cleanup(teardown)

	handler := handlers.NewItemHandler(logger, itemService)

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)

	t.Run("success", func(t *testing.T) {
		t.Parallel()

		item, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "Item To Delete",
			Category: "Shoes",
		})
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/items/%s", item.ID.String()), nil)
		req.SetPathValue("id", item.ID.String())
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		handler.DeleteItem(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		items, err := itemService.ListItems(ctx)
		require.NoError(t, err)
		for _, i := range items {
			assert.NotEqual(t, item.ID, i.ID)
		}
	})

	t.Run("invalid_uuid", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequest(http.MethodDelete, "/api/items/not-a-uuid", nil)
		req.SetPathValue("id", "not-a-uuid")
		req = req.WithContext(ctx)
		w := httptest.NewRecorder()

		handler.DeleteItem(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestIntegrationRLS_CrossUserIsolation(t *testing.T) {
	t.Parallel()

	pool, logger, itemService, teardown := setupHandlerTest(t)
	t.Cleanup(teardown)

	handler := handlers.NewItemHandler(logger, itemService)

	userA := createUser(t, pool)
	userB := createUser(t, pool)
	ctxA := authContext(t.Context(), userA)
	ctxB := authContext(t.Context(), userB)

	itemA, err := itemService.CreateItem(ctxA, userA, service.CreateItemInput{
		Name:     "UserA Item",
		Category: "Tops",
	})
	require.NoError(t, err)

	t.Run("userB cannot get userA item", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/items/%s", itemA.ID.String()), nil)
		req.SetPathValue("id", itemA.ID.String())
		req = req.WithContext(ctxB)
		w := httptest.NewRecorder()

		handler.GetItem(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("userB list does not include userA items", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequest(http.MethodGet, "/api/items", nil)
		req = req.WithContext(ctxB)
		w := httptest.NewRecorder()

		handler.ListItems(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		var items []map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &items))
		for _, item := range items {
			assert.NotEqual(t, itemA.ID.String(), item["id"])
		}
	})

	t.Run("userB cannot update userA item", func(t *testing.T) {
		t.Parallel()

		body, err := json.Marshal(map[string]any{
			"name":     "Stolen Item",
			"category": "Tops",
		})
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/items/%s", itemA.ID.String()), bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.SetPathValue("id", itemA.ID.String())
		req = req.WithContext(ctxB)
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
	})

	t.Run("userB cannot delete userA item", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/items/%s", itemA.ID.String()), nil)
		req.SetPathValue("id", itemA.ID.String())
		req = req.WithContext(ctxB)
		w := httptest.NewRecorder()

		handler.DeleteItem(w, req)

		assert.Equal(t, http.StatusOK, w.Code)

		getReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/items/%s", itemA.ID.String()), nil)
		getReq.SetPathValue("id", itemA.ID.String())
		getReq = getReq.WithContext(ctxA)
		getW := httptest.NewRecorder()

		handler.GetItem(getW, getReq)
		assert.Equal(t, http.StatusOK, getW.Code)
	})
}
