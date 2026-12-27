package processors_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/jobs/processors"
	"gothreads/internal/jobs/processors/mocks"
	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

func TestUnitWeatherHistorySweep_Process(t *testing.T) {
	t.Parallel()

	tick := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC)
	first, second := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		payload string
		enabled bool
		setup   func(users *mocks.MockWeatherUserPager, queue *mocks.MockUserJobEnqueuer)
	}{
		{name: "disabled pauses dispatch", enabled: false, setup: func(*mocks.MockWeatherUserPager, *mocks.MockUserJobEnqueuer) {}},
		{
			name:    "periodic run takes the tick from job creation and pages on",
			enabled: true,
			setup: func(users *mocks.MockWeatherUserPager, queue *mocks.MockUserJobEnqueuer) {
				users.EXPECT().ActiveUsersAfter(mock.Anything, uuid.Nil).Return([]uuid.UUID{first, second}, nil)
				for _, id := range []uuid.UUID{first, second} {
					queue.EXPECT().Enqueue(mock.Anything, enqueued(t, storequeue.EnqueueInput{
						Kind: service.WeatherHistoryUserJobKind, UserID: id.String(), Payload: weatherUserPayload(tick, time.Time{}),
						DedupKey: fmt.Sprintf("weather_history_user:%s:%d", id, tick.Unix()),
						Options:  storequeue.EnqueueOptions{Queue: "weather_history", Priority: 2, MaxAttempts: 5, UniquePeriod: 48 * time.Hour},
					})).Return(storequeue.EnqueueResult{}, nil)
				}
				queue.EXPECT().Enqueue(mock.Anything, mock.MatchedBy(func(in storequeue.EnqueueInput) bool {
					return in.Kind == service.WeatherHistorySweepJobKind && in.DedupKey == fmt.Sprintf("weather_history_sweep:%d:%s", tick.Unix(), second) &&
						in.Options.MaxAttempts == 5
				})).Return(storequeue.EnqueueResult{}, nil)
			},
		},
		{
			name:    "continuation page keeps the frozen tick and stops when empty",
			payload: fmt.Sprintf(`{"tick":%q,"after":%q}`, tick.Format(time.RFC3339), second),
			enabled: true,
			setup: func(users *mocks.MockWeatherUserPager, _ *mocks.MockUserJobEnqueuer) {
				users.EXPECT().ActiveUsersAfter(mock.Anything, second).Return(nil, nil)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc := mocks.NewMockWeatherHistoryPlanner(t)
			svc.EXPECT().Enabled().Return(tt.enabled)
			users := mocks.NewMockWeatherUserPager(t)
			queue := mocks.NewMockUserJobEnqueuer(t)
			tt.setup(users, queue)
			p := &processors.WeatherHistorySweep{Svc: svc, Users: users, Queue: queue, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
			ctx := service.ContextWithJobAttempt(t.Context(), service.JobAttempt{Attempt: 3, CreatedAt: tick.Add(17 * time.Second)})

			err := p.Process(ctx, json.RawMessage(tt.payload))

			require.NoError(t, err)
		})
	}
}

func TestUnitWeatherHistoryUser_Process(t *testing.T) {
	t.Parallel()

	tick := time.Date(2026, 12, 27, 14, 30, 0, 0, time.UTC)
	userID := uuid.Must(uuid.NewV7())
	daily := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	bucket := time.Date(2025, 2, 17, 0, 0, 0, 0, time.UTC)
	home := service.WeatherGroup{Daily: true, From: daily.AddDate(0, 0, -2), Through: daily, Source: service.WeatherPastForecast, Selector: "home"}
	trip := service.WeatherGroup{Daily: true, From: daily.AddDate(0, 0, -2), Through: daily, Source: service.WeatherPastForecast, Selector: "trip"}
	archive := service.WeatherGroup{BucketStart: bucket, From: bucket, Through: bucket.AddDate(0, 0, 13), Source: service.WeatherArchive, Selector: "abc"}
	next := time.Date(2025, 3, 3, 0, 0, 0, 0, time.UTC)
	fetchOptions := func(priority int) storequeue.EnqueueOptions {
		return storequeue.EnqueueOptions{Queue: "weather_history", Priority: priority, MaxAttempts: 5, UniquePeriod: 24 * time.Hour, UniqueStates: uniqueStates()}
	}

	tests := []struct {
		name    string
		plan    service.WeatherPlan
		planErr error
		setup   func(queue *mocks.MockUserJobEnqueuer)
		check   func(t *testing.T, err error)
	}{
		{name: "skipped user enqueues nothing", plan: service.WeatherPlan{Skipped: true}, setup: func(*mocks.MockUserJobEnqueuer) {}},
		{
			name: "one fetch job per daily location group, archive group and continuation",
			plan: service.WeatherPlan{DailyDay: daily, Groups: []service.WeatherGroup{home, trip, archive}, Next: next},
			setup: func(queue *mocks.MockUserJobEnqueuer) {
				for _, g := range []service.WeatherGroup{home, trip} {
					queue.EXPECT().Enqueue(mock.Anything, enqueued(t, storequeue.EnqueueInput{
						Kind: service.WeatherHistoryFetchJobKind, UserID: userID.String(),
						Payload: map[string]any{
							"daily_day": daily, "daily": true, "from": daily.AddDate(0, 0, -2), "through": daily,
							"source": "open_meteo_past_forecast", "selector": g.Selector,
						},
						DedupKey: fmt.Sprintf("weather_history_fetch:%s:daily:2026-12-26:open_meteo_past_forecast:%s", userID, g.Selector),
						Options:  fetchOptions(1),
					})).Return(storequeue.EnqueueResult{}, nil)
				}
				queue.EXPECT().Enqueue(mock.Anything, enqueued(t, storequeue.EnqueueInput{
					Kind: service.WeatherHistoryFetchJobKind, UserID: userID.String(),
					Payload: map[string]any{
						"daily_day": daily, "from": archive.From, "through": archive.Through, "source": "open_meteo_archive", "selector": "abc",
					},
					DedupKey: fmt.Sprintf("weather_history_fetch:%s:open_meteo_archive:2025-02-17:2025-03-02:abc", userID),
					Options:  fetchOptions(3),
				})).Return(storequeue.EnqueueResult{}, nil)
				queue.EXPECT().Enqueue(mock.Anything, enqueued(t, storequeue.EnqueueInput{
					Kind: service.WeatherHistoryUserJobKind, UserID: userID.String(), Payload: weatherUserPayload(tick, next),
					DedupKey: fmt.Sprintf("weather_history_user:%s:%d:2025-03-03", userID, tick.Unix()),
					Options:  storequeue.EnqueueOptions{Queue: "weather_history", Priority: 2, MaxAttempts: 5, UniquePeriod: 48 * time.Hour},
				})).Return(storequeue.EnqueueResult{}, nil)
			},
		},
		{
			name:    "budget deferral snoozes",
			planErr: &service.WeatherDeferError{Until: tick.Add(time.Hour)},
			setup:   func(*mocks.MockUserJobEnqueuer) {},
			check: func(t *testing.T, err error) {
				t.Helper()
				var snooze *rivertype.JobSnoozeError
				require.ErrorAs(t, err, &snooze)
				assert.Equal(t, time.Hour, snooze.Duration)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc := mocks.NewMockWeatherHistoryPlanner(t)
			svc.EXPECT().Enabled().Return(true)
			svc.EXPECT().Plan(mock.Anything, service.WeatherPlanInput{Tick: tick}).Return(tt.plan, tt.planErr)
			queue := mocks.NewMockUserJobEnqueuer(t)
			tt.setup(queue)
			p := &processors.WeatherHistoryUser{Svc: svc, Queue: queue, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return tick }}
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})

			err := p.Process(ctx, json.RawMessage(fmt.Sprintf(`{"tick":%q}`, tick.Format(time.RFC3339))))

			if tt.check != nil {
				tt.check(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitWeatherHistoryFetch_Process(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.UTC)
	tests := []struct {
		name  string
		err   error
		check func(t *testing.T, err error)
	}{
		{name: "success", check: func(t *testing.T, err error) { t.Helper(); require.NoError(t, err) }},
		{name: "deferral snoozes until the assigned slot", err: &service.WeatherDeferError{Until: now.Add(35 * time.Second)}, check: func(t *testing.T, err error) {
			t.Helper()
			var snooze *rivertype.JobSnoozeError
			require.ErrorAs(t, err, &snooze)
			assert.Equal(t, 35*time.Second, snooze.Duration)
		}},
		{name: "a slot in the past snoozes briefly", err: &service.WeatherDeferError{Until: now.Add(-time.Minute)}, check: func(t *testing.T, err error) {
			t.Helper()
			var snooze *rivertype.JobSnoozeError
			require.ErrorAs(t, err, &snooze)
			assert.Equal(t, time.Second, snooze.Duration)
		}},
		{name: "contract error is cancelled", err: fmt.Errorf("%w: status 400", service.ErrJobPermanent), check: func(t *testing.T, err error) {
			t.Helper()
			var cancel *rivertype.JobCancelError
			require.ErrorAs(t, err, &cancel)
		}},
		{name: "transient error retries", err: errors.New("timeout"), check: func(t *testing.T, err error) {
			t.Helper()
			require.EqualError(t, err, "timeout")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			from := time.Date(2025, 2, 17, 0, 0, 0, 0, time.UTC)
			svc := mocks.NewMockWeatherHistoryPlanner(t)
			svc.EXPECT().Enabled().Return(true)
			svc.EXPECT().Fetch(mock.Anything, service.WeatherFetchInput{
				DailyDay: time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC), Window: service.WeatherWindow{From: from, Through: from.AddDate(0, 0, 13)},
				Source: service.WeatherArchive, Selector: "abc",
			}).Return(service.WeatherFetchResult{Candidates: 1}, tt.err)
			p := &processors.WeatherHistoryFetch{Svc: svc, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }}

			err := p.Process(t.Context(), json.RawMessage(`{"daily_day":"2026-12-26T00:00:00Z","from":"2025-02-17T00:00:00Z","through":"2025-03-02T00:00:00Z","source":"open_meteo_archive","selector":"abc"}`))

			tt.check(t, err)
		})
	}

	svc := mocks.NewMockWeatherHistoryPlanner(t)
	svc.EXPECT().Enabled().Return(false)
	require.NoError(t, (&processors.WeatherHistoryFetch{Svc: svc}).Process(t.Context(), nil))
}

func weatherUserPayload(tick, from time.Time) map[string]any {
	payload := map[string]any{"tick": tick}
	if !from.IsZero() {
		payload["from"] = from
	}
	return payload
}

func enqueued(t *testing.T, want storequeue.EnqueueInput) any {
	t.Helper()
	wantPayload := normalisedJSON(t, want.Payload)
	return mock.MatchedBy(func(got storequeue.EnqueueInput) bool {
		gotPayload := normalisedJSON(t, got.Payload)
		got.Payload, want.Payload = nil, nil
		return assert.ObjectsAreEqual(want, got) && assert.ObjectsAreEqual(wantPayload, gotPayload)
	})
}

func normalisedJSON(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	var out any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func uniqueStates() []rivertype.JobState {
	return []rivertype.JobState{
		rivertype.JobStateAvailable, rivertype.JobStateCancelled, rivertype.JobStateCompleted, rivertype.JobStateDiscarded,
		rivertype.JobStatePending, rivertype.JobStateRetryable, rivertype.JobStateRunning, rivertype.JobStateScheduled,
	}
}
