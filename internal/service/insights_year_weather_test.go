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
			name:    "odd count takes the middle high and counts each day once",
			item:    []time.Time{date(2026, 1, 12), date(2026, 3, 1), date(2026, 7, 4), date(2026, 9, 9)},
			outfit:  []time.Time{date(2026, 1, 12), date(2026, 3, 1)},
			weather: []service.RecordedWeather{dayWeather(date(2026, 1, 12), -4, 2, 0), dayWeather(date(2026, 3, 1), 3, 9, 4.1), dayWeather(date(2026, 7, 4), 14, 24, 1)},
			want: &service.YearWeather{
				Units: service.UnitsMetric, Logged: 4, Covered: 3, MedianHighC: 9,
				Coldest: dayWeather(date(2026, 1, 12), -4, 2, 0), Wet: 2,
			},
		},
		{
			name:    "even count averages the middle two and ties go to the latest coldest day",
			item:    []time.Time{date(2026, 1, 2), date(2026, 2, 2), date(2026, 3, 2), date(2026, 4, 2)},
			weather: []service.RecordedWeather{dayWeather(date(2026, 1, 2), -3, 4, 0.9), dayWeather(date(2026, 2, 2), -3, 7, 0), dayWeather(date(2026, 3, 2), 1, 10, 0), dayWeather(date(2026, 4, 2), 5, 18, 0)},
			units:   service.UnitsImperial,
			want: &service.YearWeather{
				Units: service.UnitsImperial, Logged: 4, Covered: 4, MedianHighC: 8.5,
				Coldest: dayWeather(date(2026, 2, 2), -3, 7, 0),
			},
		},
		{
			name:    "a home_assumed day is flagged",
			item:    []time.Time{date(2026, 5, 1), date(2026, 5, 2), date(2026, 5, 3)},
			weather: []service.RecordedWeather{dayWeather(date(2026, 5, 1), 8, 15, 0), assumed(dayWeather(date(2026, 5, 2), 8, 16, 0)), dayWeather(date(2026, 5, 3), 8, 17, 0)},
			want: &service.YearWeather{
				Units: service.UnitsMetric, Logged: 3, Covered: 3, MedianHighC: 16,
				Coldest: dayWeather(date(2026, 5, 3), 8, 17, 0), Assumed: true,
			},
		},
		{
			name:    "fewer than three covered days hides the chapter",
			item:    []time.Time{date(2026, 5, 1), date(2026, 5, 2), date(2026, 5, 3)},
			weather: []service.RecordedWeather{dayWeather(date(2026, 5, 1), 8, 15, 0), dayWeather(date(2026, 5, 2), 8, 16, 0)},
		},
		{
			name:   "unlogged captures, today and other years do not count",
			item:   []time.Time{date(2026, 5, 1), date(2026, 5, 2), date(2026, 12, 25)},
			outfit: []time.Time{date(2025, 12, 31)},
			weather: []service.RecordedWeather{
				dayWeather(date(2026, 5, 1), 8, 15, 0), dayWeather(date(2026, 5, 2), 8, 16, 0),
				dayWeather(date(2026, 5, 3), 8, 17, 0), dayWeather(date(2026, 12, 25), 1, 5, 0), dayWeather(date(2025, 12, 31), 1, 5, 0),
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
	days := []time.Time{date(2025, 3, 1), date(2026, 3, 1), date(2026, 3, 2), date(2026, 3, 3)}
	rows := map[time.Time]service.RecordedWeather{}
	var wears []service.ItemWear
	for _, d := range days {
		wears = append(wears, service.ItemWear{ItemID: item, WornOn: d})
		rows[d] = dayWeather(d, 1, 8, 0)
	}

	tests := []struct {
		name     string
		year     int
		setup    func(m yearWeatherMocks)
		wantDays int
		wantErr  string
	}{
		{
			name: "reads the current year through yesterday in the saved units",
			year: 2026,
			setup: func(m yearWeatherMocks) {
				m.settings.EXPECT().GetSettings(mock.Anything).Return(service.Settings{Units: service.UnitsImperial}, nil)
				m.history.EXPECT().ByRange(mock.Anything, service.WeatherRangeInput{UserID: owner, From: date(2026, 1, 1), Through: date(2026, 12, 24)}).Return(rows, nil)
			},
			wantDays: 3,
		},
		{
			name: "reads a past year through 31 December",
			year: 2025,
			setup: func(m yearWeatherMocks) {
				m.settings.EXPECT().GetSettings(mock.Anything).Return(service.Settings{}, nil)
				m.history.EXPECT().ByRange(mock.Anything, service.WeatherRangeInput{UserID: owner, From: date(2025, 1, 1), Through: date(2025, 12, 31)}).Return(rows, nil)
			},
		},
		{
			name: "a history error hides the chapter and keeps the review",
			year: 2026,
			setup: func(m yearWeatherMocks) {
				m.settings.EXPECT().GetSettings(mock.Anything).Return(service.Settings{}, nil)
				m.history.EXPECT().ByRange(mock.Anything, mock.Anything).Return(nil, dbErr)
			},
			wantErr: "failed to list recorded weather",
		},
		{
			name: "a settings error hides the chapter and keeps the review",
			year: 2026,
			setup: func(m yearWeatherMocks) {
				m.settings.EXPECT().GetSettings(mock.Anything).Return(service.Settings{}, dbErr)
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
			m.outfits.EXPECT().ListOutfits(mock.Anything).Return(nil, nil)
			m.store.EXPECT().ListItemWearsSince(mock.Anything, time.Time{}).Return(wears, nil)
			m.store.EXPECT().ListOutfitWearsSince(mock.Anything, time.Time{}).Return(nil, nil)
			tt.setup(m)
			svc := service.NewInsightsService(service.NewInsightsServiceInput{
				Store: m.store, Items: m.items, Archived: m.archived, Outfits: m.outfits, History: m.history, Settings: m.settings,
				Now: func() time.Time { return today.Add(10 * time.Hour) },
			})
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})

			got, err := svc.Year(ctx, tt.year)

			require.NoError(t, err)
			require.NotNil(t, got.Days)
			if tt.wantErr != "" {
				require.ErrorIs(t, got.WeatherErr, dbErr)
				assert.Contains(t, got.WeatherErr.Error(), tt.wantErr)
				assert.Nil(t, got.Weather)
				return
			}
			require.NoError(t, got.WeatherErr)
			if tt.wantDays == 0 {
				assert.Nil(t, got.Weather, "one covered day is below the floor")
				return
			}
			require.NotNil(t, got.Weather)
			assert.Equal(t, tt.wantDays, got.Weather.Covered)
			assert.Equal(t, service.UnitsImperial, got.Weather.Units)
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

func dayWeather(day time.Time, low, high, rain float64) service.RecordedWeather {
	return service.RecordedWeather{Day: day, TempMinC: low, TempMaxC: high, PrecipitationMM: rain, WeatherCode: 3, LocationName: "London", LocationBasis: service.WeatherHomeDaily}
}

func assumed(w service.RecordedWeather) service.RecordedWeather {
	w.LocationBasis = service.WeatherHomeAssumed
	return w
}
