package handlers_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
)

func TestIntegrationQuickWearIdempotency(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	handler, calendar := newIntegrationQuickHandler(pool)
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	outfitID := seedQuickOutfit(t, pool, userID)
	keyA, keyB := uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4())
	day := quickToday()

	steps := []struct {
		name     string
		key      uuid.UUID
		undo     bool
		want     string
		wantWorn int
	}{
		{name: "first log", key: keyA, want: "Logged Oxford Monday", wantWorn: 1},
		{name: "undo", undo: true, wantWorn: 0},
		{name: "replay after undo stays undone", key: keyA, want: "Already logged", wantWorn: 0},
		{name: "a new tap logs again", key: keyB, want: "Logged Oxford Monday", wantWorn: 1},
	}
	for _, step := range steps {
		if step.undo {
			entries, err := calendar.GetEntries(ctx, day)
			require.NoError(t, err, step.name)
			require.Len(t, entries, 1, step.name)
			_, err = calendar.UnlogEntry(ctx, service.EntryRef{Day: day, ID: entries[0].ID})
			require.NoError(t, err, step.name)
		} else {
			req := authedRequest(t, http.MethodPost, "/quick/wear", strings.NewReader(fmt.Sprintf(`{"outfit_id":%q}`, outfitID)), userID)
			req.Header.Set("Idempotency-Key", step.key.String())
			w := httptest.NewRecorder()

			handler.Wear(w, req)

			require.Equal(t, http.StatusOK, w.Code, step.name)
			assert.Contains(t, w.Body.String(), step.want, step.name)
		}

		assert.Equal(t, step.wantWorn, countWorn(t, ctx, calendar, day), step.name)
	}
}

func newIntegrationQuickHandler(pool *pgxpool.Pool) (*handlers.QuickHandler, *service.CalendarService) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	calendar := service.NewCalendarService(store.NewWearStore(pool))
	items := gothreadstest.NewItemService(pool)
	return handlers.NewQuickHandler(handlers.NewQuickHandlerInput{
		Logger:   logger,
		Calendar: calendar,
		Outfits:  service.NewOutfitService(logger, db.New(pool), items, nil, nil, nil, nil),
		Weather:  emptyWeather{},
		Validate: httptransport.NewRequestValidator(),
		Now:      func() time.Time { return time.Date(2026, 12, 26, 9, 30, 0, 0, time.UTC) },
	}), calendar
}

func seedQuickOutfit(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) uuid.UUID {
	t.Helper()

	ctx := authContext(t.Context(), userID)
	item, err := gothreadstest.NewItemService(pool).CreateItem(ctx, userID, service.CreateItemInput{Name: "Oxford shirt", Category: "Tops"})
	require.NoError(t, err)
	outfit, err := db.New(pool).CreateOutfit(ctx, db.CreateOutfitParams{
		UserID: userID, Name: "Oxford Monday", ItemIds: []uuid.UUID{item.ID}, Tags: []string{}, Seasons: []string{},
	})
	require.NoError(t, err)
	return outfit.ID
}

func countWorn(t *testing.T, ctx context.Context, calendar *service.CalendarService, day time.Time) int {
	t.Helper()

	entries, err := calendar.GetEntries(ctx, day)
	require.NoError(t, err)
	worn := 0
	for _, e := range entries {
		if e.Status == service.OutfitDayWorn {
			worn++
		}
	}
	return worn
}
