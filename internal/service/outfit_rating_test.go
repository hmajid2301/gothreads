package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitRatingReplay(t *testing.T) {
	t.Parallel()

	golden, err := os.ReadFile("testdata/outfit_rating_v0.json")
	require.NoError(t, err)

	tests := []struct {
		name       string
		result     []byte
		wantType   service.OutfitAIEventType
		wantRating *service.OutfitRatingResult
		wantInCard []string
	}{
		{
			name:     "stored JSON without a version",
			result:   golden,
			wantType: service.OutfitAIEventRateApplied,
			wantRating: &service.OutfitRatingResult{
				V: 1, Score: 7, Feedback: "Good balance of tones",
				Strengths: []string{"Navy and tan pair well"}, Improvements: []string{"Swap the trainers for loafers"},
			},
			wantInCard: []string{">7<", "Good balance of tones", "Navy and tan pair well", "Swap the trainers for loafers"},
		},
		{
			name:       "unknown fields are ignored",
			result:     []byte(`{"v":1,"score":4,"feedback":"ok","harmony":{"score":3}}`),
			wantType:   service.OutfitAIEventRateApplied,
			wantRating: &service.OutfitRatingResult{V: 1, Score: 4, Feedback: "ok"},
			wantInCard: []string{">4<", "ok"},
		},
		{name: "junk", result: []byte(`not json`), wantType: service.OutfitAIEventRateFailed},
		{name: "incompatible shape", result: []byte(`{"score":"high"}`), wantType: service.OutfitAIEventRateFailed},
		{name: "unknown version", result: []byte(`{"v":2,"score":9}`), wantType: service.OutfitAIEventRateFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			lister := mocks.NewMockItemLister(t)
			jobs := mocks.NewMockOutfitJobStore(t)
			lister.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.OutfitSuggestJobKind, int32(10)).Return(nil, nil)
			jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.OutfitRateJobKind, int32(10)).Return([]service.JobSnapshot{
				{ID: uuid.Must(uuid.NewV7()), Status: service.JobStatusCompleted, Result: tt.result, UpdatedAt: time.Now()},
			}, nil)
			svc := service.NewOutfitService(discardLogger(), nil, lister, nil, nil, jobs, nil)

			events, err := svc.ListRecentOutfitAIEvents(t.Context(), userID, 10)

			require.NoError(t, err)
			require.Len(t, events, 1)
			assert.Equal(t, tt.wantType, events[0].Type)
			assert.Equal(t, tt.wantRating, events[0].Rating)
			if tt.wantRating == nil {
				assert.Equal(t, "AI rating unavailable. Please try again.", events[0].Message)
				return
			}
			var card bytes.Buffer
			require.NoError(t, pages.OutfitAIRateAppliedEvent(*events[0].Rating).Render(t.Context(), &card))
			for _, s := range tt.wantInCard {
				assert.Contains(t, card.String(), s)
			}
		})
	}
}

func TestUnitProcessRateOutfitJobStoresVersionedResult(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	lister := mocks.NewMockItemLister(t)
	rater := mocks.NewMockOutfitRater(t)
	jobs := mocks.NewMockOutfitJobStore(t)
	lister.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{itemID}).Return([]service.Item{{ID: itemID, Name: "Tee"}}, nil)
	rater.EXPECT().RateOutfit(mock.Anything, mock.Anything).Return(ai.OutfitRating{
		Score: 8, Feedback: "Sharp", Strengths: []string{"Fit"}, Improvements: []string{"Belt"},
	}, nil)
	userID := uuid.Must(uuid.NewV7())
	jobs.EXPECT().GetJob(mock.Anything, userID, jobID).Return(service.JobSnapshot{Kind: service.OutfitRateJobKind}, nil)
	jobs.EXPECT().MarkJobProcessing(mock.Anything, jobID).Return(nil)
	var stored []byte
	jobs.EXPECT().MarkJobCompleted(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in service.MarkJobCompletedInput) error {
		stored = in.Result
		return nil
	})
	svc := service.NewOutfitService(discardLogger(), nil, lister, nil, rater, jobs, nil)

	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	err := svc.ProcessRateOutfitJob(ctx, service.ProcessRateOutfitJobInput{JobID: jobID, ItemIDs: []uuid.UUID{itemID}})

	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(stored, &got))
	assert.Equal(t, map[string]any{
		"v": float64(1), "score": float64(8), "feedback": "Sharp",
		"strengths": []any{"Fit"}, "improvements": []any{"Belt"},
	}, got)
}

func TestUnitOutfitService_SetManualRating(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name      string
		score     *int
		rows      int64
		wantWrite bool
		wantScore *int16
		wantErr   error
	}{
		{name: "zero", score: new(0), rows: 1, wantWrite: true, wantScore: new(int16(0))},
		{name: "ten", score: new(10), rows: 1, wantWrite: true, wantScore: new(int16(10))},
		{name: "clear", rows: 1, wantWrite: true},
		{name: "below range", score: new(-1), wantErr: service.ErrInvalidOutfitRating},
		{name: "above range", score: new(11), wantErr: service.ErrInvalidOutfitRating},
		{name: "missing, draft or foreign", score: new(5), rows: 0, wantWrite: true, wantScore: new(int16(5)), wantErr: service.ErrOutfitNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			if tt.wantWrite {
				store.EXPECT().SetOutfitManualRating(mock.Anything, db.SetOutfitManualRatingParams{
					Score: tt.wantScore, OutfitID: outfitID, Owner: userID,
				}).Return(tt.rows, nil)
			}
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})

			err := svc.SetManualRating(ctx, service.SetManualRatingInput{OutfitID: outfitID, Score: tt.score})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}
