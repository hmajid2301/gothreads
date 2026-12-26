package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitTasteProfileRefresh(t *testing.T) {
	t.Parallel()

	generated := tasteNow.Add(-24 * time.Hour)
	newer, older := tasteNow.Add(-time.Hour), generated.Add(-time.Hour)
	errBoom := errors.New("boom")

	tests := []struct {
		name      string
		force     bool
		setup     func(d tasteDeps)
		want      bool
		wantErr   error
		wantErrIs string
	}{
		{
			name: "no signals skips quietly at night",
			setup: func(d tasteDeps) {
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{}, nil).Once()
			},
		},
		{
			name:  "no signals on demand says so",
			force: true,
			setup: func(d tasteDeps) {
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{}, nil).Once()
			},
			wantErr: service.ErrTasteNotEnoughSignals,
		},
		{
			name: "nothing new since the last run skips",
			setup: func(d tasteDeps) {
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 4, LatestAt: &older}, nil).Once()
				d.store.EXPECT().GetTasteProfile(mock.Anything).Return(service.TasteProfile{SignalCount: 4, GeneratedAt: &generated}, nil).Once()
			},
		},
		{
			name: "a signal recorded during the last run summarises",
			setup: func(d tasteDeps) {
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 5, LatestAt: &older}, nil).Once()
				d.store.EXPECT().GetTasteProfile(mock.Anything).Return(service.TasteProfile{SignalCount: 4, GeneratedAt: &generated}, nil).Once()
				expectSummary(d, nil)
			},
			want: true,
		},
		{
			name: "new signals summarise and save",
			setup: func(d tasteDeps) {
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 4, LatestAt: &newer}, nil).Once()
				d.store.EXPECT().GetTasteProfile(mock.Anything).Return(service.TasteProfile{SignalCount: 4, GeneratedAt: &generated}, nil).Once()
				expectSummary(d, nil)
			},
			want: true,
		},
		{
			name: "first run summarises",
			setup: func(d tasteDeps) {
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 4, LatestAt: &older}, nil).Once()
				d.store.EXPECT().GetTasteProfile(mock.Anything).Return(service.TasteProfile{}, nil).Once()
				expectSummary(d, nil)
			},
			want: true,
		},
		{
			name:  "on demand ignores the last run",
			force: true,
			setup: func(d tasteDeps) {
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 6, LatestAt: &older}, nil).Once()
				expectSummary(d, nil)
			},
			want: true,
		},
		{
			name: "signals forgotten during a nightly run save nothing",
			setup: func(d tasteDeps) {
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 3, LatestAt: &newer}, nil).Once()
				d.store.EXPECT().GetTasteProfile(mock.Anything).Return(service.TasteProfile{}, nil).Once()
				expectSummary(d, service.ErrTasteSignalsForgotten)
			},
		},
		{
			name:  "signals forgotten during an on-demand run says so",
			force: true,
			setup: func(d tasteDeps) {
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 3, LatestAt: &newer}, nil).Once()
				expectSummary(d, service.ErrTasteSignalsForgotten)
			},
			wantErr: service.ErrTasteNotEnoughSignals,
		},
		{
			name:  "signals without facts on demand says so",
			force: true,
			setup: func(d tasteDeps) {
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 1, LatestAt: &newer}, nil).Once()
				d.store.EXPECT().ListTasteSignalData(mock.Anything).Return(service.TasteSignalData{}, nil).Once()
			},
			wantErr: service.ErrTasteNotEnoughSignals,
		},
		{
			name:  "AI failure is wrapped and nothing is saved",
			force: true,
			setup: func(d tasteDeps) {
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 6, LatestAt: &newer}, nil).Once()
				d.store.EXPECT().ListTasteSignalData(mock.Anything).Return(skippedOfficeData(), nil).Once()
				d.ai.EXPECT().SummarizeTaste(mock.Anything, mock.Anything).Return(nil, errBoom).Once()
			},
			wantErrIs: "failed to refresh taste profile",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newTasteDeps(t)
			tt.setup(d)

			got, err := d.svc.Refresh(t.Context(), tt.force)

			switch {
			case tt.wantErr != nil:
				require.ErrorIs(t, err, tt.wantErr)
			case tt.wantErrIs != "":
				require.ErrorContains(t, err, tt.wantErrIs)
				require.ErrorIs(t, err, errBoom)
			default:
				require.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitTasteProfilePageRefreshState(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	generated := tasteNow.Add(-time.Hour)
	recent, stale := tasteNow.Add(-time.Minute), tasteNow.Add(-10*time.Minute)

	tests := []struct {
		name    string
		profile service.TasteProfile
		jobs    []service.JobSnapshot
		want    service.TasteRefreshState
	}{
		{name: "never refreshed", want: service.TasteRefreshState{}},
		{
			name: "running",
			jobs: []service.JobSnapshot{{Status: service.JobStatusProcessing, CreatedAt: recent}},
			want: service.TasteRefreshState{Running: true, StartedAt: recent},
		},
		{
			name: "stuck counts as failed",
			jobs: []service.JobSnapshot{{Status: service.JobStatusPending, CreatedAt: stale}},
			want: service.TasteRefreshState{Failed: "AI couldn't refresh your taste right now. Try again in a moment."},
		},
		{
			name: "failed shows its message",
			jobs: []service.JobSnapshot{{Status: service.JobStatusFailed, ErrorMessage: "Not enough to go on yet.", CreatedAt: recent, UpdatedAt: recent}},
			want: service.TasteRefreshState{Failed: "Not enough to go on yet."},
		},
		{
			name:    "a later nightly run clears an old failure",
			profile: service.TasteProfile{GeneratedAt: &generated},
			jobs:    []service.JobSnapshot{{Status: service.JobStatusFailed, ErrorMessage: "x", CreatedAt: stale.Add(-time.Hour), UpdatedAt: stale.Add(-time.Hour)}},
			want:    service.TasteRefreshState{},
		},
		{
			name: "completed",
			jobs: []service.JobSnapshot{{Status: service.JobStatusCompleted, CreatedAt: recent}},
			want: service.TasteRefreshState{},
		},
		{
			name: "a failure from before Forget is hidden",
			jobs: []service.JobSnapshot{{Status: service.JobStatusFailed, ErrorMessage: "x", Payload: []byte(`{"ai_dismissed":true}`), CreatedAt: recent, UpdatedAt: recent}},
			want: service.TasteRefreshState{},
		},
		{
			name: "a run in flight at Forget stops polling",
			jobs: []service.JobSnapshot{{Status: service.JobStatusProcessing, Payload: []byte(`{"ai_dismissed":true}`), CreatedAt: recent}},
			want: service.TasteRefreshState{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newTasteDeps(t)
			d.store.EXPECT().GetTasteProfile(mock.Anything).Return(tt.profile, nil).Once()
			d.jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.TasteProfileRefreshJobKind, int32(1)).Return(tt.jobs, nil).Once()

			page, err := d.svc.Page(t.Context(), userID)

			require.NoError(t, err)
			assert.Equal(t, tt.profile, page.Profile)
			assert.Equal(t, tt.want, page.Refresh)
		})
	}
}

func TestUnitTasteProfileEnqueueRefresh(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		setup   func(d tasteDeps)
		wantErr error
	}{
		{
			name: "enqueues an AI job",
			setup: func(d tasteDeps) {
				expectPage(d, userID, nil)
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 3}, nil).Once()
				d.dispatch.EXPECT().EnqueueTasteRefresh(mock.Anything, service.EnqueueTasteRefreshInput{
					Job: service.CreateJobInput{UserID: userID, Label: "taste", Payload: []byte("{}")},
				}).Return(service.JobSnapshot{}, nil).Once()
			},
		},
		{
			name: "a running refresh is not queued twice",
			setup: func(d tasteDeps) {
				expectPage(d, userID, []service.JobSnapshot{{Status: service.JobStatusQueued, CreatedAt: tasteNow}})
			},
		},
		{
			name: "no signals",
			setup: func(d tasteDeps) {
				expectPage(d, userID, nil)
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{}, nil).Once()
			},
			wantErr: service.ErrTasteNotEnoughSignals,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newTasteDeps(t)
			tt.setup(d)

			err := d.svc.EnqueueRefresh(t.Context(), userID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitTasteProfileProcessRefreshJob(t *testing.T) {
	t.Parallel()

	jobID := uuid.Must(uuid.NewV7())
	errBoom := errors.New("boom")

	tests := []struct {
		name    string
		setup   func(d tasteDeps)
		wantErr bool
	}{
		{
			name: "completes after saving",
			setup: func(d tasteDeps) {
				d.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil).Once()
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 3}, nil).Once()
				expectSummary(d, nil)
				d.jobs.EXPECT().MarkJobCompleted(mock.Anything, service.MarkJobCompletedInput{ID: jobID, Result: []byte("{}")}).Return(nil).Once()
			},
		},
		{
			name: "already completed is a no-op",
			setup: func(d tasteDeps) {
				d.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(service.ErrJobAlreadyCompleted).Once()
			},
		},
		{
			name: "not enough signals fails the job with a hint",
			setup: func(d tasteDeps) {
				d.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil).Once()
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{}, nil).Once()
				d.jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, "Not enough to go on yet. Swap, skip or rate a few more outfits first.").
					Return(service.JobSnapshot{}, nil).Once()
			},
		},
		{
			name: "AI failure fails the job",
			setup: func(d tasteDeps) {
				d.jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil).Once()
				d.store.EXPECT().GetTasteSignalStats(mock.Anything).Return(service.TasteSignalStats{Count: 3}, nil).Once()
				d.store.EXPECT().ListTasteSignalData(mock.Anything).Return(skippedOfficeData(), nil).Once()
				d.ai.EXPECT().SummarizeTaste(mock.Anything, mock.Anything).Return(nil, errBoom).Once()
				d.jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, "AI couldn't refresh your taste right now. Try again in a moment.").
					Return(service.JobSnapshot{}, nil).Once()
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := newTasteDeps(t)
			tt.setup(d)

			err := d.svc.ProcessRefreshJob(t.Context(), jobID)

			if tt.wantErr {
				require.ErrorIs(t, err, errBoom)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestUnitTasteProfileEdits(t *testing.T) {
	t.Parallel()

	t.Run("save normalises lines", func(t *testing.T) {
		t.Parallel()

		d := newTasteDeps(t)
		d.store.EXPECT().SaveTasteSummary(mock.Anything, "- Likes navy\n- Avoids loafers").Return(service.TasteProfile{Summary: "- Likes navy\n- Avoids loafers"}, nil).Once()

		got, err := d.svc.SaveSummary(t.Context(), "  - Likes navy  \r\n\r\n- Avoids loafers\n\n")

		require.NoError(t, err)
		assert.Equal(t, "- Likes navy\n- Avoids loafers", got.Summary)
	})

	t.Run("accept, dismiss and forget pass through", func(t *testing.T) {
		t.Parallel()

		d := newTasteDeps(t)
		d.store.EXPECT().AcceptPendingTasteSummary(mock.Anything).Return(true, nil).Once()
		d.store.EXPECT().DismissPendingTasteSummary(mock.Anything).Return(false, nil).Once()
		d.store.EXPECT().ForgetTaste(mock.Anything).Return(nil).Once()

		require.NoError(t, d.svc.AcceptPending(t.Context()))
		require.NoError(t, d.svc.DismissPending(t.Context()))
		require.NoError(t, d.svc.Forget(t.Context()))
	})
}

func TestUnitTasteSummaryText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		bullets []string
		summary string
	}{
		{name: "empty", bullets: nil, summary: ""},
		{name: "bullets", bullets: []string{"You lean navy.", " ", "You skip suits."}, summary: "- You lean navy.\n- You skip suits."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.summary, service.TasteSummary(tt.bullets))
		})
	}

	assert.Equal(t, []string{"You lean navy.", "Hand-written note", "You skip suits."}, service.TasteBullets("- You lean navy.\nHand-written note\n\n• You skip suits."))
}

var (
	tasteNow          = time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	tasteLatestSignal = tasteNow.Add(-time.Hour)
)

type tasteDeps struct {
	svc      *service.TasteProfileService
	store    *mocks.MockTasteProfileStore
	ai       *mocks.MockTasteSummarizer
	jobs     *mocks.MockTasteJobStore
	dispatch *mocks.MockTasteRefreshDispatcher
}

func newTasteDeps(t *testing.T) tasteDeps {
	t.Helper()

	d := tasteDeps{
		store:    mocks.NewMockTasteProfileStore(t),
		ai:       mocks.NewMockTasteSummarizer(t),
		jobs:     mocks.NewMockTasteJobStore(t),
		dispatch: mocks.NewMockTasteRefreshDispatcher(t),
	}
	d.svc = service.NewTasteProfileService(service.TasteProfileServiceInput{
		Store: d.store, Summarizer: d.ai, Jobs: d.jobs, Dispatcher: d.dispatch, Now: func() time.Time { return tasteNow },
	})
	return d
}

func skippedOfficeData() service.TasteSignalData {
	outfitID := uuid.Must(uuid.NewV7())
	skip := func(at time.Time) service.TasteSignalRow {
		return service.TasteSignalRow{Kind: service.TasteSkipSuggestion, OutfitID: outfitID, Weight: 1, CreatedAt: at}
	}
	return service.TasteSignalData{
		Signals: []service.TasteSignalRow{skip(tasteNow.Add(-3 * time.Hour)), skip(tasteNow.Add(-2 * time.Hour)), skip(tasteLatestSignal)},
		Outfits: map[uuid.UUID]service.TasteOutfit{outfitID: {ID: outfitID, Name: "Office Monday"}},
	}
}

func expectSummary(d tasteDeps, saveErr error) {
	d.store.EXPECT().ListTasteSignalData(mock.Anything).Return(skippedOfficeData(), nil).Once()
	d.ai.EXPECT().SummarizeTaste(mock.Anything, ai.TasteSummaryInput{Facts: []string{"Suggested outfits skipped 3 or more times: Office Monday (3 times)"}}).
		Return([]string{"You keep skipping Office Monday."}, nil).Once()
	d.store.EXPECT().SaveGeneratedTasteProfile(mock.Anything, service.SaveGeneratedTasteInput{
		Summary:     "- You keep skipping Office Monday.",
		Facts:       service.TasteFacts{SkippedOutfits: []service.TasteCount{{Label: "Office Monday", Count: 3}}},
		SignalCount: 3,
		LatestAt:    tasteLatestSignal,
	}).Return(service.TasteProfile{}, saveErr).Once()
}

func expectPage(d tasteDeps, userID uuid.UUID, jobs []service.JobSnapshot) {
	d.store.EXPECT().GetTasteProfile(mock.Anything).Return(service.TasteProfile{}, nil).Once()
	d.jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.TasteProfileRefreshJobKind, int32(1)).Return(jobs, nil).Once()
}
