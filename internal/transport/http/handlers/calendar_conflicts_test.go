package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCalendarHandler_EditDayConflicts(t *testing.T) {
	t.Parallel()

	y, m, d := time.Now().UTC().Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	day := today.AddDate(0, 0, 2)
	due := today.AddDate(0, 0, 4)
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Brown Work Boots", Category: "Shoes", AtRepair: true, RepairDueOn: &due}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark Straight Jeans", Category: "Bottoms"}
	chelsea := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chelsea Boots", Category: "Shoes"}
	entry := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitID: uuid.Must(uuid.NewV7()), OutfitName: "Rainy Commute", Status: service.OutfitDayPlanned, Items: []service.Item{boots, jeans}}
	worn := entry
	worn.Status = service.OutfitDayWorn
	open := true

	tests := []struct {
		name       string
		entries    []service.OutfitDay
		setupMock  func(deps conflictDeps)
		wantInBody []string
		notInBody  []string
	}{
		{
			name:    "names the shop and offers the freshest free piece",
			entries: []service.OutfitDay{entry},
			setupMock: func(deps conflictDeps) {
				deps.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{boots, jeans, chelsea}, nil)
				deps.worn.EXPECT().ListLastWornDates(mock.Anything).Return(map[uuid.UUID]time.Time{}, nil)
				deps.repairs.EXPECT().ListRepairs(mock.Anything, service.RepairFilter{Open: &open}).Return([]service.Repair{
					{ItemID: jeans.ID, DoneBy: "Tailor Joe"},
					{ItemID: boots.ID, DoneBy: "the cobbler"},
				}, nil)
			},
			wantInBody: []string{"Brown Work Boots are at the cobbler", "two days after this.", "Swap for Chelsea Boots", fmt.Sprintf(`hx-put="/calendar/entries/%s/items"`, entry.ID)},
		},
		{
			name:    "lookups failing still spell out the conflict",
			entries: []service.OutfitDay{entry},
			setupMock: func(deps conflictDeps) {
				deps.items.EXPECT().ListItems(mock.Anything).Return(nil, assert.AnError)
				deps.worn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, assert.AnError)
				deps.repairs.EXPECT().ListRepairs(mock.Anything, mock.Anything).Return(nil, assert.AnError)
			},
			wantInBody: []string{"Brown Work Boots are at repair", "Change outfit"},
			notInBody:  []string{"Swap for"},
		},
		{
			name:      "no conflict skips the lookups",
			entries:   []service.OutfitDay{worn},
			setupMock: func(conflictDeps) {},
			notInBody: []string{"data-conflict"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, deps := setupCalendarConflictTest(t)
			deps.cal.EXPECT().GetEntries(mock.Anything, day).Return(tt.entries, nil)
			deps.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
			deps.outfits.EXPECT().SuggestForDay(mock.Anything, day, 0, 3).Return(nil, nil)
			deps.weather.EXPECT().Forecast(mock.Anything).Return(nil, nil)
			tt.setupMock(deps)

			date := day.Format(time.DateOnly)
			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/calendar/days/%s/edit?panel=1", date), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", date)
			w := httptest.NewRecorder()

			handler.EditDay(w, req)

			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCalendarHandler_SetEntryItemsFromPanel(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	entryID := uuid.Must(uuid.NewV7())
	ref := service.EntryRef{Day: day, ID: entryID}
	boots, jeans, chelsea := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	before := service.OutfitDay{ID: entryID, Day: day, OutfitName: "Rainy Commute", Items: []service.Item{{ID: boots}, {ID: jeans}}}
	after := service.OutfitDay{ID: entryID, Day: day, OutfitName: "Rainy Commute", Status: service.OutfitDayPlanned, Swapped: true, Items: []service.Item{{ID: chelsea, Name: "Chelsea Boots"}, {ID: jeans}}}

	handler, deps := setupCalendarConflictTest(t)
	deps.cal.EXPECT().GetEntry(mock.Anything, ref).Return(&before, nil)
	deps.cal.EXPECT().SetEntryItems(mock.Anything, service.SetCalendarEntryItemsInput{Ref: ref, ItemIDs: []uuid.UUID{chelsea, jeans}}).Return(after, nil)
	deps.cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{after}, nil)
	deps.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
	deps.outfits.EXPECT().SuggestForDay(mock.Anything, day, 0, 3).Return(nil, nil)
	deps.weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()

	body := fmt.Sprintf(`{"date":"2026-12-25","item_ids":[%q,%q],"panel":true}`, chelsea, jeans)
	req := authedRequest(t, http.MethodPut, fmt.Sprintf("/calendar/entries/%s/items", entryID), strings.NewReader(body), uuid.Must(uuid.NewV7()))
	req.SetPathValue("entry", entryID.String())
	w := httptest.NewRecorder()

	handler.SetEntryItems(w, req)

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "calendar-day-changed, day-editor-close", w.Header().Get("HX-Trigger"))
	html := w.Body.String()
	for _, s := range []string{
		`id="day-panel" hx-swap-oob="innerHTML"`, "Rainy Commute", "Chelsea Boots",
		`id="day-2026-12-25" hx-swap-oob="true"`, "Swapped a piece for today", ">Undo</button>",
		fmt.Sprintf(`&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;],&#34;panel&#34;:true`, boots, jeans),
	} {
		assert.Contains(t, html, s)
	}
}

type conflictDeps struct {
	cal     *mocks.MockCalendarService
	outfits *mocks.MockOutfitService
	weather *mocks.MockCalendarForecaster
	items   *mocks.MockCalendarItems
	worn    *mocks.MockLastWornLister
	repairs *mocks.MockCalendarRepairs
}

func setupCalendarConflictTest(t *testing.T) (*handlers.CalendarHandler, conflictDeps) {
	t.Helper()

	deps := conflictDeps{
		cal:     mocks.NewMockCalendarService(t),
		outfits: mocks.NewMockOutfitService(t),
		weather: mocks.NewMockCalendarForecaster(t),
		items:   mocks.NewMockCalendarItems(t),
		worn:    mocks.NewMockLastWornLister(t),
		repairs: mocks.NewMockCalendarRepairs(t),
	}
	occasions := mocks.NewMockCalendarOccasions(t)
	occasions.EXPECT().Active(mock.Anything).Return(nil, nil).Maybe()
	handler := handlers.NewCalendarHandler(handlers.NewCalendarHandlerInput{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Calendar:  deps.cal,
		Outfits:   deps.outfits,
		Weather:   deps.weather,
		Occasions: occasions,
		Items:     deps.items,
		LastWorn:  deps.worn,
		Repairs:   deps.repairs,
		Validate:  httptransport.NewRequestValidator(),
	})
	return handler, deps
}
