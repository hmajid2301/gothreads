package service_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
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
	london := selector(home.Generation, 51.5, -0.12, "London")
	paris := selector(home.Generation, 48.85, 2.35, "Paris")
	parisTrip := service.WeatherTripSpan{From: wd(2026, 12, 26), Through: wd(2026, 12, 26), Name: "Paris", Latitude: ptr(48.85), Longitude: ptr(2.35)}
	legacy := home
	legacy.Timezone = ""
	corrupt := home
	corrupt.Timezone = "Mars/Base"
	budget := service.WeatherReservation{Interval: 5 * time.Second, DailyLimit: 2000, Horizon: 10 * time.Minute}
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
				eligible(s, service.WeatherHome{Generation: home.Generation})
			},
			want: func(t *testing.T, plan service.WeatherPlan) { t.Helper(); assert.True(t, plan.Skipped) },
		},
		{
			name:  "first page plans one fetch per daily location and per bucket source and location",
			input: service.WeatherPlanInput{Tick: tick},
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().MissingWeatherBuckets(mock.Anything, service.WeatherBucketScan{From: service.WeatherHistoryFloor, Through: wd(2026, 12, 23), PageSize: 16}).
					Return([]time.Time{wd(2025, 2, 17), wd(2026, 12, 21)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, service.WeatherWindow{From: wd(2025, 2, 17), Through: wd(2026, 12, 26)}).Return([]service.WeatherTripSpan{parisTrip}, nil)
				s.EXPECT().RecordedWeatherDays(mock.Anything, service.WeatherWindow{From: wd(2026, 12, 24), Through: wd(2026, 12, 26)}).Return([]time.Time{wd(2026, 12, 24)}, nil)
				s.EXPECT().MissingWeatherDays(mock.Anything, service.WeatherWindow{From: wd(2025, 2, 17), Through: wd(2026, 12, 23)}).
					Return([]time.Time{wd(2025, 2, 20), wd(2025, 2, 25), wd(2026, 12, 21), wd(2026, 12, 23)}, nil)
				s.EXPECT().RecentArchiveAttempts(mock.Anything, service.WeatherWindow{From: wd(2025, 2, 17), Through: wd(2026, 12, 21)}).Return(nil, nil)
			},
			want: func(t *testing.T, plan service.WeatherPlan) {
				t.Helper()
				daily := func(sel string) service.WeatherGroup {
					return service.WeatherGroup{Daily: true, From: wd(2026, 12, 24), Through: wd(2026, 12, 26), Source: service.WeatherPastForecast, Selector: sel}
				}
				assert.Equal(t, wd(2026, 12, 26), plan.DailyDay)
				assert.Equal(t, []service.WeatherGroup{
					daily(london),
					daily(paris),
					{BucketStart: wd(2025, 2, 17), From: wd(2025, 2, 17), Through: wd(2025, 3, 2), Source: service.WeatherArchive, Selector: london},
					{BucketStart: wd(2026, 12, 21), From: wd(2026, 12, 21), Through: wd(2026, 12, 23), Source: service.WeatherArchive, Selector: london},
					{BucketStart: wd(2026, 12, 21), From: wd(2026, 12, 21), Through: wd(2026, 12, 23), Source: service.WeatherPastForecast, Selector: london},
				}, plan.Groups)
				assert.True(t, plan.Next.IsZero())
			},
		},
		{
			name:  "archive buckets attempted in the last seven days are not planned again",
			input: service.WeatherPlanInput{Tick: tick, From: wd(2025, 2, 17)},
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().MissingWeatherBuckets(mock.Anything, mock.Anything).Return([]time.Time{wd(2025, 2, 17)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().MissingWeatherDays(mock.Anything, mock.Anything).Return([]time.Time{wd(2025, 2, 20)}, nil)
				s.EXPECT().RecentArchiveAttempts(mock.Anything, mock.Anything).Return([]service.WeatherArchiveAttempt{{BucketStart: wd(2025, 2, 17), Selector: london}}, nil)
			},
			want: func(t *testing.T, plan service.WeatherPlan) { t.Helper(); assert.Empty(t, plan.Groups) },
		},
		{
			name:  "full page continues after the last scanned bucket",
			input: service.WeatherPlanInput{Tick: tick, From: wd(1939, 6, 1)},
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().MissingWeatherBuckets(mock.Anything, mock.Anything).Return(full, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().MissingWeatherDays(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().RecentArchiveAttempts(mock.Anything, mock.Anything).Return(nil, nil)
			},
			want: func(t *testing.T, plan service.WeatherPlan) {
				t.Helper()
				assert.Empty(t, plan.Groups)
				assert.Equal(t, full[15].AddDate(0, 0, 14), plan.Next)
			},
		},
		{
			name:  "legacy blank zone is filled from the provider",
			input: service.WeatherPlanInput{Tick: tick, From: wd(2026, 12, 25)},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, legacy)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, budget).Return(service.WeatherSlot{Granted: true}, nil)
				p.EXPECT().Timezone(mock.Anything, service.WeatherCoordinates{Latitude: 51.5, Longitude: -0.12}).Return(mustZone(t, "Pacific/Kiritimati"), nil)
				s.EXPECT().FillWeatherTimezone(mock.Anything, service.WeatherZoneFill{Home: legacy, Zone: "Pacific/Kiritimati"}).Return(true, nil)
			},
			want: func(t *testing.T, plan service.WeatherPlan) {
				t.Helper()
				assert.Equal(t, wd(2026, 12, 27), plan.DailyDay)
			},
		},
		{
			name:  "invalid stored zone is replaced like a blank one",
			input: service.WeatherPlanInput{Tick: tick, From: wd(2026, 12, 25)},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, corrupt)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, budget).Return(service.WeatherSlot{Granted: true}, nil)
				p.EXPECT().Timezone(mock.Anything, mock.Anything).Return(mustZone(t, "Europe/London"), nil)
				s.EXPECT().FillWeatherTimezone(mock.Anything, service.WeatherZoneFill{Home: corrupt, Zone: "Europe/London"}).Return(true, nil)
			},
			want: func(t *testing.T, plan service.WeatherPlan) {
				t.Helper()
				assert.Equal(t, wd(2026, 12, 26), plan.DailyDay)
			},
		},
		{
			name:  "legacy zone fill retries when home changed",
			input: service.WeatherPlanInput{Tick: tick},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, legacy)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(service.WeatherSlot{Granted: true}, nil)
				p.EXPECT().Timezone(mock.Anything, mock.Anything).Return(mustZone(t, "Europe/London"), nil)
				s.EXPECT().FillWeatherTimezone(mock.Anything, mock.Anything).Return(false, nil)
			},
			wantErr: func(t *testing.T, err error) { t.Helper(); require.ErrorContains(t, err, "home location changed") },
		},
		{
			name:  "zone lookup waits for its held slot",
			input: service.WeatherPlanInput{Tick: tick},
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				eligible(s, legacy)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(service.WeatherSlot{At: tick.Add(time.Minute), Held: true}, nil)
			},
			wantErr: func(t *testing.T, err error) {
				t.Helper()
				var deferErr *service.WeatherDeferError
				require.ErrorAs(t, err, &deferErr)
				assert.Equal(t, tick.Add(time.Minute), deferErr.Until)
			},
		},
		{
			name:  "a slot beyond the horizon is not held and the wake-up is jittered",
			input: service.WeatherPlanInput{Tick: tick},
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				eligible(s, legacy)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(service.WeatherSlot{At: tick.Add(20 * time.Minute)}, nil)
			},
			wantErr: func(t *testing.T, err error) {
				t.Helper()
				var deferErr *service.WeatherDeferError
				require.ErrorAs(t, err, &deferErr)
				assert.Equal(t, tick.Add(20*time.Minute+7*time.Second), deferErr.Until)
			},
		},
		{
			name:  "a 4xx on the zone lookup pauses history for a day",
			input: service.WeatherPlanInput{Tick: tick},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, legacy)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(service.WeatherSlot{Granted: true}, nil)
				p.EXPECT().Timezone(mock.Anything, mock.Anything).Return(nil, &service.WeatherHistoryStatusError{Status: http.StatusBadRequest})
				s.EXPECT().CooldownWeather(mock.Anything, tick.Add(24*time.Hour)).Return(true, nil)
			},
			wantErr: func(t *testing.T, err error) { t.Helper(); require.ErrorIs(t, err, service.ErrJobPermanent) },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := mocks.NewMockWeatherHistoryStore(t)
			provider := mocks.NewMockWeatherHistoryProvider(t)
			tt.setup(store, provider)
			svc := newWeatherHistoryService(weatherServiceInput{store: store, provider: provider, now: tick})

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

func TestUnitWeatherHistoryService_PlanTelemetry(t *testing.T) {
	t.Parallel()

	tick := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC)
	home := service.WeatherHome{Generation: uuid.Must(uuid.NewV4()), Name: "London", Timezone: "Europe/London", Latitude: ptr(51.5), Longitude: ptr(-0.12)}
	tests := []struct {
		name       string
		setup      func(s *mocks.MockWeatherHistoryStore)
		wantEvents []string
		wantAge    *int
		wantErr    bool
	}{
		{
			name: "a database error is not counted as a skip",
			setup: func(s *mocks.MockWeatherHistoryStore) {
				s.EXPECT().ImportRunning(mock.Anything).Return(false, errors.New("boom"))
			},
			wantErr: true,
		},
		{
			name:       "a running import is a skip",
			setup:      func(s *mocks.MockWeatherHistoryStore) { s.EXPECT().ImportRunning(mock.Anything).Return(true, nil) },
			wantEvents: []string{"users_skipped"},
		},
		{
			name: "the first page reports the oldest missing activity day",
			setup: func(s *mocks.MockWeatherHistoryStore) {
				eligible(s, home)
				s.EXPECT().MissingWeatherBuckets(mock.Anything, mock.Anything).Return([]time.Time{wd(2026, 11, 23)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().RecordedWeatherDays(mock.Anything, mock.Anything).Return([]time.Time{wd(2026, 12, 24), wd(2026, 12, 25), wd(2026, 12, 26)}, nil)
				s.EXPECT().MissingWeatherDays(mock.Anything, mock.Anything).Return([]time.Time{wd(2026, 11, 27)}, nil)
				s.EXPECT().RecentArchiveAttempts(mock.Anything, mock.Anything).Return(nil, nil)
			},
			wantEvents: []string{"users_discovered"},
			wantAge:    ptr(30),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := mocks.NewMockWeatherHistoryStore(t)
			tt.setup(store)
			recorder := mocks.NewMockWeatherHistoryRecorder(t)
			var events []string
			recorder.EXPECT().RecordWeatherHistory(mock.Anything, mock.Anything).Run(func(_ context.Context, e service.WeatherHistoryEvent) {
				events = append(events, e.Name)
			}).Maybe()
			if tt.wantAge != nil {
				recorder.EXPECT().RecordWeatherBacklog(mock.Anything, service.WeatherBacklog{Tick: tick, OldestMissingDays: *tt.wantAge}).Once()
			}
			svc := newWeatherHistoryService(weatherServiceInput{store: store, recorder: recorder, now: tick})

			_, err := svc.Plan(t.Context(), service.WeatherPlanInput{Tick: tick})

			assert.Equal(t, tt.wantErr, err != nil)
			assert.Equal(t, tt.wantEvents, events)
		})
	}
}

func TestUnitWeatherSelector(t *testing.T) {
	t.Parallel()

	tick := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC)
	home := service.WeatherHome{Generation: uuid.Must(uuid.NewV4()), Name: "London", Timezone: "Europe/London", Latitude: ptr(51.5), Longitude: ptr(-0.12)}
	restored := home
	restored.Generation = uuid.Must(uuid.NewV4())
	tests := []struct {
		name   string
		home   service.WeatherHome
		secret string
		same   bool
	}{
		{name: "same inputs give the same selector", home: home, secret: "test-secret", same: true},
		{name: "a replacement generation gives a new selector", home: restored, secret: "test-secret"},
		{name: "another server secret gives a new selector", home: home, secret: "other-secret"},
	}
	plan := func(t *testing.T, h service.WeatherHome, secret string) service.WeatherPlan {
		t.Helper()
		store := mocks.NewMockWeatherHistoryStore(t)
		eligible(store, h)
		store.EXPECT().MissingWeatherBuckets(mock.Anything, mock.Anything).Return(nil, nil)
		store.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
		store.EXPECT().RecordedWeatherDays(mock.Anything, mock.Anything).Return(nil, nil)
		svc := newWeatherHistoryService(weatherServiceInput{store: store, now: tick, secret: secret})
		got, err := svc.Plan(t.Context(), service.WeatherPlanInput{Tick: tick})
		require.NoError(t, err)
		require.Len(t, got.Groups, 1)
		return got
	}
	base := plan(t, home, "test-secret").Groups[0].Selector
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := plan(t, tt.home, tt.secret).Groups[0].Selector

			assert.Len(t, got, 32)
			assert.NotContains(t, got, "51.5")
			assert.Equal(t, tt.same, got == base)
		})
	}
	assert.Equal(t, selector(home.Generation, 51.5, -0.12, "London"), base, "HMAC-SHA256 over generation and location")
}

func TestUnitWeatherHistoryService_Fetch(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)
	userID := uuid.Must(uuid.NewV4())
	home := service.WeatherHome{Generation: uuid.Must(uuid.NewV4()), Name: "London", Timezone: "Europe/London", Latitude: ptr(51.5), Longitude: ptr(-0.12)}
	londonSel := selector(home.Generation, 51.5, -0.12, "London")
	parisSel := selector(home.Generation, 48.85, 2.35, "Paris")
	parisTrip := func(from, through time.Time) []service.WeatherTripSpan {
		return []service.WeatherTripSpan{{From: from, Through: through, Name: "Paris", Latitude: ptr(48.85), Longitude: ptr(2.35)}}
	}
	daily := service.WeatherFetchInput{
		DailyDay: wd(2026, 12, 26), Daily: true, Window: service.WeatherWindow{From: wd(2026, 12, 24), Through: wd(2026, 12, 26)},
		Source: service.WeatherPastForecast, Selector: londonSel,
	}
	dailyTrip := daily
	dailyTrip.Selector = parisSel
	bucket := service.WeatherFetchInput{
		DailyDay: wd(2026, 12, 26), Window: service.WeatherWindow{From: wd(2026, 12, 7), Through: wd(2026, 12, 20)},
		Source: service.WeatherArchive, Selector: londonSel,
	}
	bucketAttempt := service.WeatherArchiveAttempt{BucketStart: wd(2026, 12, 7), Selector: londonSel}
	london := mustZone(t, "Europe/London")
	reading := service.WeatherHistoryReading{TempMinC: ptr(0.0), TempMaxC: ptr(9.0), PrecipitationMM: ptr(4.1), WeatherCode: ptr(61)}
	readings := func(days ...time.Time) map[time.Time]service.WeatherHistoryReading {
		out := map[time.Time]service.WeatherHistoryReading{}
		for _, d := range days {
			out[d] = reading
		}
		return out
	}
	row := func(day time.Time, basis service.WeatherLocationBasis, source service.WeatherSource) service.RecordedWeather {
		return service.RecordedWeather{
			UserID: userID, Day: day, TempMinC: 0, TempMaxC: 9, PrecipitationMM: 4.1, WeatherCode: 61, Latitude: 51.5, Longitude: -0.12,
			Timezone: "Europe/London", LocationName: "London", LocationBasis: basis, Source: source,
		}
	}
	tripRow := row(wd(2026, 12, 26), service.WeatherTrip, service.WeatherPastForecast)
	tripRow.Latitude, tripRow.Longitude, tripRow.LocationName, tripRow.Timezone = 48.85, 2.35, "Paris", "Europe/Paris"
	dailyCandidates := func(s *mocks.MockWeatherHistoryStore, recorded ...time.Time) {
		eligible(s, home)
		s.EXPECT().RecordedWeatherDays(mock.Anything, daily.Window).Return(recorded, nil)
		s.EXPECT().WeatherTrips(mock.Anything, daily.Window).Return(nil, nil)
	}
	granted := func(s *mocks.MockWeatherHistoryStore) {
		s.EXPECT().ReserveWeatherSlot(mock.Anything, service.WeatherReservation{Interval: 5 * time.Second, DailyLimit: 2000, Horizon: 10 * time.Minute}).
			Return(service.WeatherSlot{Granted: true}, nil).Once()
	}
	providerFails := func(status int, retryAfter time.Time) func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
		return func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
			dailyCandidates(s)
			granted(s)
			p.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{}, &service.WeatherHistoryStatusError{Status: status, RetryAfter: retryAfter}).Once()
		}
	}
	isDefer := func(until time.Time) func(t *testing.T, err error) {
		return func(t *testing.T, err error) {
			t.Helper()
			var deferErr *service.WeatherDeferError
			require.ErrorAs(t, err, &deferErr)
			assert.Equal(t, until, deferErr.Until)
		}
	}
	isPermanent := func(t *testing.T, err error) { t.Helper(); require.ErrorIs(t, err, service.ErrJobPermanent) }

	tests := []struct {
		name       string
		input      service.WeatherFetchInput
		attempt    *service.JobAttempt
		setup      func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider)
		want       service.WeatherFetchResult
		wantErr    func(t *testing.T, err error)
		wantEvents []string
	}{
		{
			name:  "daily job fetches only its own location group",
			input: daily,
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecordedWeatherDays(mock.Anything, daily.Window).Return([]time.Time{wd(2026, 12, 24)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, daily.Window).Return(parisTrip(wd(2026, 12, 26), wd(2026, 12, 26)), nil)
				granted(s)
				p.EXPECT().History(mock.Anything, service.WeatherHistoryRequest{Latitude: 51.5, Longitude: -0.12, From: wd(2026, 12, 25), Through: wd(2026, 12, 25), Source: service.WeatherPastForecast}).
					Return(service.WeatherHistoryResponse{Zone: london, Days: readings(wd(2026, 12, 25))}, nil).Once()
				s.EXPECT().SaveWeather(mock.Anything, service.WeatherSave{Generation: home.Generation, DailyDay: daily.DailyDay, Window: daily.Window, Rows: []service.RecordedWeather{
					row(wd(2026, 12, 25), service.WeatherHomeAssumed, service.WeatherPastForecast),
				}}).Return(service.WeatherSaveResult{Inserted: 1}, nil)
			},
			want: service.WeatherFetchResult{Candidates: 1, Filled: 1, Requested: true},
		},
		{
			name:  "daily target on a trip is stored as a trip day",
			input: dailyTrip,
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecordedWeatherDays(mock.Anything, daily.Window).Return([]time.Time{wd(2026, 12, 24), wd(2026, 12, 25)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, daily.Window).Return(parisTrip(wd(2026, 12, 26), wd(2026, 12, 28)), nil)
				granted(s)
				p.EXPECT().History(mock.Anything, service.WeatherHistoryRequest{Latitude: 48.85, Longitude: 2.35, From: wd(2026, 12, 26), Through: wd(2026, 12, 26), Source: service.WeatherPastForecast}).
					Return(service.WeatherHistoryResponse{Zone: mustZone(t, "Europe/Paris"), Days: readings(wd(2026, 12, 26))}, nil).Once()
				s.EXPECT().SaveWeather(mock.Anything, service.WeatherSave{Generation: home.Generation, DailyDay: daily.DailyDay, Window: daily.Window, Rows: []service.RecordedWeather{tripRow}}).
					Return(service.WeatherSaveResult{Inserted: 1}, nil)
			},
			want: service.WeatherFetchResult{Candidates: 1, Filled: 1, Requested: true},
		},
		{
			name:  "null days stay missing and the job still completes",
			input: daily,
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				dailyCandidates(s, wd(2026, 12, 24))
				granted(s)
				p.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{Zone: london, Days: map[time.Time]service.WeatherHistoryReading{
					wd(2026, 12, 25): reading,
					wd(2026, 12, 26): {TempMinC: ptr(1.0), TempMaxC: nil, PrecipitationMM: ptr(0.0), WeatherCode: ptr(3)},
				}}, nil).Once()
				s.EXPECT().SaveWeather(mock.Anything, mock.MatchedBy(func(in service.WeatherSave) bool { return len(in.Rows) == 1 })).Return(service.WeatherSaveResult{Inserted: 1}, nil)
			},
			want: service.WeatherFetchResult{Candidates: 2, Filled: 1, Missing: 1, Requested: true},
		},
		{
			name:  "rows another worker already saved count as already recorded",
			input: daily,
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				dailyCandidates(s)
				granted(s)
				p.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{Zone: london, Days: readings(wd(2026, 12, 24), wd(2026, 12, 25), wd(2026, 12, 26))}, nil).Once()
				s.EXPECT().SaveWeather(mock.Anything, mock.Anything).Return(service.WeatherSaveResult{Inserted: 1, AlreadyRecorded: 1, Stale: 1}, nil)
			},
			want: service.WeatherFetchResult{Candidates: 3, Filled: 1, AlreadyRecorded: 1, Missing: 1, Requested: true},
		},
		{
			name:  "a moved home no longer matches the job and makes no request",
			input: daily,
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				moved := home
				moved.Latitude, moved.Longitude = ptr(53.48), ptr(-2.24)
				eligible(s, moved)
				s.EXPECT().RecordedWeatherDays(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
			},
		},
		{
			name:  "archive bucket records its attempt after a response",
			input: bucket,
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecentArchiveAttempts(mock.Anything, service.WeatherWindow{From: wd(2026, 12, 7), Through: wd(2026, 12, 7)}).Return(nil, nil)
				s.EXPECT().MissingWeatherDays(mock.Anything, bucket.Window).Return([]time.Time{wd(2026, 12, 10), wd(2026, 12, 12), wd(2026, 12, 15)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, bucket.Window).Return(parisTrip(wd(2026, 12, 15), wd(2026, 12, 15)), nil)
				granted(s)
				p.EXPECT().History(mock.Anything, service.WeatherHistoryRequest{Latitude: 51.5, Longitude: -0.12, From: wd(2026, 12, 10), Through: wd(2026, 12, 12), Source: service.WeatherArchive}).
					Return(service.WeatherHistoryResponse{Zone: london, Days: readings(wd(2026, 12, 10), wd(2026, 12, 11), wd(2026, 12, 12))}, nil).Once()
				s.EXPECT().SaveWeather(mock.Anything, mock.MatchedBy(func(in service.WeatherSave) bool { return len(in.Rows) == 2 })).Return(service.WeatherSaveResult{Inserted: 2}, nil)
				s.EXPECT().RecordArchiveAttempt(mock.Anything, bucketAttempt).Return(nil)
			},
			want: service.WeatherFetchResult{Candidates: 2, Filled: 2, Requested: true},
		},
		{
			name:  "an archive bucket attempted in the last seven days makes no request",
			input: bucket,
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecentArchiveAttempts(mock.Anything, mock.Anything).Return([]service.WeatherArchiveAttempt{bucketAttempt}, nil)
			},
		},
		{
			name:    "429 without retry-after waits at least 15 minutes",
			input:   daily,
			setup:   chain(providerFails(http.StatusTooManyRequests, time.Time{}), cooldown(now.Add(15*time.Minute), true)),
			want:    service.WeatherFetchResult{Candidates: 3, Requested: true},
			wantErr: isDefer(now.Add(15 * time.Minute)),
		},
		{
			name:    "429 retry-after below 15 minutes is raised",
			input:   daily,
			setup:   chain(providerFails(http.StatusTooManyRequests, now.Add(time.Minute)), cooldown(now.Add(15*time.Minute), true)),
			want:    service.WeatherFetchResult{Candidates: 3, Requested: true},
			wantErr: isDefer(now.Add(15 * time.Minute)),
		},
		{
			name:    "429 retry-after between the bounds is honoured",
			input:   daily,
			setup:   chain(providerFails(http.StatusTooManyRequests, now.Add(2*time.Hour)), cooldown(now.Add(2*time.Hour), true)),
			want:    service.WeatherFetchResult{Candidates: 3, Requested: true},
			wantErr: isDefer(now.Add(2 * time.Hour)),
		},
		{
			name:    "429 retry-after above a day is capped",
			input:   daily,
			setup:   chain(providerFails(http.StatusTooManyRequests, now.Add(10000*time.Hour)), cooldown(now.Add(24*time.Hour), true)),
			want:    service.WeatherFetchResult{Candidates: 3, Requested: true},
			wantErr: isDefer(now.Add(24 * time.Hour)),
		},
		{
			name:    "401 pauses all history lookups for a day and cancels the job",
			input:   daily,
			setup:   chain(providerFails(http.StatusUnauthorized, time.Time{}), cooldown(now.Add(24*time.Hour), true)),
			want:    service.WeatherFetchResult{Candidates: 3, Requested: true},
			wantErr: isPermanent,
		},
		{
			name:    "403 pauses all history lookups for a day and cancels the job",
			input:   daily,
			setup:   chain(providerFails(http.StatusForbidden, time.Time{}), cooldown(now.Add(24*time.Hour), false)),
			want:    service.WeatherFetchResult{Candidates: 3, Requested: true},
			wantErr: isPermanent,
		},
		{
			name:  "other 4xx on an archive bucket cancels and records the attempt",
			input: bucket,
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecentArchiveAttempts(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().MissingWeatherDays(mock.Anything, mock.Anything).Return([]time.Time{wd(2026, 12, 10)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				granted(s)
				p.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{}, &service.WeatherHistoryStatusError{Status: http.StatusBadRequest}).Once()
				s.EXPECT().RecordArchiveAttempt(mock.Anything, bucketAttempt).Return(nil)
			},
			want:    service.WeatherFetchResult{Candidates: 1, Requested: true},
			wantErr: isPermanent,
		},
		{
			name:    "5xx with attempts left retries without recording",
			input:   bucket,
			attempt: &service.JobAttempt{Attempt: 1, MaxAttempts: 5},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecentArchiveAttempts(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().MissingWeatherDays(mock.Anything, mock.Anything).Return([]time.Time{wd(2026, 12, 10)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				granted(s)
				p.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{}, &service.WeatherHistoryStatusError{Status: http.StatusBadGateway}).Once()
			},
			want: service.WeatherFetchResult{Candidates: 1, Requested: true},
			wantErr: func(t *testing.T, err error) {
				t.Helper()
				require.Error(t, err)
				assert.NotErrorIs(t, err, service.ErrJobPermanent)
				assert.NotErrorAs(t, err, new(*service.WeatherDeferError))
			},
			wantEvents: []string{"candidate_dates", "requests_502"},
		},
		{
			name:    "5xx on the last attempt counts an exhausted batch and records the attempt",
			input:   bucket,
			attempt: &service.JobAttempt{Attempt: 5, MaxAttempts: 5},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, home)
				s.EXPECT().RecentArchiveAttempts(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().MissingWeatherDays(mock.Anything, mock.Anything).Return([]time.Time{wd(2026, 12, 10)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil)
				granted(s)
				p.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{}, &service.WeatherHistoryStatusError{Status: http.StatusBadGateway}).Once()
				s.EXPECT().RecordArchiveAttempt(mock.Anything, bucketAttempt).Return(nil)
			},
			want:       service.WeatherFetchResult{Candidates: 1, Requested: true},
			wantErr:    func(t *testing.T, err error) { t.Helper(); require.Error(t, err) },
			wantEvents: []string{"candidate_dates", "requests_502", "exhausted_batches"},
		},
		{
			name:  "budget deferral makes no request",
			input: daily,
			setup: func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
				dailyCandidates(s)
				s.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(service.WeatherSlot{At: now.Add(5 * time.Second), Held: true}, nil)
			},
			want:       service.WeatherFetchResult{Candidates: 3},
			wantErr:    isDefer(now.Add(5 * time.Second)),
			wantEvents: []string{"candidate_dates", "quota_deferrals"},
		},
		{
			name: "archive day still inside the lag at the returned zone is discarded",
			input: service.WeatherFetchInput{
				DailyDay: wd(2026, 12, 27), Window: service.WeatherWindow{From: wd(2026, 12, 21), Through: wd(2026, 12, 23)},
				Source: service.WeatherArchive, Selector: selector(home.Generation, 21.3, -157.8, "Honolulu"),
			},
			setup: func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
				eligible(s, service.WeatherHome{Generation: home.Generation, Name: "Kiritimati", Timezone: "Pacific/Kiritimati", Latitude: ptr(1.87), Longitude: ptr(-157.4)})
				s.EXPECT().RecentArchiveAttempts(mock.Anything, mock.Anything).Return(nil, nil)
				s.EXPECT().MissingWeatherDays(mock.Anything, mock.Anything).Return([]time.Time{wd(2026, 12, 22)}, nil)
				s.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return([]service.WeatherTripSpan{{From: wd(2026, 12, 22), Through: wd(2026, 12, 22), Name: "Honolulu", Latitude: ptr(21.3), Longitude: ptr(-157.8)}}, nil)
				granted(s)
				p.EXPECT().History(mock.Anything, mock.MatchedBy(func(r service.WeatherHistoryRequest) bool { return r.Source == service.WeatherArchive })).
					Return(service.WeatherHistoryResponse{Zone: mustZone(t, "Pacific/Honolulu"), Days: readings(wd(2026, 12, 22))}, nil).Once()
				s.EXPECT().RecordArchiveAttempt(mock.Anything, mock.Anything).Return(nil)
			},
			want: service.WeatherFetchResult{Candidates: 1, Missing: 1, Requested: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := mocks.NewMockWeatherHistoryStore(t)
			provider := mocks.NewMockWeatherHistoryProvider(t)
			tt.setup(store, provider)
			recorder := mocks.NewMockWeatherHistoryRecorder(t)
			var events []string
			recorder.EXPECT().RecordWeatherHistory(mock.Anything, mock.Anything).Run(func(_ context.Context, e service.WeatherHistoryEvent) {
				events = append(events, e.Name)
			}).Maybe()
			svc := newWeatherHistoryService(weatherServiceInput{store: store, provider: provider, recorder: recorder, now: now})
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			if tt.attempt != nil {
				ctx = service.ContextWithJobAttempt(ctx, *tt.attempt)
			}

			got, err := svc.Fetch(ctx, tt.input)

			if tt.wantErr != nil {
				tt.wantErr(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
			if tt.wantEvents != nil {
				assert.Equal(t, tt.wantEvents, events)
			}
		})
	}
}

func TestUnitWeatherHistoryService_FetchConfigErrorLogsOnce(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)
	home := service.WeatherHome{Generation: uuid.Must(uuid.NewV4()), Name: "London", Timezone: "Europe/London", Latitude: ptr(51.5), Longitude: ptr(-0.12)}
	input := service.WeatherFetchInput{
		DailyDay: wd(2026, 12, 26), Daily: true, Window: service.WeatherWindow{From: wd(2026, 12, 26), Through: wd(2026, 12, 26)},
		Source: service.WeatherPastForecast, Selector: selector(home.Generation, 51.5, -0.12, "London"),
	}
	store := mocks.NewMockWeatherHistoryStore(t)
	provider := mocks.NewMockWeatherHistoryProvider(t)
	store.EXPECT().ImportRunning(mock.Anything).Return(false, nil).Times(2)
	store.EXPECT().WeatherHome(mock.Anything).Return(home, nil).Times(2)
	store.EXPECT().RecordedWeatherDays(mock.Anything, mock.Anything).Return(nil, nil).Times(2)
	store.EXPECT().WeatherTrips(mock.Anything, mock.Anything).Return(nil, nil).Times(2)
	store.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(service.WeatherSlot{Granted: true}, nil).Times(2)
	provider.EXPECT().History(mock.Anything, mock.Anything).Return(service.WeatherHistoryResponse{}, &service.WeatherHistoryStatusError{Status: http.StatusUnauthorized}).Times(2)
	store.EXPECT().CooldownWeather(mock.Anything, now.Add(24*time.Hour)).Return(true, nil).Once()
	store.EXPECT().CooldownWeather(mock.Anything, now.Add(24*time.Hour)).Return(false, nil).Once()
	var logs bytes.Buffer
	svc := newWeatherHistoryService(weatherServiceInput{store: store, provider: provider, now: now, logs: &logs})

	_, first := svc.Fetch(t.Context(), input)
	_, second := svc.Fetch(t.Context(), input)

	require.ErrorIs(t, first, service.ErrJobPermanent)
	require.ErrorIs(t, second, service.ErrJobPermanent)
	assert.Equal(t, 1, strings.Count(logs.String(), "pausing history lookups"))
}

func TestUnitWeatherHistoryService_FetchOneRequestPerJob(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)
	home := service.WeatherHome{Generation: uuid.Must(uuid.NewV4()), Name: "London", Timezone: "Europe/London", Latitude: ptr(51.5), Longitude: ptr(-0.12)}
	window := service.WeatherWindow{From: wd(2026, 12, 7), Through: wd(2026, 12, 20)}
	trips := []service.WeatherTripSpan{{From: wd(2026, 12, 12), Through: wd(2026, 12, 13), Name: "Paris", Latitude: ptr(48.85), Longitude: ptr(2.35)}}
	homeJob := service.WeatherFetchInput{DailyDay: wd(2026, 12, 26), Window: window, Source: service.WeatherArchive, Selector: selector(home.Generation, 51.5, -0.12, "London")}
	tripJob := homeJob
	tripJob.Selector = selector(home.Generation, 48.85, 2.35, "Paris")
	missing := []time.Time{wd(2026, 12, 8), wd(2026, 12, 9), wd(2026, 12, 12), wd(2026, 12, 16)}
	store := mocks.NewMockWeatherHistoryStore(t)
	provider := mocks.NewMockWeatherHistoryProvider(t)
	store.EXPECT().ImportRunning(mock.Anything).Return(false, nil)
	store.EXPECT().WeatherHome(mock.Anything).Return(home, nil)
	store.EXPECT().RecentArchiveAttempts(mock.Anything, mock.Anything).Return(nil, nil)
	store.EXPECT().MissingWeatherDays(mock.Anything, window).Return(missing, nil)
	store.EXPECT().WeatherTrips(mock.Anything, window).Return(trips, nil)
	store.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(service.WeatherSlot{Granted: true}, nil).Once()
	store.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(service.WeatherSlot{At: now.Add(5 * time.Second), Held: true}, nil).Once()
	store.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(service.WeatherSlot{Granted: true}, nil).Once()
	provider.EXPECT().History(mock.Anything, service.WeatherHistoryRequest{Latitude: 51.5, Longitude: -0.12, From: wd(2026, 12, 8), Through: wd(2026, 12, 16), Source: service.WeatherArchive}).
		Return(service.WeatherHistoryResponse{Zone: mustZone(t, "Europe/London"), Days: map[time.Time]service.WeatherHistoryReading{
			wd(2026, 12, 8):  {TempMinC: ptr(1.0), TempMaxC: ptr(5.0), PrecipitationMM: ptr(0.0), WeatherCode: ptr(3)},
			wd(2026, 12, 9):  {TempMinC: nil, TempMaxC: ptr(5.0), PrecipitationMM: ptr(0.0), WeatherCode: ptr(3)},
			wd(2026, 12, 16): {TempMinC: ptr(1.0), TempMaxC: ptr(5.0), PrecipitationMM: ptr(0.0), WeatherCode: ptr(3)},
		}}, nil).Once()
	provider.EXPECT().History(mock.Anything, service.WeatherHistoryRequest{Latitude: 48.85, Longitude: 2.35, From: wd(2026, 12, 12), Through: wd(2026, 12, 12), Source: service.WeatherArchive}).
		Return(service.WeatherHistoryResponse{Zone: mustZone(t, "Europe/Paris"), Days: map[time.Time]service.WeatherHistoryReading{
			wd(2026, 12, 12): {TempMinC: ptr(1.0), TempMaxC: ptr(5.0), PrecipitationMM: ptr(0.0), WeatherCode: ptr(3)},
		}}, nil).Once()
	store.EXPECT().SaveWeather(mock.Anything, mock.MatchedBy(func(in service.WeatherSave) bool { return len(in.Rows) == 2 })).Return(service.WeatherSaveResult{Inserted: 2}, nil).Once()
	store.EXPECT().SaveWeather(mock.Anything, mock.MatchedBy(func(in service.WeatherSave) bool { return len(in.Rows) == 1 })).Return(service.WeatherSaveResult{Inserted: 1}, nil).Once()
	store.EXPECT().RecordArchiveAttempt(mock.Anything, mock.Anything).Return(nil).Times(2)
	svc := newWeatherHistoryService(weatherServiceInput{store: store, provider: provider, now: now})

	homeRes, homeErr := svc.Fetch(t.Context(), homeJob)
	_, deferred := svc.Fetch(t.Context(), tripJob)
	tripRes, tripErr := svc.Fetch(t.Context(), tripJob)

	require.NoError(t, homeErr, "a null day does not keep the home job running")
	assert.Equal(t, service.WeatherFetchResult{Candidates: 3, Filled: 2, Missing: 1, Requested: true}, homeRes)
	require.ErrorAs(t, deferred, new(*service.WeatherDeferError), "the trip job waits for its own slot")
	require.NoError(t, tripErr)
	assert.Equal(t, service.WeatherFetchResult{Candidates: 1, Filled: 1, Requested: true}, tripRes)
}

func TestUnitWeatherHistoryService_FetchTripBehindHome(t *testing.T) {
	t.Parallel()

	tick := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC)
	home := service.WeatherHome{Generation: uuid.Must(uuid.NewV4()), Name: "Sydney", Timezone: "Australia/Sydney", Latitude: ptr(-33.87), Longitude: ptr(151.21)}
	trips := []service.WeatherTripSpan{{From: wd(2026, 12, 26), Through: wd(2026, 12, 30), Name: "Honolulu", Latitude: ptr(21.3), Longitude: ptr(-157.8)}}
	honolulu := mustZone(t, "Pacific/Honolulu")
	sel := selector(home.Generation, 21.3, -157.8, "Honolulu")
	reading := service.WeatherHistoryReading{TempMinC: ptr(21.0), TempMaxC: ptr(27.0), PrecipitationMM: ptr(0.0), WeatherCode: ptr(1)}
	tests := []struct {
		name     string
		now      time.Time
		dailyDay time.Time
		window   service.WeatherWindow
		recorded []time.Time
		request  service.WeatherHistoryRequest
		days     map[time.Time]service.WeatherHistoryReading
		saved    []time.Time
		want     service.WeatherFetchResult
	}{
		{
			name: "daily target is not over in Honolulu yet and stays missing", now: tick.Add(time.Minute), dailyDay: wd(2026, 12, 27),
			window:  service.WeatherWindow{From: wd(2026, 12, 25), Through: wd(2026, 12, 27)},
			request: service.WeatherHistoryRequest{Latitude: 21.3, Longitude: -157.8, From: wd(2026, 12, 26), Through: wd(2026, 12, 27), Source: service.WeatherPastForecast},
			days:    map[time.Time]service.WeatherHistoryReading{wd(2026, 12, 26): reading, wd(2026, 12, 27): reading},
			saved:   []time.Time{wd(2026, 12, 26)},
			want:    service.WeatherFetchResult{Candidates: 2, Filled: 1, Missing: 1, Requested: true},
		},
		{
			name: "the next catch-up window fills it", now: tick.Add(24*time.Hour + time.Minute), dailyDay: wd(2026, 12, 28),
			window:   service.WeatherWindow{From: wd(2026, 12, 26), Through: wd(2026, 12, 28)},
			recorded: []time.Time{wd(2026, 12, 26)},
			request:  service.WeatherHistoryRequest{Latitude: 21.3, Longitude: -157.8, From: wd(2026, 12, 27), Through: wd(2026, 12, 28), Source: service.WeatherPastForecast},
			days:     map[time.Time]service.WeatherHistoryReading{wd(2026, 12, 27): reading, wd(2026, 12, 28): reading},
			saved:    []time.Time{wd(2026, 12, 27)},
			want:     service.WeatherFetchResult{Candidates: 2, Filled: 1, Missing: 1, Requested: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := mocks.NewMockWeatherHistoryStore(t)
			provider := mocks.NewMockWeatherHistoryProvider(t)
			eligible(store, home)
			store.EXPECT().RecordedWeatherDays(mock.Anything, tt.window).Return(tt.recorded, nil)
			store.EXPECT().WeatherTrips(mock.Anything, tt.window).Return(trips, nil)
			store.EXPECT().ReserveWeatherSlot(mock.Anything, mock.Anything).Return(service.WeatherSlot{Granted: true}, nil)
			provider.EXPECT().History(mock.Anything, tt.request).Return(service.WeatherHistoryResponse{Zone: honolulu, Days: tt.days}, nil).Once()
			store.EXPECT().SaveWeather(mock.Anything, mock.MatchedBy(func(in service.WeatherSave) bool {
				days := make([]time.Time, len(in.Rows))
				for i, r := range in.Rows {
					days[i] = r.Day
				}
				return assert.ObjectsAreEqual(tt.saved, days) && in.Rows[0].Timezone == "Pacific/Honolulu" && in.Rows[0].LocationBasis == service.WeatherTrip
			})).Return(service.WeatherSaveResult{Inserted: len(tt.saved)}, nil)
			svc := newWeatherHistoryService(weatherServiceInput{store: store, provider: provider, now: tt.now})

			got, err := svc.Fetch(t.Context(), service.WeatherFetchInput{DailyDay: tt.dailyDay, Daily: true, Window: tt.window, Source: service.WeatherPastForecast, Selector: sel})

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

type weatherServiceInput struct {
	store    service.WeatherHistoryStore
	provider service.WeatherHistoryProvider
	recorder service.WeatherHistoryRecorder
	config   service.WeatherHistoryConfig
	now      time.Time
	secret   string
	logs     io.Writer
}

func newWeatherHistoryService(in weatherServiceInput) *service.WeatherHistoryService {
	if in.secret == "" {
		in.secret = testWeatherSecret
	}
	if in.logs == nil {
		in.logs = io.Discard
	}
	in.config.Secret = []byte(in.secret)
	in.config.Enabled = true
	return service.NewWeatherHistoryService(service.NewWeatherHistoryServiceInput{
		Logger: slog.New(slog.NewTextHandler(in.logs, nil)), Store: in.store, Provider: in.provider, Config: in.config, Recorder: in.recorder,
		Now: func() time.Time { return in.now }, Jitter: func(time.Duration) time.Duration { return 7 * time.Second },
	})
}

const testWeatherSecret = "test-secret"

func selector(generation uuid.UUID, lat, lon float64, name string) string {
	mac := hmac.New(sha256.New, []byte(testWeatherSecret))
	_, _ = fmt.Fprintf(mac, "%s|%v|%v|%s", generation, lat, lon, name)
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

func chain(steps ...func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider)) func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
	return func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
		for _, step := range steps {
			step(s, p)
		}
	}
}

func cooldown(until time.Time, extended bool) func(s *mocks.MockWeatherHistoryStore, p *mocks.MockWeatherHistoryProvider) {
	return func(s *mocks.MockWeatherHistoryStore, _ *mocks.MockWeatherHistoryProvider) {
		s.EXPECT().CooldownWeather(mock.Anything, until).Return(extended, nil)
	}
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
