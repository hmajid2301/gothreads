package handlers

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	servicemocks "gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitTripLaundryWash(t *testing.T) {
	env := newTripBuilderEnv()
	tee := uuid.Must(uuid.NewV7())
	jeans := uuid.Must(uuid.NewV7())
	trip := env.trip
	trip.Pieces = []service.TripPiece{{Item: service.Item{ID: tee, Name: "Tee"}}, {Item: service.Item{ID: jeans, Name: "Jeans"}}}

	for _, tc := range []struct {
		name       string
		form       url.Values
		wantIDs    []uuid.UUID
		wantStatus int
		wantBody   string
	}{
		{name: "washes trip pieces", form: url.Values{"item_ids": {tee.String(), jeans.String()}}, wantIDs: []uuid.UUID{tee, jeans}, wantStatus: http.StatusOK, wantBody: "Marked washed: 2 items"},
		{name: "rejects items not on the trip", form: url.Values{"item_ids": {tee.String(), uuid.Must(uuid.NewV7()).String()}}, wantStatus: http.StatusNotFound, wantBody: "no longer available"},
		{name: "needs an item", form: url.Values{}, wantStatus: http.StatusUnprocessableEntity, wantBody: "Choose at least one item"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := servicemocks.NewMockTripStore(t)
			store.EXPECT().GetTrip(mock.Anything, env.owner, trip.ID).Return(trip, nil)
			washer := mocks.NewMockItemBulkService(t)
			if tc.wantIDs != nil {
				washer.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkWashed, IDs: tc.wantIDs}).Return(service.BulkResult{Count: len(tc.wantIDs)}, nil)
			}
			h := tripLaundryHandler(store, washer)

			w := httptest.NewRecorder()
			h.WashLaundry(w, env.request(t, http.MethodPost, "../../laundry/wash", tc.form))

			require.Equal(t, tc.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tc.wantBody)
			assert.Contains(t, w.Body.String(), `id="trip-workspace"`)
		})
	}
}

func TestUnitTripLaundryIgnore(t *testing.T) {
	env := newTripBuilderEnv()
	tee := uuid.Must(uuid.NewV7())
	for _, tc := range []struct {
		name       string
		form       url.Values
		err        error
		call       bool
		wantStatus int
		wantBody   string
	}{
		{name: "ignores with the trip version", form: url.Values{"item_id": {tee.String()}, "version": {"4"}}, call: true, wantStatus: http.StatusOK},
		{name: "stale version", form: url.Values{"item_id": {tee.String()}, "version": {"3"}}, call: true, err: service.ErrTripConflict, wantStatus: http.StatusConflict, wantBody: "changed since you opened it"},
		{name: "missing version", form: url.Values{"item_id": {tee.String()}}, wantStatus: http.StatusConflict, wantBody: "changed since you opened it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := servicemocks.NewMockTripStore(t)
			store.EXPECT().GetTrip(mock.Anything, env.owner, env.trip.ID).Return(env.trip, nil)
			if tc.call {
				version := int64(4)
				if tc.err != nil {
					version = 3
				}
				store.EXPECT().IgnoreTripLaundry(mock.Anything, service.TripIgnoreLaundryInput{
					TripPlanEdit: service.TripPlanEdit{Owner: env.owner, TripID: env.trip.ID, ExpectedVersion: version}, ItemID: tee,
				}).Return(env.trip, tc.err)
			}
			h := tripLaundryHandler(store, mocks.NewMockItemBulkService(t))

			w := httptest.NewRecorder()
			h.IgnoreLaundry(w, env.request(t, http.MethodPost, "../../laundry/ignore", tc.form))

			require.Equal(t, tc.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tc.wantBody)
		})
	}
}

func TestUnitTripShowExtraCategory(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{raw: "Tops", want: "Tops"},
		{raw: "Socks"},
		{raw: ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			view := tripShowView(service.Trip{}, url.Values{"extra": {tc.raw}})
			assert.Equal(t, tc.want, view.ExtraCategory)
		})
	}
}

func tripLaundryHandler(store *servicemocks.MockTripStore, washer *mocks.MockItemBulkService) *TripHandler {
	return NewTripHandler(NewTripHandlerInput{
		Logger: slog.Default(), Trips: service.NewTripService(store), Wardrobe: emptyTripWardrobe{},
		Washer: washer, Validate: validator.New(),
	})
}
