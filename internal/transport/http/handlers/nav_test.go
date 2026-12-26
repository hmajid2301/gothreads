package handlers_test

import (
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
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitNavHandler_More(t *testing.T) {
	t.Parallel()

	today := clock.Today(t.Context())
	past := today.AddDate(0, 0, -3)
	expired := time.Now().Add(-time.Hour)
	ownerID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		setup   func(navMocks)
		want    []string
		missing []string
	}{
		{
			name: "every row gets a live one-liner",
			setup: func(m navMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{
					{Name: "Chambray Shirt", InWash: true},
					{Name: "Grey Tee", Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 2}},
					{Name: "Dark Jeans", Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 5}},
				}, nil)
				m.repairs.EXPECT().ListRepairs(mock.Anything, mock.MatchedBy(func(f service.RepairFilter) bool {
					return f.Open != nil && *f.Open
				})).Return([]service.Repair{{DueOn: &past}, {}}, nil)
				m.trips.EXPECT().Spans(mock.Anything, ownerID, today, today.AddDate(0, 0, 365)).Return([]service.TripSpan{
					{Destination: "Porto", Depart: today.AddDate(0, 0, 40), Return: today.AddDate(0, 0, 44)},
					{Destination: "Lisbon", Depart: today.AddDate(0, 0, 7), Return: today.AddDate(0, 0, 10)},
				}, nil)
				m.wants.EXPECT().ListWants(mock.Anything).Return([]service.Want{{Name: "Loafers"}, {Name: "Overcoat"}, {Name: "Scarf"}}, nil)
				m.insights.EXPECT().Inbox(mock.Anything).Return(service.InboxView{Cards: []service.Insight{{Key: "a"}, {Key: "b"}}}, nil)
				m.shares.EXPECT().ListShareLinks(mock.Anything).Return([]service.ShareLink{{}, {ExpiresAt: &expired}}, nil)
			},
			want: []string{
				`id="more-panel-laundry-hint" hx-swap-oob="true"`, `id="more-sheet-laundry-hint" hx-swap-oob="true"`,
				"2 to wash", "2 at repair", ">1 overdue<", "Lisbon from " + today.AddDate(0, 0, 7).Format("2 Jan"),
				"3 wants", "2 to look at", "1 active link",
			},
			missing: []string{"Porto"},
		},
		{
			name: "a failing source keeps its static blurb",
			setup: func(m navMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, assert.AnError)
				m.repairs.EXPECT().ListRepairs(mock.Anything, mock.Anything).Return(nil, nil)
				m.trips.EXPECT().Spans(mock.Anything, ownerID, mock.Anything, mock.Anything).Return(nil, nil)
				m.wants.EXPECT().ListWants(mock.Anything).Return(nil, assert.AnError)
				m.insights.EXPECT().Inbox(mock.Anything).Return(service.InboxView{}, nil)
				m.shares.EXPECT().ListShareLinks(mock.Anything).Return(nil, nil)
			},
			want:    []string{"Nothing at repair", "None coming up", "All caught up", "No active links"},
			missing: []string{"laundry-hint", "wishlist-hint"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := navMocks{
				items:    mocks.NewMockNavItems(t),
				repairs:  mocks.NewMockHomeRepairLister(t),
				trips:    mocks.NewMockCalendarTrips(t),
				wants:    mocks.NewMockNavWants(t),
				insights: mocks.NewMockNavInsights(t),
				shares:   mocks.NewMockNavShares(t),
			}
			tt.setup(m)
			h := handlers.NewNavHandler(handlers.NewNavHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
				Items:  m.items, Repairs: m.repairs, Trips: m.trips, Wants: m.wants, Insights: m.insights, Shares: m.shares,
			})
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/nav/more", nil)
			req = req.WithContext(auth.SetInContext(req.Context(), auth.User{UserID: ownerID, IsAuthenticated: true}))
			rec := httptest.NewRecorder()

			h.More(rec, req)

			assert.Equal(t, http.StatusOK, rec.Code)
			body := rec.Body.String()
			for _, s := range tt.want {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, body, s)
			}
			assert.Equal(t, 0, strings.Count(body, "<a "), "only hint fragments are swapped, never the links")
		})
	}
}

type navMocks struct {
	items    *mocks.MockNavItems
	repairs  *mocks.MockHomeRepairLister
	trips    *mocks.MockCalendarTrips
	wants    *mocks.MockNavWants
	insights *mocks.MockNavInsights
	shares   *mocks.MockNavShares
}
