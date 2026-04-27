package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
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

	"gothreads/internal/ai"
	"gothreads/internal/config"
	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/storage"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers"
)

func setupHandlerTest(t *testing.T) (*pgxpool.Pool, *slog.Logger, *service.ItemService, func()) {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))

	queries := db.New(pool)
	itemStore := store.NewItemStore(queries)

	conf, err := config.LoadConfig(t.Context())
	require.NoError(t, err)

	s3Client, err := storage.NewS3Client(conf.S3, logger)
	require.NoError(t, err)

	ollamaClient := ai.NewOllamaClient("http://localhost:11434", "llama3.2-vision", "llama3.2", logger)
	rembgClient := ai.NewRembgClient("http://localhost:5001")
	itemService := service.NewItemService(itemStore, s3Client, rembgClient, ollamaClient)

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

func TestIntegrationItemHandler_CreateItem(t *testing.T) {
	t.Parallel()

	pool, logger, itemService, teardown := setupHandlerTest(t)
	t.Cleanup(teardown)

	handler := handlers.NewItemHandler(logger, itemService)

	ctx := context.Background()
	userID := createUser(t, pool)

	reqBody := map[string]interface{}{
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
	req = req.WithContext(auth.SetInContext(ctx, auth.User{UserID: userID, IsAuthenticated: true}))
	w := httptest.NewRecorder()

	handler.CreateItem(w, req)

	assert.Equal(t, http.StatusCreated, w.Code)

	var response map[string]interface{}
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

	ctx := context.Background()
	userID := createUser(t, pool)

	_, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{
		Name:     "Test Item",
		Category: "Tops",
	})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/api/items", nil)
	req = req.WithContext(auth.SetInContext(ctx, auth.User{UserID: userID, IsAuthenticated: true}))
	w := httptest.NewRecorder()

	handler.ListItems(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var response []map[string]interface{}
	err = json.Unmarshal(w.Body.Bytes(), &response)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(response), 1)
}

func TestIntegrationItemHandler_GetItem(t *testing.T) {
	t.Parallel()

	pool, logger, itemService, teardown := setupHandlerTest(t)
	t.Cleanup(teardown)

	handler := handlers.NewItemHandler(logger, itemService)

	ctx := context.Background()
	userID := createUser(t, pool)

	t.Run("renders item detail page", func(t *testing.T) {
		t.Parallel()

		item, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "Green Hoodie",
			Category: "Outerwear",
		})
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/items/%s", item.ID.String()), nil)
		req.SetPathValue("id", item.ID.String())
		req = req.WithContext(auth.SetInContext(ctx, auth.User{UserID: userID, IsAuthenticated: true}))
		w := httptest.NewRecorder()

		handler.GetItem(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "Green Hoodie")
	})

	t.Run("returns 400 when path ID is not a UUID", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequest(http.MethodGet, "/api/items/not-a-uuid", nil)
		req.SetPathValue("id", "not-a-uuid")
		req = req.WithContext(auth.SetInContext(ctx, auth.User{UserID: userID, IsAuthenticated: true}))
		w := httptest.NewRecorder()

		handler.GetItem(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("returns 404 when item belongs to another user", func(t *testing.T) {
		t.Parallel()

		randomID := uuid.Must(uuid.NewV7())

		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/items/%s", randomID.String()), nil)
		req.SetPathValue("id", randomID.String())
		req = req.WithContext(auth.SetInContext(ctx, auth.User{UserID: userID, IsAuthenticated: true}))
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

	ctx := context.Background()
	userID := createUser(t, pool)

	t.Run("redirects to item detail with success toast", func(t *testing.T) {
		t.Parallel()

		item, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "Original Item",
			Category: "Tops",
		})
		require.NoError(t, err)

		form := url.Values{}
		form.Set("name", "Updated Name")
		form.Set("description", "Updated description")
		form.Set("category", "Bottoms")

		req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/items/%s", item.ID.String()), strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("id", item.ID.String())
		req = req.WithContext(auth.SetInContext(ctx, auth.User{UserID: userID, IsAuthenticated: true}))
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Header().Get("HX-Location"), item.ID.String())
		assert.Contains(t, w.Header().Get("HX-Trigger"), "add-toast")
		assert.Contains(t, w.Header().Get("HX-Trigger"), "success")
	})

	t.Run("returns 400 when path ID is not a UUID", func(t *testing.T) {
		t.Parallel()

		form := url.Values{}
		form.Set("name", "Updated")
		form.Set("category", "Tops")

		req := httptest.NewRequest(http.MethodPut, "/api/items/not-a-uuid", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("id", "not-a-uuid")
		req = req.WithContext(auth.SetInContext(ctx, auth.User{UserID: userID, IsAuthenticated: true}))
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("returns 400 when category is invalid", func(t *testing.T) {
		t.Parallel()

		item, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "Test Item",
			Category: "Tops",
		})
		require.NoError(t, err)

		form := url.Values{}
		form.Set("name", "Updated")
		form.Set("category", "InvalidCategory")

		req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/api/items/%s", item.ID.String()), strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("id", item.ID.String())
		req = req.WithContext(auth.SetInContext(ctx, auth.User{UserID: userID, IsAuthenticated: true}))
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

	ctx := context.Background()
	userID := createUser(t, pool)

	t.Run("removes item and returns 204", func(t *testing.T) {
		t.Parallel()

		item, err := itemService.CreateItem(ctx, userID, service.CreateItemInput{
			Name:     "Item To Delete",
			Category: "Shoes",
		})
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/items/%s", item.ID.String()), nil)
		req.SetPathValue("id", item.ID.String())
		req = req.WithContext(auth.SetInContext(ctx, auth.User{UserID: userID, IsAuthenticated: true}))
		w := httptest.NewRecorder()

		handler.DeleteItem(w, req)

		assert.Equal(t, http.StatusNoContent, w.Code)

		items, err := itemService.ListItems(ctx, userID)
		require.NoError(t, err)
		for _, i := range items {
			assert.NotEqual(t, item.ID, i.ID)
		}
	})

	t.Run("returns 400 when path ID is not a UUID", func(t *testing.T) {
		t.Parallel()

		req := httptest.NewRequest(http.MethodDelete, "/api/items/not-a-uuid", nil)
		req.SetPathValue("id", "not-a-uuid")
		req = req.WithContext(auth.SetInContext(ctx, auth.User{UserID: userID, IsAuthenticated: true}))
		w := httptest.NewRecorder()

		handler.DeleteItem(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}
