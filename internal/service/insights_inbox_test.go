package service_test

import (
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitInboxStrip(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	day := func(daysAgo int) time.Time { return inboxToday.AddDate(0, 0, -daysAgo) }
	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Coat", Price: gbp(10000), WearCount: 10, CreatedAt: day(300), AtRepair: true}
	knit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Knit", Price: gbp(5000), AcquiredOn: ptr(day(15)), CreatedAt: day(15)}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", CreatedAt: day(300), InWash: true, WearCount: 1}
	gone := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Gone", Archived: true, InWash: true}

	var wears []service.ItemWear
	for _, d := range []int{0, 1, 5, 7, 20, 40, 50, 60, 70, 80} {
		wears = append(wears, service.ItemWear{ItemID: coat.ID, WornOn: day(d)})
	}
	wears = append(wears, service.ItemWear{ItemID: tee.ID, WornOn: day(30)}, service.ItemWear{ItemID: gone.ID, WornOn: day(2)})
	outfitWears := []service.OutfitWear{{WornOn: day(3)}}

	tests := []struct {
		name  string
		in    service.BuildInboxInput
		want  service.InboxStrip
		wears bool
	}{
		{
			name: "full strip",
			in:   service.BuildInboxInput{Today: inboxToday, Items: []service.Item{coat, knit, tee, gone}, ItemWears: wears, OutfitWears: outfitWears},
			want: service.InboxStrip{
				LoggedThisWeek: 4, WornThisMonth: 1, TotalItems: 3, Streak: 2, Washing: 1, AtRepair: 1,
				CostPerWear: gbp(1500), CostPerWearDelta: gbp(-500),
			},
			wears: true,
		},
		{
			name: "no wears",
			in:   service.BuildInboxInput{Today: inboxToday, Items: []service.Item{knit}},
			want: service.InboxStrip{TotalItems: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := service.BuildInbox(tt.in)

			assert.Equal(t, tt.want, view.Strip)
			assert.Equal(t, tt.wears, view.HasWears)
		})
	}
}

func TestUnitInboxCleared(t *testing.T) {
	t.Parallel()

	knit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Cable Knit", CreatedAt: inboxToday.AddDate(0, 0, -60)}
	suit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Suit", WearCount: 5}
	unknown := uuid.Must(uuid.NewV7())
	states := []service.InsightState{
		{Key: "stuck_wash:2026-12-02", Rule: "stuck_wash", State: "cleared", Action: "marked_washed"},
		{Key: fmt.Sprintf("never_worn:%s", knit.ID), Rule: "never_worn", State: "cleared", Action: "styled"},
		{Key: fmt.Sprintf("high_cpw:%s:2026-12", suit.ID), Rule: "high_cpw", State: "cleared", Action: "planned"},
		{Key: fmt.Sprintf("never_worn:%s", knit.ID), Rule: "never_worn", State: "cleared"},
		{Key: fmt.Sprintf("high_cpw:%s:2026-11", suit.ID), Rule: "high_cpw", State: "cleared"},
		{Key: fmt.Sprintf("never_worn:%s", unknown), Rule: "never_worn", State: "cleared"},
		{Key: fmt.Sprintf("repair_due:%s:%s", suit.ID, unknown), Rule: "repair_due", State: "cleared", Action: "logged_repair"},
		{Key: "spend_spike:2026-11", Rule: "spend_spike", State: "cleared", Action: "seen"},
	}

	view := service.BuildInbox(service.BuildInboxInput{Today: inboxToday, Items: []service.Item{knit, suit}, Cleared: states, ClearedLastWeek: 4})

	var labels []string
	for _, c := range view.Cleared {
		labels = append(labels, c.Label)
	}
	assert.Equal(t, []string{
		"Marked the wash done",
		"Styled the Cable Knit",
		"Planned the Navy Suit",
		"Cable Knit hasn't been worn yet",
		"Cost per wear: Navy Suit",
		"Never worn",
		"Logged a repair on the Navy Suit",
		"Spending",
	}, labels)
	assert.Equal(t, 4, view.ClearedLastWeek)
	assert.Equal(t, inboxToday, view.Today)
}

func TestUnitInsightsServiceInbox(t *testing.T) {
	t.Parallel()

	now := func() time.Time { return inboxToday.Add(15 * time.Hour) }
	tee := washing("Tee", 6)
	dbErr := errors.New("db down")
	cleared := []service.InsightState{{Key: "stuck_wash:2026-12-02", Rule: "stuck_wash", State: "cleared", Action: "marked_washed"}}

	loads := func(m inboxMocks) {
		m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{tee}, nil)
		m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item{tee}).Return([]service.Item{tee}, nil)
		m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return([]service.ItemWear{{ItemID: tee.ID, WornOn: inboxToday}}, nil)
		m.store.EXPECT().ListOutfitWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
		m.calendar.EXPECT().ListOutfitDays(mock.Anything, inboxToday, inboxToday.AddDate(0, 0, 13)).Return(nil, nil)
	}

	tests := []struct {
		name     string
		setup    func(m inboxMocks)
		withRest bool
		wantErr  string
		check    func(t *testing.T, got service.InboxView)
	}{
		{
			name: "builds the inbox",
			setup: func(m inboxMocks) {
				loads(m)
				m.states.EXPECT().Suppressed(mock.Anything, inboxToday).Return(map[string]bool{}, nil)
				m.states.EXPECT().ClearedSince(mock.Anything, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)).Return(cleared, nil)
				m.states.EXPECT().ClearedSince(mock.Anything, inboxToday.AddDate(0, 0, -7)).Return(append(cleared, cleared...), nil)
			},
			check: func(t *testing.T, got service.InboxView) {
				t.Helper()
				require.Len(t, got.Cards, 1)
				assert.Equal(t, "stuck_wash:2026-12-19", got.Cards[0].Key)
				assert.Equal(t, []service.ClearedInsight{{Key: "stuck_wash:2026-12-02", Label: "Marked the wash done"}}, got.Cleared)
				assert.Equal(t, 2, got.ClearedLastWeek)
				assert.True(t, got.HasWears)
				assert.Equal(t, 1, got.Strip.Washing)
			},
		},
		{
			name: "loads archived pieces, repairs and the forecast for the rules",
			setup: func(m inboxMocks) {
				boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Boots", Category: "Shoes", WearCount: 120}
				resole := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: boots.ID, Kind: "shoe_repair", DoneOn: ptr(inboxToday.AddDate(-1, 0, 0))}
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{boots}, nil)
				m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item{boots}).Return([]service.Item{boots}, nil)
				wears := make([]service.ItemWear, 100)
				for i := range wears {
					wears[i] = service.ItemWear{ItemID: boots.ID, WornOn: inboxToday.AddDate(0, 0, -i)}
				}
				m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return(wears, nil)
				m.store.EXPECT().ListOutfitWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
				m.calendar.EXPECT().ListOutfitDays(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				oldCoat := service.Item{Name: "Old Coat", Archived: true}
				m.archived.EXPECT().ListArchivedItems(mock.Anything).Return([]service.Item{oldCoat}, nil)
				m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item{oldCoat}).Return([]service.Item{oldCoat}, nil)
				archivedResole := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: boots.ID, Kind: "shoe_repair", DoneOn: ptr(inboxToday), ItemArchived: true}
				m.repairs.EXPECT().ListRepairs(mock.Anything, service.RepairFilter{IncludeArchived: true}).Return([]service.Repair{resole, archivedResole}, nil)
				m.weather.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{"2026-12-27": {TempMin: -1}}, nil)
				m.states.EXPECT().Suppressed(mock.Anything, inboxToday).Return(map[string]bool{}, nil)
				m.states.EXPECT().ClearedSince(mock.Anything, mock.Anything).Return(nil, nil).Times(2)
			},
			withRest: true,
			check: func(t *testing.T, got service.InboxView) {
				t.Helper()
				var rules []string
				for _, c := range got.Cards {
					rules = append(rules, c.Rule)
				}
				assert.Equal(t, []string{"cold_snap", "repair_due"}, rules)
			},
		},
		{
			name: "forecast error is wrapped",
			setup: func(m inboxMocks) {
				loads(m)
				m.archived.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
				m.repairs.EXPECT().ListRepairs(mock.Anything, service.RepairFilter{IncludeArchived: true}).Return(nil, nil)
				m.weather.EXPECT().Forecast(mock.Anything).Return(nil, dbErr)
			},
			withRest: true,
			wantErr:  "failed to load the forecast",
		},
		{
			name: "suppressed cards are dropped",
			setup: func(m inboxMocks) {
				loads(m)
				m.states.EXPECT().Suppressed(mock.Anything, inboxToday).Return(map[string]bool{"stuck_wash:2026-12-19": true}, nil)
				m.states.EXPECT().ClearedSince(mock.Anything, mock.Anything).Return(nil, nil).Times(2)
			},
			check: func(t *testing.T, got service.InboxView) {
				t.Helper()
				assert.Empty(t, got.Cards)
			},
		},
		{
			name: "state error is wrapped",
			setup: func(m inboxMocks) {
				loads(m)
				m.states.EXPECT().Suppressed(mock.Anything, inboxToday).Return(nil, dbErr)
			},
			wantErr: "failed to load suppressed insights",
		},
		{
			name: "calendar error is wrapped",
			setup: func(m inboxMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item(nil)).Return(nil, nil)
				m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
				m.store.EXPECT().ListOutfitWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
				m.calendar.EXPECT().ListOutfitDays(mock.Anything, mock.Anything, mock.Anything).Return(nil, dbErr)
			},
			wantErr: "failed to list planned days",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newInboxMocks(t)
			tt.setup(m)

			svc := m.service(now)
			if tt.withRest {
				svc = m.serviceWithRest(now)
			}
			got, err := svc.Inbox(t.Context())

			if tt.wantErr != "" {
				require.ErrorIs(t, err, dbErr)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			tt.check(t, got)
		})
	}
}

func TestUnitInsightsServiceColdHistory(t *testing.T) {
	t.Parallel()

	now := func() time.Time { return inboxToday.Add(15 * time.Hour) }
	owner := uuid.Must(uuid.NewV7())
	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Peacoat", Category: "Outerwear", OuterwearType: "Coat"}
	lastMonth := inboxToday.AddDate(0, 0, -30)
	wears := []service.ItemWear{
		{ItemID: coat.ID, WornOn: lastMonth}, {ItemID: coat.ID, WornOn: lastMonth}, {ItemID: coat.ID, WornOn: inboxToday},
	}
	cold := map[string]service.Weather{"2026-12-27": {TempMin: -1}, "2026-12-28": {TempMin: -2.4, Units: service.UnitsImperial}}
	dbErr := errors.New("db down")

	tests := []struct {
		name     string
		forecast map[string]service.Weather
		history  func(h *mocks.MockInsightsHistory)
		key      string
		wantCard bool
		wantLast *service.ColdHistory
	}{
		{
			name: "a cold forecast reads one match using the raw coldest low", forecast: cold, wantCard: true,
			history: func(h *mocks.MockInsightsHistory) {
				h.EXPECT().LatestColdWear(mock.Anything, service.ColdWearInput{UserID: owner, Today: inboxToday, TargetLowC: -2.4}).
					Return(&service.ColdWearMatch{Day: lastMonth, LowC: -3, Basis: service.WeatherHomeDaily, ItemIDs: []uuid.UUID{coat.ID}}, nil).Once()
			},
			wantLast: &service.ColdHistory{Day: lastMonth, LowC: -3, Basis: service.WeatherHomeDaily, Units: service.UnitsImperial, Items: []service.ItemRef{{ID: coat.ID, Name: coat.Name, Category: coat.Category}}},
		},
		{name: "a mild forecast reads no history", forecast: map[string]service.Weather{"2026-12-27": {TempMin: 3}}},
		{name: "a non-cold detail reads no history despite a cold forecast", forecast: cold, key: "stuck_wash:2026-12-19", wantCard: true},
		{
			name: "a history error keeps the forecast card", forecast: cold, wantCard: true,
			history: func(h *mocks.MockInsightsHistory) {
				h.EXPECT().LatestColdWear(mock.Anything, mock.Anything).Return(nil, dbErr).Once()
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newInboxMocks(t)
			history := mocks.NewMockInsightsHistory(t)
			m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{coat, washing("Tee", 6)}, nil)
			m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return(wears, nil)
			m.store.EXPECT().ListOutfitWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
			m.calendar.EXPECT().ListOutfitDays(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
			m.weather.EXPECT().Forecast(mock.Anything).Return(tt.forecast, nil)
			if tt.history != nil {
				tt.history(history)
			}
			svc := service.NewInsightsService(service.NewInsightsServiceInput{
				Store: m.store, Items: m.items, Calendar: m.calendar, States: m.states, Weather: m.weather, History: history,
				Logger: slog.New(slog.DiscardHandler), Now: now,
			})
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})

			key := tt.key
			if key == "" {
				key = "cold_snap:2026-12-27"
			}

			got, err := svc.Card(ctx, key)

			if !tt.wantCard {
				require.ErrorIs(t, err, service.ErrInsightNotFound)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, key, got.Key)
			assert.Equal(t, tt.wantLast, got.LastCold)
		})
	}
}

func TestUnitInsightsServiceOverview(t *testing.T) {
	t.Parallel()

	now := func() time.Time { return inboxToday.Add(15 * time.Hour) }
	tee := washing("Tee", 6)
	dbErr := errors.New("db down")

	tests := []struct {
		name         string
		states       func(m inboxMocks)
		wantInboxErr string
		wantCards    int
	}{
		{
			name: "loads the wardrobe once for the stats and the inbox",
			states: func(m inboxMocks) {
				m.calendar.EXPECT().ListOutfitDays(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
				m.states.EXPECT().Suppressed(mock.Anything, inboxToday).Return(nil, nil).Once()
				m.states.EXPECT().ClearedSince(mock.Anything, mock.Anything).Return(nil, nil).Times(2)
			},
			wantCards: 1,
		},
		{
			name: "an inbox error still returns the stats",
			states: func(m inboxMocks) {
				m.calendar.EXPECT().ListOutfitDays(mock.Anything, mock.Anything, mock.Anything).Return(nil, dbErr).Once()
			},
			wantInboxErr: "failed to list planned days",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newInboxMocks(t)
			outfits := mocks.NewMockInsightsOutfits(t)
			m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{tee}, nil).Once()
			m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item{tee}).Return([]service.Item{tee}, nil).Once()
			m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return([]service.ItemWear{{ItemID: tee.ID, WornOn: inboxToday}}, nil).Once()
			m.store.EXPECT().ListOutfitWearsSince(mock.Anything, time.Time{}).Return(nil, nil).Once()
			m.store.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil).Once()
			outfits.EXPECT().ListAllOutfits(mock.Anything).Return(nil, nil).Once()
			tt.states(m)
			svc := service.NewInsightsService(service.NewInsightsServiceInput{
				Store: m.store, Items: m.items, Costs: m.costs, Calendar: m.calendar, States: m.states, Outfits: outfits, Now: now,
			})

			got, err := svc.Overview(t.Context(), service.InsightsRange30d)

			require.NoError(t, err)
			assert.Equal(t, 1, got.Insights.Wears)
			assert.Len(t, got.Inbox.Cards, tt.wantCards)
			if tt.wantInboxErr != "" {
				require.ErrorIs(t, got.InboxErr, dbErr)
				assert.Contains(t, got.InboxErr.Error(), tt.wantInboxErr)
				assert.Equal(t, 1, got.Inbox.Strip.Washing, "the strip still fills in")
				assert.Equal(t, 2026, got.Inbox.Review.Year)
				return
			}
			require.NoError(t, got.InboxErr)
		})
	}
}

func TestUnitInsightsServiceCard(t *testing.T) {
	t.Parallel()

	now := func() time.Time { return inboxToday.Add(15 * time.Hour) }
	tee := washing("Tee", 6)

	tests := []struct {
		name     string
		key      string
		loads    bool
		wantErr  error
		wantHead string
	}{
		{name: "finds a card", key: "stuck_wash:2026-12-19", loads: true, wantHead: "Tee has been in the wash for 6 days"},
		{name: "unknown subject", key: "stuck_wash:2026-12-01", loads: true, wantErr: service.ErrInsightNotFound},
		{name: "unknown rule", key: "weather:2026-12-01", wantErr: service.ErrInvalidInsightKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := newInboxMocks(t)
			if tt.loads {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{tee}, nil)
				m.costs.EXPECT().AttachRepairCosts(mock.Anything, []service.Item{tee}).Return([]service.Item{tee}, nil)
				m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
				m.store.EXPECT().ListOutfitWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
				m.calendar.EXPECT().ListOutfitDays(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
			}

			got, err := m.service(now).Card(t.Context(), tt.key)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantHead, got.Headline)
		})
	}
}

type inboxMocks struct {
	store    *mocks.MockInsightsStore
	items    *mocks.MockItemLister
	costs    *mocks.MockRepairCostAttacher
	calendar *mocks.MockInsightsCalendar
	states   *mocks.MockInsightsStates
	archived *mocks.MockInsightsArchived
	repairs  *mocks.MockInsightsRepairs
	weather  *mocks.MockInsightsWeather
}

func newInboxMocks(t *testing.T) inboxMocks {
	return inboxMocks{
		store: mocks.NewMockInsightsStore(t), items: mocks.NewMockItemLister(t), costs: mocks.NewMockRepairCostAttacher(t),
		calendar: mocks.NewMockInsightsCalendar(t), states: mocks.NewMockInsightsStates(t),
		archived: mocks.NewMockInsightsArchived(t), repairs: mocks.NewMockInsightsRepairs(t), weather: mocks.NewMockInsightsWeather(t),
	}
}

func (m inboxMocks) service(now func() time.Time) *service.InsightsService {
	return service.NewInsightsService(service.NewInsightsServiceInput{
		Store: m.store, Items: m.items, Costs: m.costs, Calendar: m.calendar, States: m.states, Now: now,
	})
}

func (m inboxMocks) serviceWithRest(now func() time.Time) *service.InsightsService {
	return service.NewInsightsService(service.NewInsightsServiceInput{
		Store: m.store, Items: m.items, Costs: m.costs, Calendar: m.calendar, States: m.states, Now: now,
		Archived: m.archived, Repairs: m.repairs, Weather: m.weather,
	})
}
