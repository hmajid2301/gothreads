package service_test

import (
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitOutfitJobsFailWithFriendlyMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		run     func(t *testing.T, svc *service.OutfitService, jobID uuid.UUID) error
		setup   func(lister *mocks.MockItemLister, suggester *mocks.MockOutfitSuggester, rater *mocks.MockOutfitRater)
		message string
	}{
		{
			name: "suggest",
			setup: func(lister *mocks.MockItemLister, suggester *mocks.MockOutfitSuggester, _ *mocks.MockOutfitRater) {
				lister.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				suggester.EXPECT().SuggestOutfit(mock.Anything, mock.Anything).Return(ai.OutfitSuggestion{}, errors.New("openai: 500 internal server error"))
			},
			run: func(t *testing.T, svc *service.OutfitService, jobID uuid.UUID) error {
				return svc.ProcessSuggestOutfitJob(t.Context(), service.ProcessSuggestOutfitJobInput{JobID: jobID})
			},
			message: "AI couldn't suggest an outfit right now. Try again in a moment.",
		},
		{
			name: "suggest with no items",
			setup: func(lister *mocks.MockItemLister, suggester *mocks.MockOutfitSuggester, _ *mocks.MockOutfitRater) {
				lister.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				suggester.EXPECT().SuggestOutfit(mock.Anything, mock.Anything).Return(ai.OutfitSuggestion{Name: "Nothing"}, nil)
			},
			run: func(t *testing.T, svc *service.OutfitService, jobID uuid.UUID) error {
				return svc.ProcessSuggestOutfitJob(t.Context(), service.ProcessSuggestOutfitJobInput{JobID: jobID})
			},
			message: "AI couldn't find a good combination this time. Try again or add a tag.",
		},
		{
			name: "rate",
			setup: func(lister *mocks.MockItemLister, _ *mocks.MockOutfitSuggester, rater *mocks.MockOutfitRater) {
				lister.EXPECT().ListItemsByID(mock.Anything, mock.Anything).Return([]service.Item{{Name: "Tee"}}, nil)
				rater.EXPECT().RateOutfit(mock.Anything, mock.Anything).Return(ai.OutfitRating{}, errors.New("context deadline exceeded"))
			},
			run: func(t *testing.T, svc *service.OutfitService, jobID uuid.UUID) error {
				return svc.ProcessRateOutfitJob(t.Context(), service.ProcessRateOutfitJobInput{JobID: jobID, ItemIDs: []uuid.UUID{uuid.Must(uuid.NewV7())}})
			},
			message: "AI couldn't rate this outfit right now. Try again in a moment.",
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
			tt.setup(lister, suggester, rater)
			jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
			jobs.EXPECT().MarkJobFailed(mock.Anything, jobID, tt.message).Return(service.JobSnapshot{}, nil)

			logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelError}))
			svc := service.NewOutfitService(logger, mocks.NewMockOutfitStore(t), lister, suggester, rater, jobs, nil)

			require.Error(t, tt.run(t, svc, jobID))
		})
	}
}
