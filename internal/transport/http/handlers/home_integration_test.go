package handlers_test

import (
	"context"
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

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/handlers"
)

func TestIntegrationHomeQueryCount(t *testing.T) {
	t.Parallel()

	pool, log := gothreadstest.NewDBWithQueryLog(t)
	handler := newIntegrationWardrobeHandler(pool)
	small := seedHomeUser(t, pool, 3)
	large := seedHomeUser(t, pool, 30)

	names := make(map[uuid.UUID][]string, 2)
	for _, userID := range []uuid.UUID{small, large} {
		log.Reset()
		w := httptest.NewRecorder()
		handler.ShowHome(w, authedRequest(t, http.MethodGet, "/", nil, userID))

		require.Equal(t, http.StatusOK, w.Code)
		names[userID] = log.Names()
	}

	assert.Equal(t, names[small], names[large])
	for _, name := range []string{"HasOutfits", "ListOutfits", "ListOutfitWearStats"} {
		assert.Equal(t, 1, countNames(names[large], name), "%s calls in %v", name, names[large])
	}
}

func newIntegrationWardrobeHandler(pool *pgxpool.Pool) *handlers.WardrobeHandler {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
	queries := db.New(pool)
	wear := store.NewWearStore(pool)
	items := gothreadstest.NewItemService(pool)
	return handlers.NewWardrobeHandler(handlers.NewWardrobeHandlerInput{
		Logger:   logger,
		Service:  items,
		Outfits:  service.NewOutfitService(logger, queries, items, nil, nil, nil, nil),
		Calendar: service.NewCalendarService(wear).WithItems(items),
		LastWorn: wear,
		Weather:  emptyWeather{},
	})
}

func seedHomeUser(t *testing.T, pool *pgxpool.Pool, outfits int) uuid.UUID {
	t.Helper()

	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	queries := db.New(pool)
	item, err := gothreadstest.NewItemService(pool).CreateItem(ctx, userID, service.CreateItemInput{Name: "Shirt", Category: "Tops"})
	require.NoError(t, err)

	var last uuid.UUID
	for i := range outfits {
		outfit, err := queries.CreateOutfit(ctx, db.CreateOutfitParams{
			UserID: userID, Name: fmt.Sprintf("Outfit %02d", i), ItemIds: []uuid.UUID{item.ID}, Tags: []string{}, Seasons: []string{},
		})
		require.NoError(t, err)
		last = outfit.ID
	}
	_, err = store.NewWearStore(pool).SetOutfitDay(ctx, service.SetOutfitDayParams{Day: todayUTC(), OutfitID: last, Status: service.OutfitDayWorn})
	require.NoError(t, err)
	return userID
}

func countNames(names []string, want string) int {
	n := 0
	for _, name := range names {
		if name == want {
			n++
		}
	}
	return n
}

type emptyWeather struct{}

func (emptyWeather) Today(context.Context) (service.WeatherReport, error) {
	return service.WeatherReport{}, nil
}
