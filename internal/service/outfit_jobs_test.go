package service_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitOutfitJobsFailWithFriendlyMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		run       func(ctx context.Context, svc *service.OutfitService, jobID uuid.UUID) error
		setup     func(outfitJobTestDeps)
		message   string
		cancelled bool
		rate      bool
	}{
		{
			name: "suggest",
			setup: func(d outfitJobTestDeps) {
				d.lister.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				d.suggester.EXPECT().SuggestOutfit(mock.Anything, mock.Anything).Return(ai.OutfitSuggestion{}, errors.New("openai: 500 internal server error"))
			},
			run: func(ctx context.Context, svc *service.OutfitService, jobID uuid.UUID) error {
				return svc.ProcessSuggestOutfitJob(ctx, service.ProcessSuggestOutfitJobInput{JobID: jobID})
			},
			message: "AI couldn't suggest an outfit right now. Try again in a moment.",
		},
		{
			name: "cancelled suggestion",
			setup: func(d outfitJobTestDeps) {
				d.lister.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				d.suggester.EXPECT().SuggestOutfit(mock.Anything, mock.Anything).
					Run(func(context.Context, ai.SuggestOutfitInput) { d.cancel(river.ErrJobCancelledRemotely) }).Return(ai.OutfitSuggestion{}, context.Canceled)
			},
			run: func(ctx context.Context, svc *service.OutfitService, jobID uuid.UUID) error {
				return svc.ProcessSuggestOutfitJob(ctx, service.ProcessSuggestOutfitJobInput{JobID: jobID})
			},
			cancelled: true,
		},
		{
			name: "suggest with no items",
			setup: func(d outfitJobTestDeps) {
				d.lister.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				d.suggester.EXPECT().SuggestOutfit(mock.Anything, mock.Anything).Return(ai.OutfitSuggestion{Name: "Nothing"}, nil)
			},
			run: func(ctx context.Context, svc *service.OutfitService, jobID uuid.UUID) error {
				return svc.ProcessSuggestOutfitJob(ctx, service.ProcessSuggestOutfitJobInput{JobID: jobID})
			},
			message: "AI couldn't find a good combination this time. Try again or add a tag.",
		},
		{
			name: "rate",
			rate: true,
			setup: func(d outfitJobTestDeps) {
				d.lister.EXPECT().ListItemsByID(mock.Anything, mock.Anything).Return([]service.Item{{Name: "Tee"}}, nil)
				d.rater.EXPECT().RateOutfit(mock.Anything, mock.Anything).Return(ai.OutfitRating{}, errors.New("context deadline exceeded"))
			},
			run: func(ctx context.Context, svc *service.OutfitService, jobID uuid.UUID) error {
				return svc.ProcessRateOutfitJob(ctx, service.ProcessRateOutfitJobInput{JobID: jobID, ItemIDs: []uuid.UUID{uuid.Must(uuid.NewV7())}})
			},
			message: "AI couldn't rate this outfit right now. Try again in a moment.",
		},
		{
			name: "rate cancelled",
			rate: true,
			setup: func(d outfitJobTestDeps) {
				d.lister.EXPECT().ListItemsByID(mock.Anything, mock.Anything).Return([]service.Item{{Name: "Tee"}}, nil)
				d.rater.EXPECT().RateOutfit(mock.Anything, mock.Anything).
					Run(func(context.Context, ai.RateOutfitInput) { d.cancel(river.ErrJobCancelledRemotely) }).Return(ai.OutfitRating{}, context.Canceled)
			},
			run: func(ctx context.Context, svc *service.OutfitService, jobID uuid.UUID) error {
				return svc.ProcessRateOutfitJob(ctx, service.ProcessRateOutfitJobInput{JobID: jobID, ItemIDs: []uuid.UUID{uuid.Must(uuid.NewV7())}})
			},
			cancelled: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			lister := mocks.NewMockItemLister(t)
			suggester := mocks.NewMockOutfitSuggester(t)
			rater := mocks.NewMockOutfitRater(t)
			jobs := mocks.NewMockOutfitJobStore(t)
			jobID := uuid.Must(uuid.NewV7())
			userID := uuid.Must(uuid.NewV7())
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
			ctx, cancel := context.WithCancelCause(ctx)
			defer cancel(nil)
			if tt.rate {
				jobs.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{Kind: service.OutfitRateJobKind}, nil)
			}
			tt.setup(outfitJobTestDeps{lister: lister, suggester: suggester, rater: rater, cancel: cancel})
			jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			if !tt.cancelled {
				jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, tt.message).Return(service.JobSnapshot{}, nil)
			}

			logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
			svc := service.NewOutfitService(logger, nil, lister, suggester, rater, jobs, nil)

			err := tt.run(ctx, svc, jobID)
			if tt.cancelled {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestUnitProcessSuggestOutfitJobKeep(t *testing.T) {
	t.Parallel()

	kept := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}

	tests := []struct {
		name    string
		keepIDs []uuid.UUID
		found   []service.Item
		wantErr error
	}{
		{name: "kept items with nothing new completes", keepIDs: []uuid.UUID{kept.ID}, found: []service.Item{kept}},
		{name: "every kept item missing still fails empty", keepIDs: []uuid.UUID{uuid.Must(uuid.NewV7())}, wantErr: service.ErrEmptySuggestion},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			lister := mocks.NewMockItemLister(t)
			suggester := mocks.NewMockOutfitSuggester(t)
			jobs := mocks.NewMockOutfitJobStore(t)
			jobID := uuid.Must(uuid.NewV7())
			lister.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			lister.EXPECT().ListItemsByID(mock.Anything, tt.keepIDs).Return(tt.found, nil)
			suggester.EXPECT().SuggestOutfit(mock.Anything, mock.Anything).Return(ai.OutfitSuggestion{}, nil)
			jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			if tt.wantErr != nil {
				jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, mock.Anything).Return(service.JobSnapshot{}, nil)
			} else {
				jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.MatchedBy(func(in service.MarkJobCompletedInput) bool {
					return in.ID == jobID && strings.Contains(string(in.Result), kept.ID.String())
				})).Return(nil)
			}

			logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
			svc := service.NewOutfitService(logger, nil, lister, suggester, nil, jobs, nil)

			err := svc.ProcessSuggestOutfitJob(t.Context(), service.ProcessSuggestOutfitJobInput{
				JobID:   jobID,
				Request: service.SuggestOutfitRequest{KeepItemIDs: tt.keepIDs},
			})
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

type outfitJobTestDeps struct {
	lister    *mocks.MockItemLister
	suggester *mocks.MockOutfitSuggester
	rater     *mocks.MockOutfitRater
	cancel    context.CancelCauseFunc
}
