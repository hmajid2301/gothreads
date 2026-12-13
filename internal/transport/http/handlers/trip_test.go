package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitTripPagesOptOutOfHTMXHistory(t *testing.T) {
	for _, tc := range []struct {
		root string
		page templ.Component
	}{
		{"trip-list", pages.TripList(pages.TripListView{})},
		{"trip-workspace", pages.TripPage(pages.TripView{})},
	} {
		t.Run(tc.root, func(t *testing.T) {
			var body strings.Builder
			require.NoError(t, tc.page.Render(t.Context(), &body))
			require.Regexp(t, `<div id="`+tc.root+`"[^>]* hx-history="false"`, body.String())
		})
	}
}

func TestUnitTripHandlerForms(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())
	trip := service.Trip{
		ID: uuid.Must(uuid.NewV7()), PlanVersion: 4,
		Settings: service.TripSettings{Destination: "Lisbon", Depart: time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC), Return: time.Date(2027, 6, 15, 0, 0, 0, 0, time.UTC), Bag: service.TripBagCarryOn},
	}
	for _, tc := range []struct {
		name, depart, ret, version, message string
		status                              int
		confirm, allowDrop                  bool
	}{
		{"malformed date", "2027-06-31", "2027-06-15", "4", "Choose valid departure and return dates", 422, false, false},
		{"reversed dates", "2027-06-15", "2027-06-12", "4", "between 1 and 14 days", 422, false, false},
		{"stale date edit", "2027-06-12", "2027-06-14", "3", "changed since you opened it", 409, false, false},
		{"shrink requires confirmation", "2027-06-12", "2027-06-14", "4", "Confirm dropping looks", 409, true, false},
		{"stale confirmation must be confirmed again", "2027-06-12", "2027-06-14", "3", "changed since you opened it", 409, false, true},
	} {
		for _, hx := range []bool{false, true} {
			mode := "normal"
			if hx {
				mode = "htmx"
			}
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				store := &tripFormStore{trip: trip, owner: owner}
				h := NewTripHandler(slog.Default(), service.NewTripService(store), emptyTripWardrobe{})
				form := url.Values{"destination": {"Cascais"}, "depart": {tc.depart}, "return": {tc.ret}, "bag": {"checked"}, "shoe_cap": {"3"}, "prompt": {"Beach & dinner"}, "version": {tc.version}}
				if tc.allowDrop {
					form.Set("confirm_drop", "yes")
				}
				req := httptest.NewRequest(http.MethodPost, "/trips/"+trip.ID.String()+"/settings", strings.NewReader(form.Encode()))
				req.SetPathValue("id", trip.ID.String())
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				if hx {
					req.Header.Set("HX-Request", "true")
				}
				req = req.WithContext(auth.SetInContext(req.Context(), auth.User{UserID: owner, IsAuthenticated: true}))
				w := httptest.NewRecorder()
				h.Settings(w, req)

				require.Equal(t, tc.status, w.Code)
				body := w.Body.String()
				require.Contains(t, body, tc.message)
				require.Contains(t, body, `id="trip-workspace"`)
				for _, value := range []string{"Cascais", tc.depart, tc.ret, "Beach &amp; dinner"} {
					require.Contains(t, body, value)
				}
				require.Equal(t, !hx, strings.Contains(body, "<!doctype html>") || strings.Contains(body, "<!DOCTYPE html>"))
				require.Equal(t, tc.confirm, strings.Contains(body, `name="confirm_drop"`))
				require.Contains(t, body, `name="version" value="4"`)
			})
		}
	}
}

// Stand in for the database; validation, error mapping and HTML rendering are real.
type tripFormStore struct {
	service.TripStore
	trip  service.Trip
	owner uuid.UUID
}

func (s *tripFormStore) GetTrip(_ context.Context, owner, id uuid.UUID) (service.Trip, error) {
	if owner != s.owner || id != s.trip.ID {
		return service.Trip{}, service.ErrNotFound
	}
	return s.trip, nil
}

func (s *tripFormStore) UpdateTripSettings(_ context.Context, input service.UpdateTripSettingsInput) (service.Trip, error) {
	if input.Owner != s.owner || input.TripID != s.trip.ID {
		return service.Trip{}, service.ErrNotFound
	}
	if input.ExpectedVersion != s.trip.PlanVersion {
		return service.Trip{}, service.ErrTripConflict
	}
	if !input.AllowDrop {
		return service.Trip{}, service.ErrTripWouldDropLooks
	}
	return s.trip, nil
}

type emptyTripWardrobe struct{}

func (emptyTripWardrobe) ListOutfits(context.Context) ([]service.Outfit, error) { return nil, nil }
func (emptyTripWardrobe) ListItemsForBuilder(context.Context) ([]service.Item, error) {
	return nil, nil
}
