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

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWearHandler_LogWear(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	today := clock.TodayAt(time.Now(), time.UTC).Format(time.DateOnly)
	wantInput := func(in service.CreateWearEventInput) bool {
		return in.ItemID == itemID && in.Source == service.WearSourceManual && in.WornOn.Format(time.DateOnly) == today
	}
	kiritimati := clock.Resolve("Pacific/Kiritimati")
	kiritimatiToday := clock.TodayAt(time.Now(), kiritimati)
	wornOnKiritimatiToday := func(in service.CreateWearEventInput) bool { return in.WornOn.Equal(kiritimatiToday) }

	tests := []struct {
		name          string
		itemID        string
		body          string
		zone          *time.Location
		page          string
		setupMock     func(*mocks.MockWearService)
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name:   "logs wear and swaps count",
			itemID: itemID.String(),
			body:   `{"worn_on":"` + today + `"}`,
			setupMock: func(svc *mocks.MockWearService) {
				item := service.Item{ID: itemID, WearCount: 3, Price: &service.Money{Minor: 3000, Currency: "GBP"}, RepairCosts: []service.RepairCost{{Total: service.Money{Minor: 1500, Currency: "GBP"}, Repairs: 1}}}
				net, _ := service.ItemNetCost(item)
				svc.EXPECT().LogWear(mock.Anything, mock.MatchedBy(wantInput)).Return(service.WearEvent{WearCount: 3, Laundry: service.Laundry{WearsSinceWash: 5, Threshold: 5}, Price: item.Price, Item: &item, Net: &net}, nil)
				svc.EXPECT().ListItemWear(mock.Anything, itemID).Return([]service.WearEvent{{WornOn: time.Date(2025, 3, 2, 0, 0, 0, 0, time.UTC)}, {WornOn: time.Date(2025, 4, 2, 0, 0, 0, 0, time.UTC)}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`<span id="item-sentence-wears" hx-swap-oob="true">`, `id="wear-count"`, ">3 times</mark></span> since March 2025, most recently on 2 Apr 2025.",
				`<span id="wear-per-wear" hx-swap-oob="true">`, `<div id="item-net-cost" hx-swap-oob="true"`, `id="laundry-status"`,
				"£15.00 a wear, so 42 more and it&#39;s paid itself off.", "net £45</b> · £15.00/wear", ">Due a wash<", "Logged wear #3", "toast-container",
			},
			wantNotInBody: []string{"Mark washed", "Laundry time", "3×"},
		},
		{
			name:   "a copy's wear on another item's page only toasts",
			itemID: itemID.String(),
			body:   `{"worn_on":"` + today + `"}`,
			page:   fmt.Sprintf("http://localhost/items/%s", uuid.Must(uuid.NewV7())),
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().LogWear(mock.Anything, mock.MatchedBy(wantInput)).Return(service.WearEvent{WearCount: 2, Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 5}}, nil)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"Logged wear #2"},
			wantNotInBody: []string{`id="laundry-status"`, `id="wear-count"`, `id="wear-per-wear"`},
		},
		{
			name:   "wear on its own page swaps the laundry card",
			itemID: itemID.String(),
			body:   `{"worn_on":"` + today + `"}`,
			page:   fmt.Sprintf("http://localhost/items/%s?tab=history", itemID),
			setupMock: func(svc *mocks.MockWearService) {
				item := service.Item{ID: itemID, InWash: true}
				svc.EXPECT().LogWear(mock.Anything, mock.MatchedBy(wantInput)).Return(service.WearEvent{WearCount: 2, Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 5}, Item: &item}, nil)
				svc.EXPECT().ListItemWear(mock.Anything, itemID).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="laundry-status" hx-swap-oob="true"`, ">In the wash<", ">twice</mark></span>."},
		},
		{
			name:   "item not found",
			itemID: itemID.String(),
			body:   `{"worn_on":"` + today + `"}`,
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().LogWear(mock.Anything, mock.Anything).Return(service.WearEvent{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Item not found"},
		},
		{
			name:   "service error",
			itemID: itemID.String(),
			body:   `{"worn_on":"` + today + `"}`,
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().LogWear(mock.Anything, mock.Anything).Return(service.WearEvent{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to log wear"},
		},
		{name: "invalid item id", itemID: "nope", body: `{"worn_on":"` + today + `"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
		{name: "invalid json", itemID: itemID.String(), body: `{`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid request"}},
		{
			name:   "missing date is today in the user's zone",
			itemID: itemID.String(),
			body:   `{}`,
			zone:   kiritimati,
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().LogWear(mock.Anything, mock.MatchedBy(wornOnKiritimatiToday)).Return(service.WearEvent{WearCount: 1}, nil)
				svc.EXPECT().ListItemWear(mock.Anything, mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:   "today ahead of UTC is not the future",
			itemID: itemID.String(),
			body:   `{"worn_on":"` + kiritimatiToday.Format(time.DateOnly) + `"}`,
			zone:   kiritimati,
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().LogWear(mock.Anything, mock.MatchedBy(wornOnKiritimatiToday)).Return(service.WearEvent{WearCount: 1}, nil)
				svc.EXPECT().ListItemWear(mock.Anything, mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "tomorrow in the user's zone is the future",
			itemID:     itemID.String(),
			body:       `{"worn_on":"` + kiritimatiToday.AddDate(0, 0, 1).Format(time.DateOnly) + `"}`,
			zone:       kiritimati,
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"in the future"},
		},
		{name: "malformed date", itemID: itemID.String(), body: `{"worn_on":"06/12/2026"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"toast-container"}},
		{
			name:       "future date",
			itemID:     itemID.String(),
			body:       `{"worn_on":"` + time.Now().AddDate(0, 0, 3).Format(time.DateOnly) + `"}`,
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"in the future"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockWearService(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}
			handler := handlers.NewWearHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			id, query, _ := strings.Cut(tt.itemID, "?")
			req := authedRequest(t, http.MethodPost, "/items/"+id+"/wear?"+query, strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", id)
			req.Header.Set("Content-Type", "application/json")
			if tt.page != "" {
				req.Header.Set("HX-Current-URL", tt.page)
			}
			if tt.zone != nil {
				req = req.WithContext(clock.WithLocation(req.Context(), tt.zone))
			}
			w := httptest.NewRecorder()

			handler.LogWear(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantStatus == http.StatusOK {
				assert.Equal(t, "wear-changed", w.Header().Get("HX-Trigger"))
			}
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitWearHandler_ListItemWear(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	wearID := uuid.Must(uuid.NewV7())
	wornOn := time.Now()
	today := clock.Today(t.Context())
	firstOfMonth := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name          string
		itemID        string
		query         string
		setupMock     func(*mocks.MockWearService)
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name:   "renders the history tab with the wear grid and timeline",
			itemID: itemID.String(),
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().ItemHistory(mock.Anything, itemID).Return(service.ItemHistory{
					Wears:  []service.WearEvent{{ID: wearID, ItemID: itemID, WornOn: wornOn, Source: service.WearSourceCalendar, OutfitName: "Saturday Market Run"}},
					Washes: []service.WashEvent{{WashedOn: wornOn, WearsBefore: 3}},
				}, nil)
			},
			wantStatus:    http.StatusOK,
			wantInBody: []string{
				"Wear history", "Worn once · last on " + wornOn.Format("2 Jan") + " with Saturday Market Run", `role="grid"`, "worn with Saturday Market Run, today", `Washes <span class="tabular-nums opacity-70">1</span>`, "after 3 wears",
				fmt.Sprintf(`hx-delete="/items/%s/wears/%s"`, itemID, wearID), "Remove wear on " + wornOn.Format("2 Jan"),
			},
			wantNotInBody: []string{"Calendar"},
		},
		{
			name:          "empty history",
			itemID:        itemID.String(),
			setupMock:     func(svc *mocks.MockWearService) { svc.EXPECT().ItemHistory(mock.Anything, itemID).Return(service.ItemHistory{}, nil) },
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"Not worn yet", "Mark as worn today", fmt.Sprintf(`hx-post="/items/%s/wear"`, itemID)},
			wantNotInBody: []string{"bg-border-soft"},
		},
		{
			name:   "missing item",
			itemID: itemID.String(),
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().ItemHistory(mock.Anything, itemID).Return(service.ItemHistory{}, fmt.Errorf("failed to get item for history: %w", service.ErrItemNotFound))
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Item not found"},
		},
		{
			name:   "service error",
			itemID: itemID.String(),
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().ItemHistory(mock.Anything, itemID).Return(service.ItemHistory{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to load history"},
		},
		{
			name:   "loads a month into the grid",
			itemID: itemID.String(),
			query:  fmt.Sprintf("?month=%s", firstOfMonth.Format("2006-01")),
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().ItemHistory(mock.Anything, itemID).Return(service.ItemHistory{
					Wears: []service.WearEvent{{ID: wearID, ItemID: itemID, WornOn: firstOfMonth}},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{firstOfMonth.Format("January 2006"), fmt.Sprintf(`value="%s"`, firstOfMonth.Format("2006-01")), firstOfMonth.Format("Mon 2 Jan")},
		},
		{
			name:   "back to recent weeks focuses the grid",
			itemID: itemID.String(),
			query:  "?focus=grid",
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().ItemHistory(mock.Anything, itemID).Return(service.ItemHistory{
					Wears: []service.WearEvent{{ID: wearID, ItemID: itemID, WornOn: firstOfMonth}},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"autofocus"},
		},
		{
			name:          "rejects a month outside this year",
			itemID:        itemID.String(),
			query:         "?month=2020-01",
			wantStatus:    http.StatusBadRequest,
			wantInBody:    []string{"Invalid month"},
			wantNotInBody: []string{`role="grid"`},
		},
		{
			name:          "rejects a malformed month",
			itemID:        itemID.String(),
			query:         "?month=March",
			wantStatus:    http.StatusBadRequest,
			wantInBody:    []string{"Invalid month"},
			wantNotInBody: []string{`role="grid"`},
		},
		{name: "invalid item id", itemID: "nope", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockWearService(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}
			handler := handlers.NewWearHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/items/%s/wears%s", tt.itemID, tt.query), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.itemID)
			w := httptest.NewRecorder()

			handler.ListItemWear(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitWearHandler_DeleteWear(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	wearID := uuid.Must(uuid.NewV7())
	input := service.DeleteWearEventInput{ItemID: itemID, WearID: wearID}

	tests := []struct {
		name          string
		itemID        string
		wearID        string
		setupMock     func(*mocks.MockWearService)
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
		wantTrigger   string
	}{
		{
			name:   "deletes and swaps counters",
			itemID: itemID.String(),
			wearID: wearID.String(),
			setupMock: func(svc *mocks.MockWearService) {
				item := service.Item{ID: itemID, WearCount: 1, Price: &service.Money{Minor: 3000, Currency: "GBP"}, Archive: service.ArchiveDetails{Destination: "sold", Amount: &service.Money{Minor: 1000, Currency: "GBP"}}}
				net, _ := service.ItemNetCost(item)
				svc.EXPECT().DeleteWear(mock.Anything, input).Return(service.WearTotals{WearCount: 1, Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 5}, Price: item.Price, Item: &item, Net: &net}, nil)
				svc.EXPECT().ListItemWear(mock.Anything, itemID).Return([]service.WearEvent{{WornOn: time.Date(2025, 3, 2, 0, 0, 0, 0, time.UTC)}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`id="wear-count"`, `<span id="wear-per-wear" hx-swap-oob="true">`, `<div id="item-net-cost" hx-swap-oob="true"`, `id="laundry-status"`,
				">once</mark></span>, on 2 Mar 2025.", "£20.00 a wear, so 19 more", "− sold £10 = ", "Clean · 4 wears left", "Wear removed",
			},
			wantNotInBody: []string{"Mark washed", "1/5 wears"},
			wantTrigger:   "wear-changed",
		},
		{
			name:   "without the re-read item only the per wear cell swaps",
			itemID: itemID.String(),
			wearID: wearID.String(),
			setupMock: func(svc *mocks.MockWearService) {
				net := service.NetCost{Net: service.Money{Minor: 3000, Currency: "GBP"}}
				svc.EXPECT().DeleteWear(mock.Anything, input).Return(service.WearTotals{WearCount: 2, Net: &net}, nil)
				svc.EXPECT().ListItemWear(mock.Anything, itemID).Return(nil, nil)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{`<span id="wear-per-wear" hx-swap-oob="true"> £15.00 a wear`},
			wantNotInBody: []string{`id="item-net-cost"`},
			wantTrigger:   "wear-changed",
		},
		{
			name:   "wear not found",
			itemID: itemID.String(),
			wearID: wearID.String(),
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().DeleteWear(mock.Anything, input).Return(service.WearTotals{}, service.ErrWearNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Wear not found"},
		},
		{
			name:   "service error",
			itemID: itemID.String(),
			wearID: wearID.String(),
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().DeleteWear(mock.Anything, input).Return(service.WearTotals{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to remove wear"},
		},
		{name: "invalid item id", itemID: "nope", wearID: wearID.String(), wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
		{name: "invalid wear id", itemID: itemID.String(), wearID: "nope", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid wear ID"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockWearService(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}
			handler := handlers.NewWearHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			req := authedRequest(t, http.MethodDelete, "/items/"+tt.itemID+"/wears/"+tt.wearID, nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.itemID)
			req.SetPathValue("wearID", tt.wearID)
			w := httptest.NewRecorder()

			handler.DeleteWear(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
			assert.Equal(t, tt.wantTrigger, w.Header().Get("HX-Trigger"))
		})
	}
}

func TestUnitWearHandler_MarkWashed(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		itemID     string
		page       string
		setupMock  func(*mocks.MockWearService)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name:   "resets laundry status",
			itemID: itemID.String(),
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().MarkWashed(mock.Anything, itemID).Return(service.Laundry{WearsSinceWash: 0, Threshold: 5}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`id="laundry-status" hx-swap-oob="true"`, "Clean · 5 wears left", "Marked as washed",
				`id="item-wash" hx-swap-oob="true"`, fmt.Sprintf(`hx-put="/items/%s/in-wash"`, itemID), ">Put in wash<",
			},
			notInBody: []string{"Mark washed", "0/5 wears", "Already washed it"},
		},
		{
			name:   "washing a copy from another page only toasts",
			itemID: itemID.String(),
			page:   "http://localhost/wardrobe?due=1",
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().MarkWashed(mock.Anything, itemID).Return(service.Laundry{Threshold: 5}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Marked as washed"},
			notInBody:  []string{`id="laundry-status"`, `id="item-wash"`},
		},
		{
			name:   "item not found",
			itemID: itemID.String(),
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().MarkWashed(mock.Anything, itemID).Return(service.Laundry{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Item not found"},
		},
		{
			name:   "service error",
			itemID: itemID.String(),
			setupMock: func(svc *mocks.MockWearService) {
				svc.EXPECT().MarkWashed(mock.Anything, itemID).Return(service.Laundry{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to mark item washed"},
		},
		{name: "invalid item id", itemID: "nope", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockWearService(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}
			handler := handlers.NewWearHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			req := authedRequest(t, http.MethodPost, "/items/"+tt.itemID+"/wash", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.itemID)
			if tt.page != "" {
				req.Header.Set("HX-Current-URL", tt.page)
			}
			w := httptest.NewRecorder()

			handler.MarkWashed(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}
