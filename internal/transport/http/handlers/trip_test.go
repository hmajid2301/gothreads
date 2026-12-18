package handlers

import (
	"context"
	"encoding/json"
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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	servicemocks "gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers/mocks"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitTripCalendarImport(t *testing.T) {
	owner := uuid.Must(uuid.FromString("d43555c0-1c71-42e5-b079-f5073189670e"))
	id := uuid.Must(uuid.FromString("abed3b23-094c-4897-abe4-393319615dda"))
	day := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	item := service.Item{ID: owner, Name: "Linen trousers", Category: "Bottoms"}
	trip := service.Trip{ID: id, PlanVersion: 5, Settings: service.TripSettings{Depart: day, Return: day.AddDate(0, 0, 1)}}
	updated := trip
	updated.PlanVersion++
	updated.Days = []service.TripDay{{Date: day, Title: "Calendar outfit", ItemIDs: []uuid.UUID{item.ID}}}
	updated.Pieces = []service.TripPiece{{Item: item}}

	for _, tc := range []struct {
		name, method string
		result       service.TripBatchResult
		err          error
		status       int
	}{
		{name: "full page triggers import", method: http.MethodGet, status: http.StatusOK},
		{name: "copies looks and renders the selected editor", method: http.MethodPost, result: service.TripBatchResult{Added: 1}, status: http.StatusOK},
		{name: "no new looks leaves the workspace alone", method: http.MethodPost, status: http.StatusNoContent},
		{name: "another tab already imported", method: http.MethodPost, status: http.StatusOK},
		{name: "conflict refreshes the workspace", method: http.MethodPost, err: service.ErrTripConflict, status: http.StatusOK},
		{name: "import failure does not replace the workspace", method: http.MethodPost, err: service.ErrInvalidTripSettings, status: http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := servicemocks.NewMockTripStore(t)
			current := trip
			if tc.method == http.MethodPost && tc.status == http.StatusOK && tc.err == nil && tc.result.Added == 0 {
				current = updated
			}
			store.EXPECT().GetTrip(mock.Anything, owner, id).Return(current, nil).Once()
			wardrobe := mocks.NewMockOutfitService(t)
			if tc.method == http.MethodPost {
				resultTrip := updated
				if tc.status == http.StatusNoContent {
					resultTrip = trip
				}
				store.EXPECT().FillTripFromCalendar(mock.Anything, service.FillTripFromCalendarInput{
					TripPlanEdit: service.TripPlanEdit{Owner: owner, TripID: id, ExpectedVersion: current.PlanVersion},
				}).Return(resultTrip, tc.result, tc.err).Once()
				if tc.err == service.ErrTripConflict {
					store.EXPECT().GetTrip(mock.Anything, owner, id).Return(updated, nil).Once()
				}
			}
			if tc.status == http.StatusOK {
				wardrobe.EXPECT().ListItemsForBuilder(mock.Anything).Return([]service.Item{item}, nil).Once()
				wardrobe.EXPECT().ListOutfits(mock.Anything).Return(nil, nil).Once()
			}
			h := NewTripHandler(NewTripHandlerInput{Logger: slog.New(slog.DiscardHandler), Trips: service.NewTripService(store), Wardrobe: wardrobe})
			r := httptest.NewRequestWithContext(auth.SetInContext(t.Context(), auth.User{UserID: owner}), tc.method, "/?day=2027-06-12&fav=1&version=5", nil)
			r.SetPathValue("id", id.String())
			w := httptest.NewRecorder()

			if tc.method == http.MethodGet {
				h.Show(w, r)
			} else {
				r.Header.Set("HX-Request", "true")
				h.ImportCalendar(w, r)
			}

			require.Equal(t, tc.status, w.Code)
			if tc.method == http.MethodGet {
				assert.Contains(t, w.Body.String(), "/calendar-import?day=2027-06-12&amp;fav=1&amp;version=5")
			} else if tc.status == http.StatusOK {
				assert.Contains(t, w.Body.String(), "Calendar outfit")
				assert.Contains(t, w.Body.String(), "Linen trousers")
				assert.Contains(t, w.Body.String(), "Plan this look")
				assert.NotContains(t, w.Body.String(), "/calendar-import")
			} else if tc.status == http.StatusInternalServerError {
				assert.Equal(t, "none", w.Header().Get("HX-Reswap"))
			} else {
				assert.Empty(t, w.Body.String())
			}
		})
	}
}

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

func TestUnitTripDestinationForecast(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())
	today := todayUTC()
	lisbon := &service.Location{Name: "Lisbon", Latitude: 38.72, Longitude: -9.14}

	for _, tc := range []struct {
		name         string
		location     *service.Location
		departIn     int
		wantForecast bool
	}{
		{name: "destination in range uses its forecast", location: lisbon, departIn: 2, wantForecast: true},
		{name: "trip under way uses its forecast", location: lisbon, departIn: -1, wantForecast: true},
		{name: "last forecast day", location: lisbon, departIn: 15, wantForecast: true},
		{name: "beyond the forecast window", location: lisbon, departIn: 16},
		{name: "destination not found", departIn: 2},
	} {
		for _, page := range []string{"detail", "list"} {
			t.Run(tc.name+"/"+page, func(t *testing.T) {
				depart := today.AddDate(0, 0, tc.departIn)
				trip := service.Trip{ID: uuid.Must(uuid.NewV7()), Settings: service.TripSettings{
					Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 3), Bag: service.TripBagCarryOn, Location: tc.location,
				}}
				weather := mocks.NewMockTripForecaster(t)
				if tc.wantForecast {
					sunny := map[string]service.Weather{depart.Format(time.DateOnly): {Code: 0, TempMin: 14, TempMax: 20}}
					weather.EXPECT().ForecastAt(mock.Anything, 38.72, -9.14).Return(sunny, nil)
				}
				store := &tripFormStore{trip: trip, owner: owner}
				h := NewTripHandler(NewTripHandlerInput{Logger: slog.Default(), Trips: service.NewTripService(store), Wardrobe: emptyTripWardrobe{}, Weather: weather})

				target := "/trips"
				if page == "detail" {
					target = fmt.Sprintf("/trips/%s", trip.ID)
				}
				req := httptest.NewRequest(http.MethodGet, target, nil)
				req.SetPathValue("id", trip.ID.String())
				req = req.WithContext(auth.SetInContext(req.Context(), auth.User{UserID: owner, IsAuthenticated: true}))
				w := httptest.NewRecorder()
				if page == "detail" {
					h.Show(w, req)
				} else {
					h.List(w, req)
				}

				require.Equal(t, http.StatusOK, w.Code)
				require.Equal(t, tc.wantForecast, strings.Contains(w.Body.String(), "☀️ 20°"))
			})
		}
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
				h := NewTripHandler(NewTripHandlerInput{Logger: slog.Default(), Trips: service.NewTripService(store), Wardrobe: emptyTripWardrobe{}})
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
			name: "stale version", action: "extra", form: url.Values{"version": {"3"}, "item_ids": {item1.String()}},
			status: http.StatusConflict, message: "changed since you opened it",
			input: service.AddTripExtrasInput{TripPlanEdit: staleEdit, ItemIDs: []uuid.UUID{item1}},
		},
	} {
		for _, mode := range []string{"normal", "htmx"} {
			t.Run(fmt.Sprintf("%s/%s", tc.name, mode), func(t *testing.T) {
				store := &tripFormStore{trip: trip, owner: owner, batchResult: tc.result}
				h := NewTripHandler(NewTripHandlerInput{Logger: slog.Default(), Trips: service.NewTripService(store), Wardrobe: emptyTripWardrobe{}})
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
	h := NewTripHandler(NewTripHandlerInput{Logger: slog.Default(), Trips: service.NewTripService(store), Wardrobe: emptyTripWardrobe{}})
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

func TestUnitSplitTrips(t *testing.T) {
	today := time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)
	active := service.Trip{ID: uuid.Must(uuid.NewV7()), Settings: service.TripSettings{Depart: today.AddDate(0, 0, -1), Return: today.AddDate(0, 0, 2)}}
	soon := service.Trip{ID: uuid.Must(uuid.NewV7()), Settings: service.TripSettings{Depart: today.AddDate(0, 0, 3), Return: today.AddDate(0, 0, 6)}}
	far := service.Trip{ID: uuid.Must(uuid.NewV7()), Settings: service.TripSettings{Depart: today.AddDate(0, 0, 20), Return: today.AddDate(0, 0, 25)}}
	old := service.Trip{ID: uuid.Must(uuid.NewV7()), Settings: service.TripSettings{Depart: today.AddDate(0, 0, -20), Return: today.AddDate(0, 0, -18)}}

	for _, tt := range []struct {
		name       string
		trips      []service.Trip
		wantNextID string
		wantPast   int
	}{
		{name: "soonest non-past trip is next", trips: []service.Trip{old, far, soon, active}, wantNextID: active.ID.String(), wantPast: 1},
		{name: "all past leaves no next trip", trips: []service.Trip{old}, wantPast: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			next, past := splitTrips(tt.trips, today)
			if tt.wantNextID == "" {
				require.Nil(t, next)
			} else {
				require.NotNil(t, next)
				require.Equal(t, tt.wantNextID, next.ID.String())
			}
			require.Len(t, past, tt.wantPast)
		})
	}
}

func TestUnitTripFill(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())
	depart := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	trip := service.Trip{ID: uuid.Must(uuid.NewV7()), PlanVersion: 1, Settings: service.TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 3), Bag: service.TripBagCarryOn}}
	job := service.JobSnapshot{ID: uuid.Must(uuid.NewV7()), Status: service.JobStatusQueued}

	for _, hx := range []bool{false, true} {
		mode := "normal"
		if hx {
			mode = "htmx"
		}
		t.Run(mode, func(t *testing.T) {
			store := &tripDraftStore{trip: trip, owner: owner}
			svc := service.NewTripService(store).WithDrafts(nil, tripDispatcher{job: job}, nil)
			h := NewTripHandler(NewTripHandlerInput{Logger: slog.Default(), Trips: svc, Wardrobe: emptyTripWardrobe{}})
			req := httptest.NewRequest(http.MethodPost, pages.TripURL(trip.ID)+"/fill", nil)
			req.SetPathValue("id", trip.ID.String())
			if hx {
				req.Header.Set("HX-Request", "true")
			}
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: owner, IsAuthenticated: true}))
			w := httptest.NewRecorder()
			h.Fill(w, req)

			if hx {
				require.Equal(t, http.StatusOK, w.Code)
				require.Contains(t, w.Body.String(), `id="trip-fill"`)
				require.Contains(t, w.Body.String(), "/fill/"+job.ID.String())
			} else {
				require.Equal(t, http.StatusSeeOther, w.Code)
				require.Equal(t, pages.TripURL(trip.ID)+"?fill="+job.ID.String(), w.Header().Get("Location"))
			}
		})
	}
}

func TestUnitTripFillStatus(t *testing.T) {
	owner := uuid.Must(uuid.NewV7())
	depart := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	trip := service.Trip{ID: uuid.Must(uuid.NewV7()), PlanVersion: 1, Settings: service.TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 3), Bag: service.TripBagCarryOn}}
	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}
	jobID := uuid.Must(uuid.NewV7())
	payload, err := json.Marshal(jobpayloads.TripSuggestState{TripID: trip.ID, PlanVersion: 1})
	require.NoError(t, err)

	filledDay := service.TripDay{Date: depart.AddDate(0, 0, 1), Title: "Beach", ItemIDs: []uuid.UUID{item.ID}}
	for _, tt := range []struct {
		name       string
		jobStatus  string
		resultDays []service.TripDay
		tripDays   []service.TripDay
		leftOut    []service.TripLeftOut
		wantBody   string
		wantLoc    string
		wantCode   int
	}{
		{name: "still queued keeps polling", jobStatus: service.JobStatusQueued, wantCode: http.StatusOK, wantBody: "/fill/" + jobID.String()},
		{name: "completed fills empty days", jobStatus: service.JobStatusCompleted, resultDays: []service.TripDay{filledDay}, wantCode: http.StatusNoContent, wantLoc: pages.TripURL(trip.ID) + "?status=" + url.QueryEscape("Filled 1 day")},
		{name: "completed with nothing empty says so", jobStatus: service.JobStatusCompleted, resultDays: []service.TripDay{filledDay}, tripDays: []service.TripDay{{Date: filledDay.Date, Title: "Already there", ItemIDs: []uuid.UUID{item.ID}}}, wantCode: http.StatusNoContent, wantLoc: pages.TripURL(trip.ID) + "?status=" + url.QueryEscape("No empty days to fill")},
		{name: "names pieces left out for fit", jobStatus: service.JobStatusCompleted, resultDays: []service.TripDay{filledDay}, leftOut: []service.TripLeftOut{{Name: "Rust Bomber Jacket", Level: service.FitBadly}, {Name: "Grey Tee", Level: service.FitDoesntFit}}, wantCode: http.StatusNoContent, wantLoc: pages.TripURL(trip.ID) + "?status=" + url.QueryEscape("Filled 1 day · Left out for fit: Rust Bomber Jacket (Fits badly), Grey Tee (Doesn't fit)")},
		{name: "failed shows an error", jobStatus: service.JobStatusFailed, wantCode: http.StatusOK, wantBody: "Could not fill the empty days"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			trip := trip
			trip.Days = tt.tripDays
			job := service.JobSnapshot{ID: jobID, UserID: owner, Status: tt.jobStatus, Payload: payload}
			if tt.jobStatus == service.JobStatusCompleted {
				job.Result = tripDraftResultJSON(t, trip, tt.resultDays, tt.leftOut...)
			}
			store := &tripDraftStore{trip: trip, owner: owner, job: job, items: []service.Item{item}}
			svc := service.NewTripService(store).WithDrafts(nil, tripDispatcher{job: job}, nil)
			h := NewTripHandler(NewTripHandlerInput{Logger: slog.Default(), Trips: svc, Wardrobe: emptyTripWardrobe{}})
			req := httptest.NewRequest(http.MethodGet, pages.TripURL(trip.ID)+"/fill/"+jobID.String(), nil)
			req.SetPathValue("id", trip.ID.String())
			req.SetPathValue("jobID", jobID.String())
			req.Header.Set("HX-Request", "true")
			req = req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: owner, IsAuthenticated: true}))
			w := httptest.NewRecorder()
			h.FillStatus(w, req)

			require.Equal(t, tt.wantCode, w.Code)
			if tt.wantBody != "" {
				require.Contains(t, w.Body.String(), tt.wantBody)
			}
			if tt.wantLoc != "" {
				require.Equal(t, tt.wantLoc, w.Header().Get("HX-Redirect"))
			}
		})
	}
}

func TestUnitLeftOutForFit(t *testing.T) {
	t.Parallel()

	left := func(names ...string) []service.TripLeftOut {
		out := make([]service.TripLeftOut, len(names))
		for i, n := range names {
			out[i] = service.TripLeftOut{Name: n, Level: service.FitBadly}
		}
		return out
	}
	tests := []struct {
		name string
		in   []service.TripLeftOut
		want string
	}{
		{name: "none", want: ""},
		{name: "one", in: left("Coat"), want: " · Left out for fit: Coat (Fits badly)"},
		{name: "three", in: left("A", "B", "C"), want: " · Left out for fit: A (Fits badly), B (Fits badly), C (Fits badly)"},
		{name: "more than three", in: left("A", "B", "C", "D", "E"), want: " · Left out for fit: A (Fits badly), B (Fits badly), C (Fits badly) and 2 more"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, leftOutForFit(tt.in))
		})
	}
}

// Stand in for the database; validation, error mapping and HTML rendering are real.
func (s *tripFormStore) ListTrips(_ context.Context, owner uuid.UUID) ([]service.Trip, error) {
	if owner != s.owner {
		return nil, service.ErrNotFound
	}
	return []service.Trip{s.trip}, nil
}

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

type tripDraftStore struct {
	service.TripStore
	trip  service.Trip
	owner uuid.UUID
	job   service.JobSnapshot
	items []service.Item
}

func (s *tripDraftStore) GetTrip(_ context.Context, owner, id uuid.UUID) (service.Trip, error) {
	if owner != s.owner || id != s.trip.ID {
		return service.Trip{}, service.ErrNotFound
	}
	return s.trip, nil
}

func (s *tripDraftStore) GetTripDraftJob(_ context.Context, owner, jobID uuid.UUID) (service.JobSnapshot, error) {
	if owner != s.owner || jobID != s.job.ID {
		return service.JobSnapshot{}, service.ErrNotFound
	}
	return s.job, nil
}

func (s *tripDraftStore) ListTripDraftWardrobe(_ context.Context, owner uuid.UUID) ([]service.Item, error) {
	return s.items, nil
}

func (s *tripDraftStore) ApplyTripDraft(_ context.Context, _ service.ApplyTripDraftInput) (service.Trip, error) {
	return s.trip, nil
}

type tripDispatcher struct {
	job service.JobSnapshot
}

func (d tripDispatcher) EnqueueTripSuggest(context.Context, service.EnqueueTripSuggestInput) (service.JobSnapshot, error) {
	return d.job, nil
}

func tripDraftResultJSON(t *testing.T, trip service.Trip, days []service.TripDay, leftOut ...service.TripLeftOut) []byte {
	t.Helper()
	result, err := json.Marshal(struct {
		Plan    service.TripDraftPlan `json:"plan"`
		Days    []service.TripDay     `json:"days"`
		Notes   string                `json:"notes,omitempty"`
		LeftOut []service.TripLeftOut `json:"left_out,omitempty"`
	}{
		Plan:    trip.DraftPlan(),
		Days:    days,
		LeftOut: leftOut,
	})
	require.NoError(t, err)
	return result
}
