package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers"
)

func setupHandlerTest(t *testing.T) (*pgxpool.Pool, *slog.Logger, *store.ItemStore, func()) {
	t.Helper()

	pool := gothreadstest.NewDB(t)
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))

	queries := db.New(pool)
	itemStore := store.NewItemStore(queries)

	return pool, logger, itemStore, func() {
		pool.Close()
	}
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

	pool, logger, itemStore, teardown := setupHandlerTest(t)
	t.Cleanup(teardown)

	itemService := service.NewItemService(itemStore)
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

	pool, logger, itemStore, teardown := setupHandlerTest(t)
	t.Cleanup(teardown)

	itemService := service.NewItemService(itemStore)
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
