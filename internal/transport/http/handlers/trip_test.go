package handlers

import (
	"context"
	"fmt"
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

func TestUnitTripBatchForms(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())
	edited := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	trip := service.Trip{
		ID: uuid.Must(uuid.NewV7()), PlanVersion: 4,
		Settings: service.TripSettings{Destination: "Lisbon", Depart: edited, Return: edited.AddDate(0, 0, 3), Bag: service.TripBagCarryOn},
	}
	edit := service.TripPlanEdit{Owner: owner, TripID: trip.ID, ExpectedVersion: 4}
	staleEdit := edit
	staleEdit.ExpectedVersion = 3
	item1 := uuid.Must(uuid.NewV7())
	item2 := uuid.Must(uuid.NewV7())
	outfit := uuid.Must(uuid.NewV7())
	for _, tc := range []struct {
		name, action, message, statusNotice string
		form                                url.Values
		status                              int
		input                               any
		result                              service.TripBatchResult
	}{
		{
			name: "extras with no items", action: "extra", form: url.Values{"version": {"4"}},
			status: http.StatusUnprocessableEntity, message: "Choose at least one item to add.",
		},
		{
			name: "extras packed", action: "extra", form: url.Values{"version": {"4"}, "item_ids": {item1.String(), item2.String()}, "packed": {"yes"}},
			status: http.StatusOK, input: service.AddTripExtrasInput{TripPlanEdit: edit, ItemIDs: []uuid.UUID{item1, item2}, Packed: true},
		},
		{
			name: "remove one extra", action: "extra", form: url.Values{"version": {"4"}, "item_id": {item1.String()}, "remove": {"yes"}},
			status: http.StatusOK, input: service.SetTripExtraInput{TripPlanEdit: edit, ItemID: item1, Extra: false},
		},
		{
			name: "copy to days", action: "look",
			form:   url.Values{"version": {"4"}, "action": {"copy"}, "day": {"2027-06-12"}, "outfit_id": {outfit.String()}, "days": {"2027-06-13", "2027-06-15"}},
			status: http.StatusOK, statusNotice: "Added 2 looks. Skipped 1 day that already had one.", result: service.TripBatchResult{Added: 2, Skipped: 1},
			input: service.CopyOutfitToDaysInput{TripPlanEdit: edit, OutfitID: outfit, EditDay: edited, Days: []time.Time{edited.AddDate(0, 0, 1), trip.Settings.Return}},
		},
		{
			name: "copy no days", action: "look", form: url.Values{"version": {"4"}, "action": {"copy"}, "day": {"2027-06-12"}, "outfit_id": {outfit.String()}},
			status: http.StatusUnprocessableEntity, message: "Choose at least one day to copy to.",
		},
		{
			name: "copy malformed target date", action: "look",
			form:   url.Values{"version": {"4"}, "action": {"copy"}, "day": {"2027-06-12"}, "outfit_id": {outfit.String()}, "days": {"2027-06-31"}},
			status: http.StatusUnprocessableEntity, message: "Choose a date within this trip.",
		},
		{
			name: "fill nothing", action: "fill-calendar", form: url.Values{"version": {"4"}}, input: service.FillTripFromCalendarInput{TripPlanEdit: edit},
			status: http.StatusOK, statusNotice: "No calendar outfits to bring in for these dates.",
		},
		{
			name: "fill adds one and skips two", action: "fill-calendar", form: url.Values{"version": {"4"}}, input: service.FillTripFromCalendarInput{TripPlanEdit: edit},
			status: http.StatusOK, statusNotice: "Added 1 look. Skipped 2 days that already had one.", result: service.TripBatchResult{Added: 1, Skipped: 2},
		},
		{
			name: "stale version", action: "extra", form: url.Values{"version": {"3"}, "item_ids": {item1.String()}},
			status: http.StatusConflict, message: "changed since you opened it",
			input: service.AddTripExtrasInput{TripPlanEdit: staleEdit, ItemIDs: []uuid.UUID{item1}},
		},
	} {
		for _, mode := range []string{"normal", "htmx"} {
			t.Run(fmt.Sprintf("%s/%s", tc.name, mode), func(t *testing.T) {
				store := &tripFormStore{trip: trip, owner: owner, batchResult: tc.result}
				h := NewTripHandler(slog.Default(), service.NewTripService(store), emptyTripWardrobe{})
				path := pages.TripURL(trip.ID)
				req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("%s/%s", path, tc.action), strings.NewReader(tc.form.Encode()))
				req.SetPathValue("id", trip.ID.String())
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				if mode == "htmx" {
					req.Header.Set("HX-Request", "true")
				}
				req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: owner, IsAuthenticated: true}))
				w := httptest.NewRecorder()
				switch tc.action {
				case "extra":
					h.Extra(w, req)
				case "look":
					h.Look(w, req)
				case "fill-calendar":
					h.FillCalendar(w, req)
				}

				if tc.status == http.StatusOK && mode == "normal" {
					require.Equal(t, http.StatusSeeOther, w.Code)
					loc, err := url.Parse(w.Header().Get("Location"))
					require.NoError(t, err)
					require.Equal(t, path, loc.Path)
					require.Equal(t, tc.statusNotice, loc.Query().Get("status"))
				} else {
					require.Equal(t, tc.status, w.Code)
					body := w.Body.String()
					require.Contains(t, body, `id="trip-workspace"`)
					if tc.message != "" {
						require.Contains(t, body, tc.message)
					}
					if tc.statusNotice != "" {
						require.Contains(t, body, `<p role="status"`)
						require.Contains(t, body, tc.statusNotice)
					}
				}
				require.Equal(t, tc.input, store.formInput)
			})
		}
	}
}

func TestUnitTripBatchStatusQuery(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())
	store := &tripFormStore{trip: service.Trip{ID: uuid.Must(uuid.NewV7())}, owner: owner}
	h := NewTripHandler(slog.Default(), service.NewTripService(store), emptyTripWardrobe{})
	for _, tc := range []struct{ name, status, want string }{
		{"escaped", "<b>Done & ready</b>", "&lt;b&gt;Done &amp; ready&lt;/b&gt;"},
		{"at limit", strings.Repeat("é", 200), strings.Repeat("é", 200)},
		{"over limit", strings.Repeat("a", 201), ""},
		{"empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := url.Values{"status": {tc.status}}
			req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("%s?%s", pages.TripURL(store.trip.ID), query.Encode()), nil)
			req.SetPathValue("id", store.trip.ID.String())
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: owner, IsAuthenticated: true}))
			w := httptest.NewRecorder()
			h.Show(w, req)

			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			if tc.want == "" {
				require.NotContains(t, body, `<p role="status"`)
			} else {
				require.Contains(t, body, `<p role="status"`)
				require.Contains(t, body, tc.want)
			}
			if tc.want != tc.status && tc.status != "" {
				require.NotContains(t, body, tc.status)
			}
		})
	}
}

// Stand in for the database; validation, error mapping and HTML rendering are real.
type tripFormStore struct {
	service.TripStore
	trip        service.Trip
	owner       uuid.UUID
	formInput   any
	batchResult service.TripBatchResult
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

func (s *tripFormStore) recordTripEdit(input any, edit service.TripPlanEdit) (service.Trip, error) {
	s.formInput = input
	if edit.Owner != s.owner || edit.TripID != s.trip.ID {
		return service.Trip{}, service.ErrNotFound
	}
	if edit.ExpectedVersion != s.trip.PlanVersion {
		return service.Trip{}, service.ErrTripConflict
	}
	return s.trip, nil
}

func (s *tripFormStore) SetTripLook(_ context.Context, input service.SetTripLookInput) (service.Trip, error) {
	return s.recordTripEdit(input, input.TripPlanEdit)
}

func (s *tripFormStore) SetTripExtra(_ context.Context, input service.SetTripExtraInput) (service.Trip, error) {
	return s.recordTripEdit(input, input.TripPlanEdit)
}

func (s *tripFormStore) AddTripExtras(_ context.Context, input service.AddTripExtrasInput) (service.Trip, error) {
	return s.recordTripEdit(input, input.TripPlanEdit)
}

func (s *tripFormStore) CopyOutfitToDays(_ context.Context, input service.CopyOutfitToDaysInput) (service.Trip, service.TripBatchResult, error) {
	trip, err := s.recordTripEdit(input, input.TripPlanEdit)
	return trip, s.batchResult, err
}

func (s *tripFormStore) FillTripFromCalendar(_ context.Context, input service.FillTripFromCalendarInput) (service.Trip, service.TripBatchResult, error) {
	trip, err := s.recordTripEdit(input, input.TripPlanEdit)
	return trip, s.batchResult, err
}

type emptyTripWardrobe struct{}

func (emptyTripWardrobe) ListOutfits(context.Context) ([]service.Outfit, error) { return nil, nil }
func (emptyTripWardrobe) ListItemsForBuilder(context.Context) ([]service.Item, error) {
	return nil, nil
}
