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

	day := time.Date(2099, 1, 3, 0, 0, 0, 0, time.UTC)
	due := time.Date(2099, 1, 5, 0, 0, 0, 0, time.UTC)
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
			name:    "names the newest shop and offers the freshest free piece",
			entries: []service.OutfitDay{entry},
			setupMock: func(deps conflictDeps) {
				deps.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{boots, jeans, chelsea}, nil)
				deps.worn.EXPECT().ListLastWornDates(mock.Anything).Return(map[uuid.UUID]time.Time{}, nil)
				deps.repairs.EXPECT().ListRepairs(mock.Anything, service.RepairFilter{Open: &open}).Return([]service.Repair{
					{ItemID: jeans.ID, DoneBy: "Tailor Joe"},
					{ItemID: boots.ID},
					{ItemID: boots.ID, DoneBy: "the cobbler"},
					{ItemID: boots.ID, DoneBy: "Old Cobbler"},
				}, nil)
			},
			wantInBody: []string{"Brown Work Boots · at the cobbler", "two days after this.", "Swap for Chelsea Boots", fmt.Sprintf(`hx-put="/calendar/entries/%s/items?panel=1"`, entry.ID)},
			notInBody:  []string{"Old Cobbler"},
		},
		{
			name:    "lookups failing still spell out the conflict",
			entries: []service.OutfitDay{entry},
			setupMock: func(deps conflictDeps) {
				deps.items.EXPECT().ListItems(mock.Anything).Return(nil, assert.AnError)
				deps.worn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, assert.AnError)
				deps.repairs.EXPECT().ListRepairs(mock.Anything, mock.Anything).Return(nil, assert.AnError)
			},
			wantInBody: []string{"Brown Work Boots · at repair", "Change outfit"},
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
			deps.outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{}, nil)
			deps.outfits.EXPECT().SuggestForDay(mock.Anything, day, 0, 3).Return(nil, nil)
			deps.weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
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

func TestUnitCalendarHandler_SetEntryItemsPanel(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	entryID := uuid.Must(uuid.NewV7())
	ref := service.EntryRef{Day: day, ID: entryID}
	boots, jeans, chelsea := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	before := service.OutfitDay{ID: entryID, Day: day, OutfitName: "Rainy Commute", Items: []service.Item{{ID: boots}, {ID: jeans}}}
	after := service.OutfitDay{ID: entryID, Day: day, OutfitName: "Rainy Commute", Status: service.OutfitDayPlanned, Swapped: true, Items: []service.Item{{ID: chelsea, Name: "Chelsea Boots", Category: "Shoes"}, {ID: jeans}}}
	undoVals := fmt.Sprintf(`&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;]`, boots, jeans)

	tests := []struct {
		name        string
		query       string
		setupMock   func(deps conflictDeps)
		wantTrigger string
		wantInBody  []string
		notInBody   []string
	}{
		{
			name:  "a month drawer swap redraws the drawer and the month cell",
			query: "?panel=1",
			setupMock: func(deps conflictDeps) {
				deps.cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{after}, nil)
				deps.outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{}, nil)
				deps.outfits.EXPECT().SuggestForDay(mock.Anything, day, 0, 3).Return(nil, nil)
				deps.weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
			},
			wantTrigger: "calendar-day-changed",
			wantInBody: []string{
				`id="day-editor" hx-swap-oob="innerHTML"`, "Rainy Commute", "Chelsea Boots",
				`id="day-2026-12-25" hx-swap-oob="true"`, "md:min-h-24", "Swapped a piece for today", ">Undo</button>",
				fmt.Sprintf(`/calendar/entries/%s/items?panel=1"`, entryID), undoVals,
			},
			notInBody: []string{"day-panel", "lg:min-h-64"},
		},
		{
			name:  "a week drawer swap keeps the week cell and the week query",
			query: "?panel=1&view=week",
			setupMock: func(deps conflictDeps) {
				deps.cal.EXPECT().GetEntries(mock.Anything, day).Return([]service.OutfitDay{after}, nil)
				deps.outfits.EXPECT().BrowseOutfits(mock.Anything, mock.Anything).Return(service.OutfitBrowse{}, nil)
				deps.outfits.EXPECT().SuggestForDay(mock.Anything, day, 0, 3).Return(nil, nil)
				deps.weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
			},
			wantTrigger: "calendar-day-changed",
			wantInBody: []string{
				`id="day-editor" hx-swap-oob="innerHTML"`, `id="day-2026-12-25" hx-swap-oob="true"`, "lg:min-h-64",
				fmt.Sprintf(`/calendar/entries/%s/items?panel=1&amp;view=week`, entryID),
			},
			notInBody: []string{"md:min-h-24"},
		},
		{
			name:        "drawer swap closes the drawer and leaves the panel out",
			setupMock:   func(conflictDeps) {},
			wantTrigger: "calendar-day-changed, day-editor-close",
			wantInBody:  []string{"Swapped a piece for today", ">Undo</button>", undoVals},
			notInBody:   []string{"day-panel", "hx-swap-oob=\"true\" id=\"day-", "panel=1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, deps := setupCalendarConflictTest(t)
			deps.cal.EXPECT().GetEntry(mock.Anything, ref).Return(&before, nil)
			deps.cal.EXPECT().SetEntryItems(mock.Anything, service.SetCalendarEntryItemsInput{Ref: ref, ItemIDs: []uuid.UUID{chelsea, jeans}}).Return(after, nil)
			tt.setupMock(deps)

			body := fmt.Sprintf(`{"date":"2026-12-25","item_ids":[%q,%q]}`, chelsea, jeans)
			req := authedRequest(t, http.MethodPut, fmt.Sprintf("/calendar/entries/%s/items%s", entryID, tt.query), strings.NewReader(body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("entry", entryID.String())
			w := httptest.NewRecorder()

			handler.SetEntryItems(w, req)

			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			assert.Equal(t, tt.wantTrigger, w.Header().Get("HX-Trigger"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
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
