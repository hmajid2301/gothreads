package service_test

import (
	"io"
	"log/slog"
	"net/http"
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

func TestUnitResolveWeatherLocation(t *testing.T) {
	t.Parallel()

	home := service.WeatherHome{Name: "London", Latitude: ptr(51.5), Longitude: ptr(-0.12)}
	paris := service.WeatherTripSpan{From: wd(2026, 12, 10), Through: wd(2026, 12, 12), Name: "Paris", Latitude: ptr(48.85), Longitude: ptr(2.35)}
	tests := []struct {
		name   string
		home   service.WeatherHome
		trips  []service.WeatherTripSpan
		day    time.Time
		want   service.WeatherLocation
		wantOK bool
	}{
		{name: "daily target at home", home: home, day: wd(2026, 12, 20), want: service.WeatherLocation{Latitude: 51.5, Longitude: -0.12, Name: "London", Basis: service.WeatherHomeDaily}, wantOK: true},
		{name: "older home day is assumed", home: home, day: wd(2026, 1, 3), want: service.WeatherLocation{Latitude: 51.5, Longitude: -0.12, Name: "London", Basis: service.WeatherHomeAssumed}, wantOK: true},
		{name: "leave date is on the trip", home: home, trips: []service.WeatherTripSpan{paris}, day: wd(2026, 12, 10), want: service.WeatherLocation{Latitude: 48.85, Longitude: 2.35, Name: "Paris", Basis: service.WeatherTrip}, wantOK: true},
		{name: "return date is on the trip", home: home, trips: []service.WeatherTripSpan{paris}, day: wd(2026, 12, 12), want: service.WeatherLocation{Latitude: 48.85, Longitude: 2.35, Name: "Paris", Basis: service.WeatherTrip}, wantOK: true},
		{name: "day after return is home", home: home, trips: []service.WeatherTripSpan{paris}, day: wd(2026, 12, 13), want: service.WeatherLocation{Latitude: 51.5, Longitude: -0.12, Name: "London", Basis: service.WeatherHomeAssumed}, wantOK: true},
		{name: "trip without coordinates stays blank", home: home, trips: []service.WeatherTripSpan{{From: wd(2026, 12, 10), Through: wd(2026, 12, 12), Name: "Somewhere"}}, day: wd(2026, 12, 11)},
		{name: "overlapping trips stay blank", home: home, trips: []service.WeatherTripSpan{paris, {From: wd(2026, 12, 12), Through: wd(2026, 12, 14), Name: "Rome", Latitude: ptr(41.9), Longitude: ptr(12.5)}}, day: wd(2026, 12, 12)},
		{name: "zero coordinates are valid", home: home, trips: []service.WeatherTripSpan{{From: wd(2026, 12, 10), Through: wd(2026, 12, 10), Name: "Null Island", Latitude: ptr(0.0), Longitude: ptr(0.0)}}, day: wd(2026, 12, 10), want: service.WeatherLocation{Name: "Null Island", Basis: service.WeatherTrip}, wantOK: true},
		{name: "unset home", day: wd(2026, 12, 20)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := service.ResolveWeatherLocation(service.WeatherResolveInput{Home: tt.home, Trips: tt.trips, Day: tt.day, DailyDay: wd(2026, 12, 20)})

			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitWeatherDailyDay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		tick time.Time
		zone string
		want time.Time
	}{
		{name: "london after spring forward", tick: time.Date(2026, 3, 29, 14, 30, 0, 0, time.UTC), zone: "Europe/London", want: wd(2026, 3, 28)},
		{name: "kiritimati is already tomorrow", tick: time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC), zone: "Pacific/Kiritimati", want: wd(2026, 12, 27)},
		{name: "honolulu is still the same day", tick: time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC), zone: "Pacific/Honolulu", want: wd(2026, 12, 26)},
		{name: "new year in sydney", tick: time.Date(2026, 12, 31, 14, 30, 0, 0, time.UTC), zone: "Australia/Sydney", want: wd(2026, 12, 31)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			zone, err := time.LoadLocation(tt.zone)
			require.NoError(t, err)

			assert.Equal(t, tt.want, service.WeatherDailyDay(tt.tick, zone))
		})
	}
}

func TestUnitWeatherBucketsAndSource(t *testing.T) {
	t.Parallel()

	buckets := []struct{ day, want time.Time }{
		{day: wd(1940, 1, 1), want: wd(1940, 1, 1)},
		{day: wd(1940, 1, 14), want: wd(1940, 1, 1)},
		{day: wd(1940, 1, 15), want: wd(1940, 1, 15)},
		{day: wd(2026, 12, 18), want: wd(2026, 12, 7)},
	}
	for _, b := range buckets {
		assert.Equal(t, b.want, service.WeatherBucketStart(b.day), b.day)
		assert.Equal(t, b.want.AddDate(0, 0, 13), service.WeatherBucketEnd(service.WeatherBucketStart(b.day)))
	}

	today := wd(2026, 12, 27)
	assert.Equal(t, service.WeatherArchive, service.WeatherSourceFor(wd(2026, 12, 21), today))
	assert.Equal(t, service.WeatherPastForecast, service.WeatherSourceFor(wd(2026, 12, 22), today))
	assert.Equal(t, service.WeatherPastForecast, service.WeatherSourceFor(wd(2026, 12, 26), today))
}

func TestUnitWeatherHistoryService_Plan(t *testing.T) {
	t.Parallel()

	tick := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC)
	home := service.WeatherHome{Generation: uuid.Must(uuid.NewV4()), Name: "London", Timezone: "Europe/London", Latitude: ptr(51.5), Longitude: ptr(-0.12)}
	full := make([]time.Time, 16)
	for i := range full {
		full[i] = service.WeatherHistoryFloor.AddDate(0, 0, 14*i)
	}

	tests := []struct {
		name    string
		input   service.WeatherPlanInput
		setup   func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider)
		want    func(t *testing.T, plan service.WeatherPlan)
		wantErr func(t *testing.T, err error)
	}{
		{
			name:  "skips while an import runs",
			input: service.WeatherPlanInput{Tick: tick},
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				s.EXPECT().ImportRunning(mock.Anything).Return(true, nil)
			},
			want: func(t *testing.T, plan service.WeatherPlan) { t.Helper(); assert.True(t, plan.Skipped) },
		},
		{
			name:  "skips without a home location",
			input: service.WeatherPlanInput{Tick: tick},
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				s.EXPECT().ImportRunning(mock.Anything).Return(false, nil)
				s.EXPECT().WeatherHome(mock.Anything).Return(service.WeatherHome{Generation: home.Generation}, nil)
			},
			want: func(t *testing.T, plan service.WeatherPlan) { t.Helper(); assert.True(t, plan.Skipped) },
		},
		{
			name:  "first page plans the daily target and old buckets",
			input: service.WeatherPlanInput{Tick: tick},
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				s.EXPECT().ImportRunning(mock.Anything).Return(false, nil)
				s.EXPECT().WeatherHome(mock.Anything).Return(home, nil)
				s.EXPECT().MissingWeatherBuckets(mock.Anything, service.WeatherBucketScan{From: service.WeatherHistoryFloor, Through: wd(2026, 12, 23), PageSize: 16}).
					Return([]time.Time{wd(2025, 2, 17), wd(2026, 12, 21)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, service.WeatherWindow{From: wd(2025, 2, 17), Through: wd(2027, 1, 3)}).Return(nil, nil)
			},
			want: func(t *testing.T, plan service.WeatherPlan) {
				t.Helper()
				assert.Equal(t, wd(2026, 12, 26), plan.DailyDay)
				assert.True(t, plan.Daily)
				require.Len(t, plan.Buckets, 2)
				assert.Equal(t, service.WeatherBucket{From: wd(2025, 2, 17), Through: wd(2025, 3, 2), Archive: true, Selector: plan.Buckets[0].Selector}, plan.Buckets[0])
				assert.Equal(t, wd(2026, 12, 23), plan.Buckets[1].Through)
				assert.False(t, plan.Buckets[1].Archive)
				assert.Len(t, plan.Buckets[0].Selector, 16)
				assert.True(t, plan.Next.IsZero())
			},
		},
		{
			name:  "full page continues after the last scanned bucket",
			input: service.WeatherPlanInput{Tick: tick, From: wd(1939, 6, 1)},
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				s.EXPECT().ImportRunning(mock.Anything).Return(false, nil)
				s.EXPECT().WeatherHome(mock.Anything).Return(home, nil)
				s.EXPECT().MissingWeatherBuckets(mock.Anything, mock.Anything).Return(full, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
			},
			want: func(t *testing.T, plan service.WeatherPlan) {
				t.Helper()
				assert.False(t, plan.Daily)
				assert.Len(t, plan.Buckets, 16)
				assert.Equal(t, full[15].AddDate(0, 0, 14), plan.Next)
			},
		},
		{
			name:  "legacy blank zone is filled from the provider",
			input: service.WeatherPlanInput{Tick: tick, From: wd(2026, 12, 25)},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				legacy := home
				legacy.Timezone = ""
				s.EXPECT().ImportRunning(mock.Anything).Return(false, nil)
				s.EXPECT().WeatherHome(mock.Anything).Return(legacy, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(time.Time{}, nil)
				p.EXPECT().Timezone(mock.Anything, service.WeatherCoordinates{Latitude: 51.5, Longitude: -0.12}).Return(mustZone(t, "Pacific/Kiritimati"), nil)
				s.EXPECT().FillWeatherTimezone(mock.Anything, service.WeatherZoneFill{Home: legacy, Zone: "Pacific/Kiritimati"}).Return(true, nil)
			},
			want: func(t *testing.T, plan service.WeatherPlan) {
				t.Helper()
				assert.Equal(t, wd(2026, 12, 27), plan.DailyDay)
			},
		},
		{
			name:  "legacy zone fill retries when home changed",
			input: service.WeatherPlanInput{Tick: tick},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				legacy := home
				legacy.Timezone = ""
				s.EXPECT().ImportRunning(mock.Anything).Return(false, nil)
				s.EXPECT().WeatherHome(mock.Anything).Return(legacy, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(time.Time{}, nil)
				p.EXPECT().Timezone(mock.Anything, mock.Anything).Return(mustZone(t, "Europe/London"), nil)
				s.EXPECT().FillWeatherTimezone(mock.Anything, mock.Anything).Return(false, nil)
			},
			wantErr: func(t *testing.T, err error) { t.Helper(); require.ErrorContains(t, err, "home location changed") },
		},
		{
			name:  "zone lookup waits for the shared budget",
			input: service.WeatherPlanInput{Tick: tick},
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				legacy := home
				legacy.Timezone = ""
				s.EXPECT().ImportRunning(mock.Anything).Return(false, nil)
				s.EXPECT().WeatherHome(mock.Anything).Return(legacy, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(tick.Add(time.Minute), nil)
			},
			wantErr: func(t *testing.T, err error) {
				t.Helper()
				var deferErr *service.WeatherDeferError
				require.ErrorAs(t, err, &deferErr)
				assert.Equal(t, tick.Add(time.Minute), deferErr.Until)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := mocks.NewMockWeatherHistoryStore(t)
			provider := mocks.NewMockWeatherHistoryProvider(t)
			tt.setup(store, provider)
			svc := newWeatherHistoryService(store, provider, service.WeatherHistoryConfig{Enabled: true}, tick)

			plan, err := svc.Plan(t.Context(), tt.input)

			if tt.wantErr != nil {
				tt.wantErr(t, err)
				return
			}
			require.NoError(t, err)
			tt.want(t, plan)
		})
	}
}

func TestUnitWeatherHistoryService_Fetch(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)
	userID := uuid.Must(uuid.NewV4())
	home := service.WeatherHome{Generation: uuid.Must(uuid.NewV4()), Name: "London", Timezone: "Europe/London", Latitude: ptr(51.5), Longitude: ptr(-0.12)}
	daily := service.WeatherFetchInput{DailyDay: wd(2026, 12, 26), Daily: true, Window: service.WeatherWindow{From: wd(2026, 12, 24), Through: wd(2026, 12, 26)}}
	london := mustZone(t, "Europe/London")
	reading := service.WeatherHistoryReading{TempMinC: ptr(0.0), TempMaxC: ptr(9.0), PrecipitationMM: ptr(4.1), WeatherCode: ptr(61)}
	row := func(day time.Time, basis service.WeatherLocationBasis, source service.WeatherSource) service.RecordedWeather {
		return service.RecordedWeather{
			UserID: userID, Day: day, TempMinC: 0, TempMaxC: 9, PrecipitationMM: 4.1, WeatherCode: 61, Latitude: 51.5, Longitude: -0.12,
			Timezone: "Europe/London", LocationName: "London", LocationBasis: basis, Source: source,
		}
	}

	tests := []struct {
		name    string
		input   service.WeatherFetchInput
		config  service.WeatherHistoryConfig
		setup   func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider)
		want    service.WeatherFetchResult
		wantErr func(t *testing.T, err error)
	}{
		{
			name:  "daily lane fills missing days with explicit dates",
			input: daily,
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecordedWeatherDays(mock.Anything, daily.Window).Return([]time.Time{wd(2026, 12, 24)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, daily.Window).Return(nil, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, service.WeatherReservation{Now: now, Interval: 5 * time.Second, DailyLimit: 2000}).Return(time.Time{}, nil)
				p.EXPECT().History(mock.Anything, service.WeatherHistoryRequest{Latitude: 51.5, Longitude: -0.12, From: wd(2026, 12, 25), Through: wd(2026, 12, 26), Source: service.WeatherPastForecast}).
					Return(service.WeatherHistoryResponse{Zone: london, Days: map[time.Time]service.WeatherHistoryReading{wd(2026, 12, 25): reading, wd(2026, 12, 26): reading}}, nil)
				s.EXPECT().SaveWeather(mock.Anything, service.WeatherSave{Generation: home.Generation, DailyDay: daily.DailyDay, Window: daily.Window, Rows: []service.RecordedWeather{
					row(wd(2026, 12, 25), service.WeatherHomeAssumed, service.WeatherPastForecast), row(wd(2026, 12, 26), service.WeatherHomeDaily, service.WeatherPastForecast),
				}}).Return(2, nil)
			},
			want: service.WeatherFetchResult{Candidates: 2, Filled: 2},
		},
		{
			name:   "budget knobs only go down and null days stay missing",
			input:  daily,
			config: service.WeatherHistoryConfig{MinInterval: 30 * time.Second, DailyLimit: 5000},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecordedWeatherDays(mock.Anything, mock.Anything).Return([]time.Time{wd(2026, 12, 24), wd(2026, 12, 25)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, service.WeatherReservation{Now: now, Interval: 30 * time.Second, DailyLimit: 2000}).Return(time.Time{}, nil)
				p.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{Zone: london, Days: map[time.Time]service.WeatherHistoryReading{
					wd(2026, 12, 26): {TempMinC: ptr(1.0), TempMaxC: nil, PrecipitationMM: ptr(0.0), WeatherCode: ptr(3)},
				}}, nil)
			},
			want: service.WeatherFetchResult{Candidates: 1, Missing: 1},
		},
		{
			name:  "bucket lane splits archive and recent requests and trips",
			input: service.WeatherFetchInput{DailyDay: wd(2026, 12, 26), Window: service.WeatherWindow{From: wd(2026, 12, 10), Through: wd(2026, 12, 23)}},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().MissingWeatherDays(mock.Anything, mock.Anything).Return([]time.Time{wd(2026, 12, 10), wd(2026, 12, 12), wd(2026, 12, 15), wd(2026, 12, 23)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return([]service.WeatherTripSpan{{From: wd(2026, 12, 15), Through: wd(2026, 12, 15), Name: "Paris", Latitude: ptr(48.85), Longitude: ptr(2.35)}}, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(time.Time{}, nil).Times(3)
				p.EXPECT().History(mock.Anything, service.WeatherHistoryRequest{Latitude: 51.5, Longitude: -0.12, From: wd(2026, 12, 10), Through: wd(2026, 12, 12), Source: service.WeatherArchive}).
					Return(service.WeatherHistoryResponse{Zone: london, Days: map[time.Time]service.WeatherHistoryReading{wd(2026, 12, 10): reading, wd(2026, 12, 11): reading, wd(2026, 12, 12): reading}}, nil)
				p.EXPECT().History(mock.Anything, service.WeatherHistoryRequest{Latitude: 48.85, Longitude: 2.35, From: wd(2026, 12, 15), Through: wd(2026, 12, 15), Source: service.WeatherArchive}).
					Return(service.WeatherHistoryResponse{Zone: mustZone(t, "Europe/Paris"), Days: map[time.Time]service.WeatherHistoryReading{wd(2026, 12, 15): reading}}, nil)
				p.EXPECT().History(mock.Anything, service.WeatherHistoryRequest{Latitude: 51.5, Longitude: -0.12, From: wd(2026, 12, 23), Through: wd(2026, 12, 23), Source: service.WeatherPastForecast}).
					Return(service.WeatherHistoryResponse{Zone: london, Days: map[time.Time]service.WeatherHistoryReading{wd(2026, 12, 23): reading}}, nil)
				s.EXPECT().SaveWeather(mock.Anything, mock.MatchedBy(func(in service.WeatherSave) bool { return len(in.Rows) == 2 })).Return(2, nil)
				s.EXPECT().SaveWeather(mock.Anything, mock.MatchedBy(func(in service.WeatherSave) bool {
					return len(in.Rows) == 1 && in.Rows[0].LocationBasis == service.WeatherTrip && in.Rows[0].Timezone == "Europe/Paris"
				})).Return(1, nil)
				s.EXPECT().SaveWeather(mock.Anything, mock.MatchedBy(func(in service.WeatherSave) bool {
					return len(in.Rows) == 1 && in.Rows[0].Source == service.WeatherPastForecast
				})).Return(0, nil)
			},
			want: service.WeatherFetchResult{Candidates: 4, Filled: 3, Missing: 1},
		},
		{
			name:  "429 persists the shared cooldown and defers",
			input: daily,
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecordedWeatherDays(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(time.Time{}, nil)
				p.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{}, &service.WeatherHistoryStatusError{Status: http.StatusTooManyRequests})
				s.EXPECT().CooldownWeather(mock.Anything, now.Add(15*time.Minute)).Return(nil)
			},
			want: service.WeatherFetchResult{Candidates: 3},
			wantErr: func(t *testing.T, err error) {
				t.Helper()
				var deferErr *service.WeatherDeferError
				require.ErrorAs(t, err, &deferErr)
				assert.Equal(t, now.Add(15*time.Minute), deferErr.Until)
			},
		},
		{
			name:  "429 honours retry-after",
			input: daily,
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecordedWeatherDays(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(time.Time{}, nil)
				p.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{}, &service.WeatherHistoryStatusError{Status: http.StatusTooManyRequests, RetryAfter: now.Add(time.Minute)})
				s.EXPECT().CooldownWeather(mock.Anything, now.Add(time.Minute)).Return(nil)
			},
			want:    service.WeatherFetchResult{Candidates: 3},
			wantErr: func(t *testing.T, err error) { t.Helper(); require.ErrorAs(t, err, new(*service.WeatherDeferError)) },
		},
		{
			name:  "unexpected 4xx is permanent",
			input: daily,
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecordedWeatherDays(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(time.Time{}, nil)
				p.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{}, &service.WeatherHistoryStatusError{Status: http.StatusBadRequest})
			},
			want:    service.WeatherFetchResult{Candidates: 3},
			wantErr: func(t *testing.T, err error) { t.Helper(); require.ErrorIs(t, err, service.ErrJobPermanent) },
		},
		{
			name:  "5xx retries",
			input: daily,
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecordedWeatherDays(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(time.Time{}, nil)
				p.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{}, &service.WeatherHistoryStatusError{Status: http.StatusBadGateway})
			},
			want: service.WeatherFetchResult{Candidates: 3},
			wantErr: func(t *testing.T, err error) {
				t.Helper()
				require.Error(t, err)
				assert.NotErrorIs(t, err, service.ErrJobPermanent)
				assert.NotErrorAs(t, err, new(*service.WeatherDeferError))
			},
		},
		{
			name:  "budget deferral makes no request",
			input: daily,
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecordedWeatherDays(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(now.Add(5*time.Second), nil)
			},
			want:    service.WeatherFetchResult{Candidates: 3},
			wantErr: func(t *testing.T, err error) { t.Helper(); require.ErrorAs(t, err, new(*service.WeatherDeferError)) },
		},
		{
			name:  "archive day still inside the lag at the returned zone is discarded",
			input: service.WeatherFetchInput{DailyDay: wd(2026, 12, 27), Window: service.WeatherWindow{From: wd(2026, 12, 22), Through: wd(2026, 12, 22)}},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, service.WeatherHome{Generation: home.Generation, Name: "Kiritimati", Timezone: "Pacific/Kiritimati", Latitude: ptr(1.87), Longitude: ptr(-157.4)})
				s.EXPECT().MissingWeatherDays(mock.Anything, mock.Anything).Return([]time.Time{wd(2026, 12, 22)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return([]service.WeatherTripSpan{{From: wd(2026, 12, 22), Through: wd(2026, 12, 22), Name: "Honolulu", Latitude: ptr(21.3), Longitude: ptr(-157.8)}}, nil)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(time.Time{}, nil)
				p.EXPECT().History(mock.Anything, mock.MatchedBy(func(r service.WeatherHistoryRequest) bool { return r.Source == service.WeatherArchive })).
					Return(service.WeatherHistoryResponse{Zone: mustZone(t, "Pacific/Honolulu"), Days: map[time.Time]service.WeatherHistoryReading{wd(2026, 12, 22): reading}}, nil)
			},
			want: service.WeatherFetchResult{Candidates: 1, Missing: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := mocks.NewMockWeatherHistoryStore(t)
			provider := mocks.NewMockWeatherHistoryProvider(t)
			tt.setup(store, provider)
			svc := newWeatherHistoryService(store, provider, tt.config, now)
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})

			got, err := svc.Fetch(ctx, tt.input)

			if tt.wantErr != nil {
				tt.wantErr(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func newWeatherHistoryService(store service.WeatherHistoryStore, provider service.WeatherHistoryProvider, config service.WeatherHistoryConfig, now time.Time) *service.WeatherHistoryService {
	return service.NewWeatherHistoryService(service.NewWeatherHistoryServiceInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Store: store, Provider: provider, Config: config,
		Now: func() time.Time { return now },
	})
}

func eligible(s *mocks.MockWeatherHistoryStore, home service.WeatherHome) {
	s.EXPECT().ImportRunning(mock.Anything).Return(false, nil)
	s.EXPECT().WeatherHome(mock.Anything).Return(home, nil)
}

func wd(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	zone, err := time.LoadLocation(name)
	require.NoError(t, err)
	return zone
}
