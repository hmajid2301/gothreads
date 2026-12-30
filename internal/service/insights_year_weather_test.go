package service_test

import (
	"errors"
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

func TestUnitBuildYearReviewWeather(t *testing.T) {
	t.Parallel()

	outfit := uuid.Must(uuid.NewV4())
	tests := []struct {
		name    string
		item    []time.Time
		outfit  []time.Time
		weather []service.RecordedWeather
		units   service.Units
		want    *service.YearWeather
	}{
		{
			name:   "odd count takes the middle high and counts each day once",
			item:   []time.Time{date(2026, 1, 12), date(2026, 3, 1), date(2026, 9, 9)},
			outfit: []time.Time{date(2026, 1, 12), date(2026, 7, 4), date(2026, 7, 4)},
			weather: []service.RecordedWeather{
				{Day: date(2026, 1, 12), TempMinC: -4, TempMaxC: 2},
				{Day: date(2026, 3, 1), TempMinC: 3, TempMaxC: 9, PrecipitationMM: 4.1},
				{Day: date(2026, 7, 4), TempMinC: 14, TempMaxC: 24, PrecipitationMM: 1},
			},
			want: &service.YearWeather{
				Units: service.UnitsMetric, Logged: 4, Covered: 3, MedianHighC: 9,
				Coldest: service.RecordedWeather{Day: date(2026, 1, 12), TempMinC: -4, TempMaxC: 2}, Wet: 2,
			},
		},
		{
			name: "even count averages the middle two and ties go to the latest coldest day",
			item: []time.Time{date(2026, 1, 2), date(2026, 2, 2), date(2026, 3, 2), date(2026, 4, 2)},
			weather: []service.RecordedWeather{
				{Day: date(2026, 1, 2), TempMinC: -3, TempMaxC: 4, PrecipitationMM: 0.9},
				{Day: date(2026, 2, 2), TempMinC: -3, TempMaxC: 7},
				{Day: date(2026, 3, 2), TempMinC: 1, TempMaxC: 10},
				{Day: date(2026, 4, 2), TempMinC: 5, TempMaxC: 18},
			},
			units: service.UnitsImperial,
			want: &service.YearWeather{
				Units: service.UnitsImperial, Logged: 4, Covered: 4, MedianHighC: 8.5,
				Coldest: service.RecordedWeather{Day: date(2026, 2, 2), TempMinC: -3, TempMaxC: 7},
			},
		},
		{
			name: "a home_assumed day is flagged",
			item: []time.Time{date(2026, 5, 1), date(2026, 5, 2), date(2026, 5, 3)},
			weather: []service.RecordedWeather{
				{Day: date(2026, 5, 1), TempMinC: 8, TempMaxC: 15},
				{Day: date(2026, 5, 2), TempMinC: 8, TempMaxC: 16, LocationBasis: service.WeatherHomeAssumed},
				{Day: date(2026, 5, 3), TempMinC: 8, TempMaxC: 17},
			},
			want: &service.YearWeather{
				Units: service.UnitsMetric, Logged: 3, Covered: 3, MedianHighC: 16,
				Coldest: service.RecordedWeather{Day: date(2026, 5, 3), TempMinC: 8, TempMaxC: 17}, Assumed: true,
			},
		},
		{
			name: "fewer than three covered days hides the chapter",
			item: []time.Time{date(2026, 5, 1), date(2026, 5, 2), date(2026, 5, 3)},
			weather: []service.RecordedWeather{
				{Day: date(2026, 5, 1), TempMinC: 8, TempMaxC: 15},
				{Day: date(2026, 5, 2), TempMinC: 8, TempMaxC: 16},
			},
		},
		{
			name:   "unlogged captures, today and other years do not count",
			item:   []time.Time{date(2026, 5, 1), date(2026, 5, 2), date(2026, 12, 25)},
			outfit: []time.Time{date(2025, 12, 31)},
			weather: []service.RecordedWeather{
				{Day: date(2026, 5, 1), TempMinC: 8, TempMaxC: 15},
				{Day: date(2026, 5, 2), TempMinC: 8, TempMaxC: 16},
				{Day: date(2026, 5, 3), TempMinC: 8, TempMaxC: 17},
				{Day: date(2026, 12, 25), TempMinC: 1, TempMaxC: 5},
				{Day: date(2025, 12, 31), TempMinC: 1, TempMaxC: 5},
			},
		},
		{name: "no weather rows", item: []time.Time{date(2026, 5, 1), date(2026, 5, 2), date(2026, 5, 3)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			in := service.BuildYearReviewInput{Today: date(2026, 12, 25), Year: 2026, Units: tt.units, Weather: map[time.Time]service.RecordedWeather{}}
			for _, d := range tt.item {
				in.ItemWears = append(in.ItemWears, service.ItemWear{ItemID: outfit, WornOn: d})
			}
			for _, d := range tt.outfit {
				in.OutfitWears = append(in.OutfitWears, service.OutfitWear{OutfitID: outfit, WornOn: d})
			}
			for _, w := range tt.weather {
				in.Weather[w.Day] = w
			}

			got := service.BuildYearReview(in)

			if tt.want == nil {
				assert.Nil(t, got.Weather)
				return
			}
			require.NotNil(t, got.Weather)
			assert.Equal(t, *tt.want, *got.Weather)
		})
	}
}

func TestUnitInsightsServiceYearWeather(t *testing.T) {
	t.Parallel()

	today := date(2026, 12, 25)
	owner := uuid.Must(uuid.NewV7())
	item := uuid.Must(uuid.NewV7())
	dbErr := errors.New("db down")
	days := []time.Time{
		date(2025, 3, 1), date(2025, 3, 2), date(2025, 3, 3),
		date(2026, 3, 1), date(2026, 3, 2), date(2026, 3, 3),
	}
	rows := map[time.Time]service.RecordedWeather{}
	var wears []service.ItemWear
	for _, d := range days {
		wears = append(wears, service.ItemWear{ItemID: item, WornOn: d})
		rows[d] = service.RecordedWeather{Day: d, TempMinC: 1, TempMaxC: 8}
	}

	tests := []struct {
		name      string
		year      int
		wears     []service.ItemWear
		setup     func(m yearWeatherMocks)
		wantDays  int
		wantUnits service.Units
		wantErr   string
	}{
		{
			name:  "reads the current year through yesterday in the saved units",
			year:  2026,
			wears: wears,
			setup: func(m yearWeatherMocks) {
				m.settings.EXPECT().GetSettings(mock.Anything).Return(service.Settings{Units: service.UnitsImperial}, nil)
				m.history.EXPECT().ByRange(mock.Anything, service.WeatherRangeInput{UserID: owner, From: date(2026, 1, 1), Through: date(2026, 12, 24)}).Return(rows, nil)
			},
			wantDays:  3,
			wantUnits: service.UnitsImperial,
		},
		{
			name:  "reads a past year through 31 December",
			year:  2025,
			wears: wears,
			setup: func(m yearWeatherMocks) {
				m.settings.EXPECT().GetSettings(mock.Anything).Return(service.Settings{}, nil)
				m.history.EXPECT().ByRange(mock.Anything, service.WeatherRangeInput{UserID: owner, From: date(2025, 1, 1), Through: date(2025, 12, 31)}).Return(rows, nil)
			},
			wantDays:  3,
			wantUnits: service.UnitsMetric,
		},
		{name: "no wears skips both optional reads", year: 2026},
		{
			name: "two distinct past wears plus repeats, today and another year skip both optional reads",
			year: 2026,
			wears: []service.ItemWear{
				wears[0], wears[3], wears[3], wears[4], {ItemID: item, WornOn: today},
			},
		},
		{
			name:  "weather on unlogged days cannot trigger a settings read",
			year:  2026,
			wears: wears,
			setup: func(m yearWeatherMocks) {
				m.history.EXPECT().ByRange(mock.Anything, mock.Anything).Return(map[time.Time]service.RecordedWeather{
					days[3]: rows[days[3]], days[4]: rows[days[4]], date(2026, 6, 1): {Day: date(2026, 6, 1)},
				}, nil).Once()
			},
		},
		{
			name:  "a history error hides the chapter and keeps the review",
			year:  2026,
			wears: wears,
			setup: func(m yearWeatherMocks) {
				m.history.EXPECT().ByRange(mock.Anything, mock.Anything).Return(nil, dbErr)
			},
			wantErr: "failed to list recorded weather",
		},
		{
			name:  "a settings error hides the chapter and keeps the review",
			year:  2026,
			wears: wears,
			setup: func(m yearWeatherMocks) {
				m.history.EXPECT().ByRange(mock.Anything, mock.Anything).Return(rows, nil).Once()
				m.settings.EXPECT().GetSettings(mock.Anything).Return(service.Settings{}, dbErr).Once()
			},
			wantErr: "failed to get weather units",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := yearWeatherMocks{
				store: mocks.NewMockInsightsStore(t), items: mocks.NewMockItemLister(t), archived: mocks.NewMockInsightsArchived(t),
				outfits: mocks.NewMockInsightsOutfits(t), history: mocks.NewMockInsightsHistory(t), settings: mocks.NewMockInsightsSettings(t),
			}
			m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			m.archived.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
			m.outfits.EXPECT().ListAllOutfits(mock.Anything).Return(nil, nil)
			m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return(tt.wears, nil)
			m.store.EXPECT().ListOutfitWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
			if tt.setup != nil {
				tt.setup(m)
			}
			svc := service.NewInsightsService(service.NewInsightsServiceInput{
				Store: m.store, Items: m.items, Archived: m.archived, Outfits: m.outfits, History: m.history, Settings: m.settings,
				Now: func() time.Time { return today.Add(10 * time.Hour) },
			})
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})

			got, err := svc.Year(ctx, tt.year)

			require.NoError(t, err)
			if len(tt.wears) > 0 {
				require.NotNil(t, got.Days)
			} else {
				require.Nil(t, got.Days)
			}
			if tt.wantErr != "" {
				require.ErrorIs(t, got.WeatherErr, dbErr)
				assert.Contains(t, got.WeatherErr.Error(), tt.wantErr)
				assert.Nil(t, got.Weather)
				return
			}
			require.NoError(t, got.WeatherErr)
			if tt.wantDays == 0 {
				assert.Nil(t, got.Weather)
				return
			}
			require.NotNil(t, got.Weather)
			assert.Equal(t, tt.wantDays, got.Weather.Covered)
			assert.Equal(t, tt.wantUnits, got.Weather.Units)
		})
	}
}

type yearWeatherMocks struct {
	store    *mocks.MockInsightsStore
	items    *mocks.MockItemLister
	archived *mocks.MockInsightsArchived
	outfits  *mocks.MockInsightsOutfits
	history  *mocks.MockInsightsHistory
	settings *mocks.MockInsightsSettings
}
