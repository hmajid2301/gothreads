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

func TestUnitWearService_ItemHistoryWeather(t *testing.T) {
	t.Parallel()

	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	rain := service.RecordedWeather{Day: day(18), TempMinC: 2, TempMaxC: 9, WeatherCode: 61}
	cold := service.RecordedWeather{Day: day(10), TempMinC: -4, TempMaxC: 3, WeatherCode: 0}
	mild := service.RecordedWeather{Day: day(4), TempMinC: 5, TempMaxC: 12, WeatherCode: 3}
	threeDays := []time.Time{day(18), day(10), day(4)}

	tests := []struct {
		name        string
		category    string
		wornOn      []time.Time
		weather     []service.RecordedWeather
		weatherErr  error
		settings    service.Settings
		settingsErr error
		wantDays    []time.Time
		wantWeather []*service.RecordedWeather
		wantUnits   service.Units
		wantCoat    *service.CoatThermometer
	}{
		{
			name:        "attaches weather by date and builds the coat range from three dates",
			category:    "Outerwear",
			wornOn:      threeDays,
			weather:     []service.RecordedWeather{rain, cold, mild},
			settings:    service.Settings{Units: service.UnitsImperial},
			wantDays:    threeDays,
			wantWeather: []*service.RecordedWeather{&rain, &cold, &mild},
			wantUnits:   service.UnitsImperial,
			wantCoat:    &service.CoatThermometer{MinC: -4, MaxC: 12, Days: 3},
		},
		{
			name:        "same-day wears share one badge and count once for the coat",
			category:    "Outerwear",
			wornOn:      []time.Time{day(18), day(18), day(18)},
			weather:     []service.RecordedWeather{rain},
			wantDays:    []time.Time{day(18)},
			wantWeather: []*service.RecordedWeather{&rain, &rain, &rain},
			wantUnits:   service.UnitsMetric,
		},
		{
			name:        "only dates with weather count towards the coat",
			category:    "Outerwear",
			wornOn:      threeDays,
			weather:     []service.RecordedWeather{rain, mild},
			wantDays:    threeDays,
			wantWeather: []*service.RecordedWeather{&rain, nil, &mild},
			wantUnits:   service.UnitsMetric,
		},
		{
			name:        "no coat for other categories",
			category:    "Accessories",
			wornOn:      threeDays,
			weather:     []service.RecordedWeather{rain, cold, mild},
			wantDays:    threeDays,
			wantWeather: []*service.RecordedWeather{&rain, &cold, &mild},
			wantUnits:   service.UnitsMetric,
		},
		{
			name:        "weather error keeps the history without badges or coat",
			category:    "Outerwear",
			wornOn:      threeDays,
			weatherErr:  errors.New("boom"),
			wantDays:    threeDays,
			wantWeather: []*service.RecordedWeather{nil, nil, nil},
			wantUnits:   service.UnitsMetric,
		},
		{
			name:        "settings error keeps the badges and coat in metric",
			category:    "Outerwear",
			wornOn:      threeDays,
			weather:     []service.RecordedWeather{rain, cold, mild},
			settingsErr: errors.New("down"),
			wantDays:    threeDays,
			wantWeather: []*service.RecordedWeather{&rain, &cold, &mild},
			wantUnits:   service.UnitsMetric,
			wantCoat:    &service.CoatThermometer{MinC: -4, MaxC: 12, Days: 3},
		},
		{
			name:        "no recorded days skips the settings read",
			category:    "Outerwear",
			wornOn:      threeDays,
			wantDays:    threeDays,
			wantWeather: []*service.RecordedWeather{nil, nil, nil},
			wantUnits:   service.UnitsMetric,
		},
		{
			name:      "never worn skips weather and settings reads",
			category:  "Outerwear",
			wantUnits: service.UnitsMetric,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			itemID := uuid.Must(uuid.NewV7())
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			store := mocks.NewMockWearStore(t)
			items := mocks.NewMockWearItems(t)
			repairs := mocks.NewMockWearRepairs(t)
			weather := mocks.NewMockWearWeather(t)
			units := mocks.NewMockWearUnits(t)
			wears := make([]service.WearEvent, len(tt.wornOn))
			for i, on := range tt.wornOn {
				wears[i] = service.WearEvent{ID: uuid.Must(uuid.NewV7()), ItemID: itemID, WornOn: on}
			}
			items.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Category: tt.category}, nil)
			store.EXPECT().ListItemWearEvents(mock.Anything, itemID).Return(wears, nil)
			store.EXPECT().ListItemCoWears(mock.Anything, itemID).Return(nil, nil)
			store.EXPECT().ListItemWashEvents(mock.Anything, itemID).Return(nil, nil)
			repairs.EXPECT().ListItemRepairs(mock.Anything, itemID).Return(nil, nil)
			if tt.wantDays != nil {
				byDay := map[time.Time]service.RecordedWeather{}
				for _, w := range tt.weather {
					byDay[w.Day] = w
				}
				weather.EXPECT().ByDays(mock.Anything, service.WeatherDaysInput{UserID: userID, Days: tt.wantDays}).Return(byDay, tt.weatherErr).Once()
			}
			if len(tt.weather) > 0 {
				units.EXPECT().GetSettings(mock.Anything).Return(tt.settings, tt.settingsErr).Once()
			}

			got, err := service.NewWearService(store).WithItems(items).WithRepairs(repairs).WithWeather(weather, units).ItemHistory(ctx, itemID)

			require.NoError(t, err)
			require.Len(t, got.Wears, len(tt.wornOn))
			for i, want := range tt.wantWeather {
				assert.Equal(t, want, got.Wears[i].Weather, "wear %d", i)
			}
			assert.Equal(t, tt.wantUnits, got.Units)
			assert.Equal(t, tt.wantCoat, got.Coat)
		})
	}
}
