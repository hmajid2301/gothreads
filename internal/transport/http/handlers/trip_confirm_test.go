package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	servicemocks "gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitTripConfirmDays(t *testing.T) {
	env := newTripBuilderEnv()
	closest := uuid.Must(uuid.NewV7())
	edit := service.TripPlanEdit{Owner: env.owner, TripID: env.trip.ID, ExpectedVersion: env.trip.PlanVersion}
	tooMany := make([]string, 15)
	for i := range tooMany {
		tooMany[i] = "2027-01-09"
	}

	for _, tc := range []struct {
		name    string
		form    url.Values
		want    []service.ConfirmTripDay
		status  int
		message string
		reused  bool
	}{
		{
			name: "use closest saved outfit instead",
			form: url.Values{"version": {"4"}, "days[]": {"2027-01-09"}, "name_2027-01-09": {"  Museum  "}, "outfit_2027-01-09": {closest.String()}},
			want: []service.ConfirmTripDay{{Date: env.day, Name: "Museum", OutfitID: closest}}, status: http.StatusOK,
		},
		{
			name: "named new outfit",
			form: url.Values{"version": {"4"}, "days[]": {"2027-01-09", "2027-01-10"}, "name_2027-01-10": {"Dinner"}},
			want: []service.ConfirmTripDay{{Date: env.day}, {Date: env.day.AddDate(0, 0, 1), Name: "Dinner"}}, status: http.StatusOK,
		},
		{
			name: "exact match shows a linked toast",
			form: url.Values{"version": {"4"}, "days[]": {"2027-01-09"}},
			want: []service.ConfirmTripDay{{Date: env.day}}, status: http.StatusOK,
			message: "Used your existing outfit", reused: true,
		},
		{
			name:   "malformed outfit id",
			form:   url.Values{"version": {"4"}, "days[]": {"2027-01-09"}, "outfit_2027-01-09": {"nope"}},
			status: http.StatusUnprocessableEntity, message: "Choose an item or saved outfit",
		},
		{
			name:   "malformed date",
			form:   url.Values{"version": {"4"}, "days[]": {"2027-02-31"}},
			status: http.StatusUnprocessableEntity, message: "Choose a date within this trip.",
		},
		{
			name:   "name too long",
			form:   url.Values{"version": {"4"}, "days[]": {"2027-01-09"}, "name_2027-01-09": {strings.Repeat("a", 256)}},
			status: http.StatusUnprocessableEntity, message: "255 characters",
		},
		{
			name:   "more than 14 days",
			form:   url.Values{"version": {"4"}, "days[]": tooMany},
			status: http.StatusUnprocessableEntity, message: "Choose a date within this trip.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := servicemocks.NewMockTripStore(t)
			store.EXPECT().GetTrip(mock.Anything, env.owner, env.trip.ID).Return(env.trip, nil)
			if tc.want != nil {
				result := env.trip
				if tc.reused {
					result.ReusedOutfits = []service.Outfit{{ID: closest, Name: "Navy Knit", Reused: true}}
				}
				store.EXPECT().ConfirmTripDays(mock.Anything, service.ConfirmTripDaysInput{TripPlanEdit: edit, Today: clock.TodayAt(time.Now(), time.UTC), Days: tc.want}).Return(result, nil)
			}
			h := env.handler(store, mocks.NewMockTripBuilderOutfits(t))

			w := httptest.NewRecorder()
			h.ConfirmTripDays(w, confirmRequest(t, env, tc.form))

			require.Equal(t, tc.status, w.Code)
			require.Contains(t, w.Body.String(), tc.message)
			if tc.reused {
				require.Contains(t, w.Body.String(), "Navy Knit")
				require.Contains(t, w.Body.String(), fmt.Sprintf(`href="/outfits/%s"`, closest))
			}
		})
	}
}

func confirmRequest(t *testing.T, env tripBuilderEnv, form url.Values) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/trips/%s/confirm", env.trip.ID), strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.SetPathValue("id", env.trip.ID.String())
	return req.WithContext(auth.SetInContext(t.Context(), auth.User{UserID: env.owner, IsAuthenticated: true}))
}
