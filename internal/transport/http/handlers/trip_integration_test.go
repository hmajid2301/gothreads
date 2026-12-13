package handlers_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/views/pages"
)

func TestIntegrationTripPackedTickDoesNotUndoConcurrentDepartureWear(t *testing.T) {
	for _, packed := range []string{"yes", ""} {
		name := "check"
		if packed == "" {
			name = "uncheck"
		}
		t.Run(name, func(t *testing.T) {
			pool := gothreadstest.NewDB(t)
			owner := createUser(t, pool)
			ctx := authContext(t.Context(), owner)
			queries := db.New(pool)
			items := store.NewItemStore(queries)
			item, err := items.CreateItem(ctx, owner, service.CreateItemInput{Name: "Trainers", Category: "Shoes"})
			require.NoError(t, err)
			tripStore := store.NewTripStore(pool)
			trips := service.NewTripService(tripStore)
			day := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
			trip, err := trips.Create(ctx, owner, service.TripSettings{Destination: "Lisbon", Depart: day, Return: day, Bag: service.TripBagCarryOn})
			require.NoError(t, err)
			trip, err = trips.SetExtra(ctx, owner, trip.ID, trip.PlanVersion, item.ID, true)
			require.NoError(t, err)
			if packed == "" {
				_, err = trips.SetPacking(ctx, owner, trip.ID, item.ID, false, true)
				require.NoError(t, err)
			}

			reads := &tripStoreAfterRead{TripStore: tripStore, afterRead: func() {
				_, err := trips.SetPacking(ctx, owner, trip.ID, item.ID, true, false)
				require.NoError(t, err)
			}}
			logger := slog.Default()
			wardrobe := service.NewOutfitService(logger, store.NewOutfitStore(queries), service.NewItemService(service.NewItemServiceInput{Store: items}), nil, nil, nil, nil)
			h := handlers.NewTripHandler(logger, service.NewTripService(reads), wardrobe)
			form := url.Values{"action": {"tick"}, "item_id": {item.ID.String()}, "packed": {packed}}
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, pages.TripURL(trip.ID)+"/packing", strings.NewReader(form.Encode()))
			req.SetPathValue("id", trip.ID.String())
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("HX-Request", "true")
			w := httptest.NewRecorder()
			h.Packing(w, req)

			require.Equal(t, http.StatusConflict, w.Code)
			require.Contains(t, w.Body.String(), "Put in bag")
			require.NotContains(t, w.Body.String(), `aria-label="Packed Trainers"`)
			saved, err := trips.Get(ctx, owner, trip.ID)
			require.NoError(t, err)
			require.Len(t, saved.Pieces, 1)
			require.True(t, saved.Pieces[0].Worn)
			require.False(t, saved.Pieces[0].Packed)
			require.Equal(t, trip.PlanVersion, saved.PlanVersion)
		})
	}
}

// Commit another request after the handler reads its snapshot, before it writes.
type tripStoreAfterRead struct {
	*store.TripStore
	afterRead func()
}

func (s *tripStoreAfterRead) GetTrip(ctx context.Context, owner, id uuid.UUID) (service.Trip, error) {
	trip, err := s.TripStore.GetTrip(ctx, owner, id)
	if err == nil && s.afterRead != nil {
		s.afterRead()
		s.afterRead = nil
	}
	return trip, err
}
