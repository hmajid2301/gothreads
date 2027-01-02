package handlers_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCalendarHandler_AddEntries(t *testing.T) {
	t.Parallel()

	today := utcToday()
	day := today.AddDate(0, 0, 3)
	date := day.Format(time.DateOnly)
	work, gym, sleep := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	existing := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitID: sleep, OutfitName: "Sleep", Status: service.OutfitDayPlanned}
	added := func(id uuid.UUID, name string) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitID: id, OutfitName: name, Status: service.OutfitDayPlanned}
	}

	tests := []struct {
		name       string
		body       string
		setupMock  func(*mocks.MockCalendarService)
		wantStatus int
		wantInBody []string
	}{
		{
			name: "adds every outfit as a new entry",
			body: fmt.Sprintf(`{"date":%q,"outfit_ids":[%q,%q]}`, date, work, gym),
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return(nil, nil).Once()
				cal.EXPECT().SetEntry(mock.Anything, mock.MatchedBy(func(in service.CalendarSetEntryInput) bool {
					return in.Append && in.Ref == service.EntryRef{Day: day} && in.OutfitID == work
				})).Return(added(work, "Work"), nil).Once()
				cal.EXPECT().SetEntry(mock.Anything, mock.MatchedBy(func(in service.CalendarSetEntryInput) bool {
					return in.Append && in.OutfitID == gym
				})).Return(added(gym, "Gym"), nil).Once()
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{added(work, "Work"), added(gym, "Gym")}, nil)
				cal.EXPECT().ListRange(mock.Anything, day.AddDate(0, 0, -14), day.AddDate(0, 0, -1)).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Planned 2 outfits", fmt.Sprintf(`id="day-%s"`, date)},
		},
		{
			name: "skips outfits already on the day and repeats in the request",
			body: fmt.Sprintf(`{"date":%q,"outfit_ids":[%q,%q,%q]}`, date, sleep, work, work),
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{existing}, nil).Once()
				cal.EXPECT().SetEntry(mock.Anything, mock.MatchedBy(func(in service.CalendarSetEntryInput) bool {
					return in.OutfitID == work
				})).Return(added(work, "Work"), nil).Once()
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{existing, added(work, "Work")}, nil)
				cal.EXPECT().ListRange(mock.Anything, day.AddDate(0, 0, -14), day.AddDate(0, 0, -1)).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Planned Work · 1 already on this day"},
		},
		{
			name: "every outfit already on the day writes nothing",
			body: fmt.Sprintf(`{"date":%q,"outfit_ids":[%q]}`, date, sleep),
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{existing}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Already on this day"},
		},
		{
			name:       "no outfits shows form errors",
			body:       fmt.Sprintf(`{"date":%q,"outfit_ids":[]}`, date),
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{`role="alert"`, "outfit_ids"},
		},
		{
			name:       "bad date shows form errors",
			body:       fmt.Sprintf(`{"date":"tomorrow","outfit_ids":[%q]}`, work),
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{`role="alert"`, "date"},
		},
		{
			name: "unknown outfit",
			body: fmt.Sprintf(`{"date":%q,"outfit_ids":[%q]}`, date, work),
			setupMock: func(cal *mocks.MockCalendarService) {
				cal.EXPECT().GetEntries(mock.Anything, day).Return(nil, nil)
				cal.EXPECT().SetEntry(mock.Anything, mock.Anything).Return(service.OutfitDay{}, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Outfit not found"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			if tt.setupMock != nil {
				tt.setupMock(cal)
			}
			allowDayPane(outfits, weather)
			allowLastNight(cal, day)

			w := httptest.NewRecorder()
			handler.AddEntries(w, authedRequest(t, http.MethodPost, "/calendar/entries", strings.NewReader(tt.body), uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_LocalToday(t *testing.T) {
	t.Parallel()

	today := utcToday()
	tomorrow := today.AddDate(0, 0, 1)
	outfit := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		localToday string
		wantToday  time.Time
	}{
		{name: "no local date uses UTC today", wantToday: today},
		{name: "local date matching UTC", localToday: today.Format(time.DateOnly), wantToday: today},
		{name: "local date a day ahead of UTC", localToday: tomorrow.Format(time.DateOnly), wantToday: tomorrow},
		{name: "local date a day behind UTC", localToday: today.AddDate(0, 0, -1).Format(time.DateOnly), wantToday: today.AddDate(0, 0, -1)},
		{name: "local date too far ahead is ignored", localToday: today.AddDate(0, 0, 3).Format(time.DateOnly), wantToday: today},
		{name: "garbage local date is ignored", localToday: "soon", wantToday: today},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, weather := setupCalendarTest(t)
			allowDayPane(outfits, weather)
			allowLastNight(cal, tomorrow)
			cal.EXPECT().GetEntries(mock.Anything, tomorrow).Return(nil, nil)
			cal.EXPECT().SetEntry(mock.Anything, mock.MatchedBy(func(in service.CalendarSetEntryInput) bool {
				return in.Today.Equal(tt.wantToday)
			})).Return(service.OutfitDay{Day: tomorrow, OutfitID: outfit, OutfitName: "Work", Status: service.OutfitDayPlanned}, nil)
			body := fmt.Sprintf(`{"date":%q,"outfit_ids":[%q],"today":%q}`, tomorrow.Format(time.DateOnly), outfit, tt.localToday)

			w := httptest.NewRecorder()
			handler.AddEntries(w, authedRequest(t, http.MethodPost, "/calendar/entries", strings.NewReader(body), uuid.Must(uuid.NewV7())))

			assert.Equal(t, http.StatusOK, w.Code)
		})
	}
}

func utcToday() time.Time {
	y, m, d := time.Now().UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func allowDayPane(outfits *mocks.MockOutfitService, weather *mocks.MockCalendarForecaster) {
	weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
	outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{}, nil).Maybe()
	outfits.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil).Maybe()
	outfits.EXPECT().SuggestForDay(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
}
