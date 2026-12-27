package handlers

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	servicemocks "gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitTripBuilderShow(t *testing.T) {
	env := newTripBuilderEnv()
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White tee", Category: "Tops"}
	planned := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Office", Items: []service.Item{tee}}
	draft := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Rainy layers", IsDraft: true, Items: []service.Item{tee}}

	for _, tc := range []struct {
		name  string
		day   service.TripDay
		draft uuid.UUID
		load  *service.Outfit
		want  []string
	}{
		{
			name: "draft link reopens the draft", day: service.TripDay{Date: env.day}, draft: draft.ID, load: &draft,
			want: []string{"Rainy layers", env.path("draft"), "Save outfit &amp; plan Sat 9"},
		},
		{
			name: "planned day edits its outfit", day: service.TripDay{Date: env.day, OutfitID: planned.ID, ItemIDs: []uuid.UUID{tee.ID}}, load: &planned,
			want: []string{"Office", fmt.Sprintf(`name="edit_outfit_id" value="%s"`, planned.ID), "Save outfit &amp; plan Sat 9"},
		},
		{
			name: "proposed look is prefilled", day: service.TripDay{Date: env.day, Proposed: true, Title: "Museum day", ItemIDs: []uuid.UUID{tee.ID}},
			want: []string{"Museum day", tee.ID.String(), env.path("draft")},
		},
		{
			name: "empty day starts fresh", day: service.TripDay{Date: env.day},
			want: []string{env.path("draft"), "Save outfit &amp; plan Sat 9"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trip := env.trip
			trip.Days = []service.TripDay{tc.day}
			store := servicemocks.NewMockTripStore(t)
			outfits := mocks.NewMockTripBuilderOutfits(t)
			store.EXPECT().GetTrip(mock.Anything, env.owner, trip.ID).Return(trip, nil)
			store.EXPECT().GetTripBuilderDraft(mock.Anything, service.TripBuilderDay{Owner: env.owner, TripID: trip.ID, Day: env.day}).Return(tc.draft, nil)
			outfits.EXPECT().ListItemsForBuilder(mock.Anything).Return([]service.Item{tee}, nil)
			if tc.load != nil {
				outfits.EXPECT().GetOutfit(mock.Anything, tc.load.ID).Return(*tc.load, nil)
			}
			h := env.handler(store, outfits)

			w := httptest.NewRecorder()
			h.Build(w, env.request(t, http.MethodGet, "build", nil))

			require.Equal(t, http.StatusOK, w.Code)
			for _, want := range tc.want {
				assert.Contains(t, w.Body.String(), want)
			}
		})
	}
}

func TestUnitTripBuilderSave(t *testing.T) {
	env := newTripBuilderEnv()
	tee := uuid.Must(uuid.NewV7())
	edit := uuid.Must(uuid.NewV7())

	for _, tc := range []struct {
		name       string
		form       url.Values
		want       service.TripBuilderSaveInput
		err        error
		wantStatus int
		wantHeader string
		wantBody   string
	}{
		{
			name: "saves and returns to the trip day",
			form: url.Values{"version": {"4"}, "name": {"Rainy layers"}, "item_ids": {tee.String()}},
			want: service.TripBuilderSaveInput{
				TripPlanEdit: service.TripPlanEdit{Owner: env.owner, TripID: env.trip.ID, ExpectedVersion: 4},
				Day:          env.day, Today: clock.TodayAt(time.Now(), time.UTC),
				Outfit: service.CreateOutfitInput{Name: "Rainy layers", ItemIDs: []uuid.UUID{tee}},
			},
			wantStatus: http.StatusOK,
			wantHeader: fmt.Sprintf("/trips/%s?status=Rainy+layers+planned+for+Sat+9#trip-day-2027-01-09", env.trip.ID),
		},
		{
			name: "edits the planned outfit",
			form: url.Values{"version": {"4"}, "name": {"Office"}, "item_ids": {tee.String()}, "edit_outfit_id": {edit.String()}},
			want: service.TripBuilderSaveInput{
				TripPlanEdit: service.TripPlanEdit{Owner: env.owner, TripID: env.trip.ID, ExpectedVersion: 4},
				Day:          env.day, Today: clock.TodayAt(time.Now(), time.UTC), EditOutfitID: edit,
				Outfit: service.CreateOutfitInput{Name: "Office", ItemIDs: []uuid.UUID{tee}},
			},
			wantStatus: http.StatusOK,
			wantHeader: fmt.Sprintf("/trips/%s?status=Office+planned+for+Sat+9#trip-day-2027-01-09", env.trip.ID),
		},
		{
			name: "stale trip is a conflict",
			form: url.Values{"version": {"3"}, "name": {"Office"}, "item_ids": {tee.String()}},
			want: service.TripBuilderSaveInput{
				TripPlanEdit: service.TripPlanEdit{Owner: env.owner, TripID: env.trip.ID, ExpectedVersion: 3},
				Day:          env.day, Today: clock.TodayAt(time.Now(), time.UTC),
				Outfit: service.CreateOutfitInput{Name: "Office", ItemIDs: []uuid.UUID{tee}},
			},
			err:        service.ErrTripConflict,
			wantStatus: http.StatusConflict,
			wantBody:   "This trip changed since you opened it",
		},
		{name: "needs an item", form: url.Values{"version": {"4"}}, wantStatus: http.StatusBadRequest},
		{name: "needs a version", form: url.Values{"item_ids": {tee.String()}}, wantStatus: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := servicemocks.NewMockTripStore(t)
			store.EXPECT().GetTrip(mock.Anything, env.owner, env.trip.ID).Return(env.trip, nil)
			if tc.want.Day != (time.Time{}) {
				store.EXPECT().PlanTripBuilderLook(mock.Anything, mock.MatchedBy(func(in service.TripBuilderSaveInput) bool {
					return assert.ObjectsAreEqual(tc.want.TripPlanEdit, in.TripPlanEdit) && in.Day.Equal(tc.want.Day) && in.Today.Equal(tc.want.Today) &&
						in.EditOutfitID == tc.want.EditOutfitID && in.Outfit.Name == tc.want.Outfit.Name && assert.ObjectsAreEqual(tc.want.Outfit.ItemIDs, in.Outfit.ItemIDs)
				})).Return(env.trip, tc.err)
			}
			h := env.handler(store, mocks.NewMockTripBuilderOutfits(t))

			w := httptest.NewRecorder()
			h.SaveBuild(w, env.request(t, http.MethodPost, "build", tc.form))

			require.Equal(t, tc.wantStatus, w.Code)
			assert.Equal(t, tc.wantHeader, w.Header().Get("HX-Redirect"))
			assert.Contains(t, w.Body.String(), tc.wantBody)
		})
	}
}

func TestUnitTripBuilderAutosave(t *testing.T) {
	env := newTripBuilderEnv()
	tee := uuid.Must(uuid.NewV7())
	draft := uuid.Must(uuid.NewV7())
	store := servicemocks.NewMockTripStore(t)
	store.EXPECT().GetTrip(mock.Anything, env.owner, env.trip.ID).Return(env.trip, nil)
	store.EXPECT().SaveTripBuilderDraft(mock.Anything, mock.MatchedBy(func(in service.TripBuilderSaveInput) bool {
		return in.Owner == env.owner && in.TripID == env.trip.ID && in.ExpectedVersion == 0 && in.Day.Equal(env.day) && assert.ObjectsAreEqual([]uuid.UUID{tee}, in.Outfit.ItemIDs)
	})).Return(draft, nil)
	h := env.handler(store, mocks.NewMockTripBuilderOutfits(t))

	w := httptest.NewRecorder()
	h.SaveDraft(w, env.request(t, http.MethodPost, "draft", url.Values{"item_ids": {tee.String()}, "version": {"4"}}))

	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), ">Saved<")
	assert.Contains(t, w.Body.String(), fmt.Sprintf(`hx-post="/outfits/%s/add-item/link"`, draft))
}

func TestUnitTripBuilderSuggest(t *testing.T) {
	env := newTripBuilderEnv()
	packed, jobID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	trip := env.trip
	trip.Pieces = []service.TripPiece{{Item: service.Item{ID: packed}}}

	for _, tc := range []struct {
		name     string
		form     url.Values
		wantOnly []uuid.UUID
	}{
		{name: "bag only limits picks to packed items", form: url.Values{"bag_only": {"1"}, "brief": {"museum"}}, wantOnly: []uuid.UUID{packed}},
		{name: "all wardrobe", form: url.Values{"brief": {"museum"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := servicemocks.NewMockTripStore(t)
			store.EXPECT().GetTrip(mock.Anything, env.owner, trip.ID).Return(trip, nil)
			outfits := mocks.NewMockTripBuilderOutfits(t)
			outfits.EXPECT().EnqueueSuggestOutfit(mock.Anything, env.owner, mock.MatchedBy(func(req service.SuggestOutfitRequest) bool {
				return req.Brief == "museum" && strings.HasPrefix(req.Context, "Trip to Lisbon on Sat 9 Jan") && assert.ObjectsAreEqual(tc.wantOnly, req.OnlyItemIDs)
			})).Return(jobID, nil)
			h := env.handler(store, outfits)

			w := httptest.NewRecorder()
			h.Suggest(w, env.request(t, http.MethodPost, "suggest", tc.form))

			require.Equal(t, http.StatusOK, w.Code)
			assert.Contains(t, w.Body.String(), "Outfit suggestion started")
			assert.JSONEq(t, fmt.Sprintf(`{"outfit-suggest-started":{"id":%q}}`, jobID), w.Header().Get("HX-Trigger"))
		})
	}
}

func TestUnitTripBuilderReturnTo(t *testing.T) {
	trip := service.Trip{ID: uuid.Must(uuid.NewV7())}
	other := uuid.Must(uuid.NewV7())
	for _, tc := range []struct {
		raw, want string
		ok        bool
	}{
		{raw: fmt.Sprintf("/trips/%s/days/2027-01-10/build", trip.ID), want: fmt.Sprintf("/trips/%s/days/2027-01-10/build", trip.ID), ok: true},
		{raw: fmt.Sprintf("/trips/%s", trip.ID), want: fmt.Sprintf("/trips/%s", trip.ID), ok: true},
		{raw: "/trips", want: "/trips", ok: true},
		{raw: fmt.Sprintf("/trips/%s/days/2027-01-10/build", other)},
		{raw: fmt.Sprintf("/trips/%s/days/soon/build", trip.ID)},
		{raw: fmt.Sprintf("/trips/%s?x=1", trip.ID)},
		{raw: "//evil.example/trips"},
		{raw: "https://evil.example/"},
		{raw: ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			got, ok := tripBuilderReturnTo(trip, tc.raw)

			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

type tripBuilderEnv struct {
	owner uuid.UUID
	day   time.Time
	trip  service.Trip
}

func newTripBuilderEnv() tripBuilderEnv {
	day := time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC)
	return tripBuilderEnv{
		owner: uuid.Must(uuid.NewV7()),
		day:   day,
		trip: service.Trip{ID: uuid.Must(uuid.NewV7()), PlanVersion: 4, Settings: service.TripSettings{
			Destination: "Lisbon", Depart: day.AddDate(0, 0, -1), Return: day.AddDate(0, 0, 1), Bag: service.TripBagCarryOn,
		}},
	}
}

func (e tripBuilderEnv) path(action string) string {
	return fmt.Sprintf("/trips/%s/days/2027-01-09/%s", e.trip.ID, action)
}

func (e tripBuilderEnv) handler(store *servicemocks.MockTripStore, outfits *mocks.MockTripBuilderOutfits) *TripHandler {
	return NewTripHandler(NewTripHandlerInput{
		Logger: slog.Default(), Trips: service.NewTripService(store), Wardrobe: emptyTripWardrobe{},
		Outfits: outfits, Validate: validator.New(),
	})
}

func (e tripBuilderEnv) request(t *testing.T, method, action string, form url.Values) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, e.path(action), strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.SetPathValue("id", e.trip.ID.String())
	req.SetPathValue("date", "2027-01-09")
	return req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: e.owner, IsAuthenticated: true}))
}
