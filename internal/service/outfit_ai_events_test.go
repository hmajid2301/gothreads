package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitListRecentOutfitAIEventsSkipsCancelledSuggestions(t *testing.T) {
	t.Parallel()

	updated := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		job      service.JobSnapshot
		wantType service.OutfitAIEventType
	}{
		{
			name:     "finished suggestion is sent",
			job:      service.JobSnapshot{Status: service.JobStatusCompleted, Payload: []byte(`{}`), Result: []byte(`{"name":"Easy"}`)},
			wantType: service.OutfitAIEventSuggestApplied,
		},
		{
			name: "cancelled suggestion that finished late is dropped",
			job:  service.JobSnapshot{Status: service.JobStatusCompleted, Payload: []byte(`{"ai_dismissed":true}`), Result: []byte(`{"name":"Easy"}`)},
		},
		{
			name: "cancelled suggestion that failed late is dropped",
			job:  service.JobSnapshot{Status: service.JobStatusFailed, Payload: []byte(`{"ai_dismissed":true}`), ErrorMessage: "AI is busy"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userID := uuid.Must(uuid.NewV7())
			tt.job.ID, tt.job.UpdatedAt = uuid.Must(uuid.NewV7()), updated
			lister := mocks.NewMockItemLister(t)
			jobs := mocks.NewMockOutfitJobStore(t)
			lister.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.OutfitSuggestJobKind, int32(10)).Return([]service.JobSnapshot{tt.job}, nil)
			jobs.EXPECT().ListRecentJobsByKind(mock.Anything, userID, service.OutfitRateJobKind, int32(10)).Return(nil, nil)
			svc := service.NewOutfitService(discardLogger(), nil, lister, nil, nil, jobs, nil)

			events, err := svc.ListRecentOutfitAIEvents(t.Context(), userID, 10)

			require.NoError(t, err)
			if tt.wantType == "" {
				assert.Empty(t, events)
				return
			}
			require.Len(t, events, 1)
			assert.Equal(t, tt.wantType, events[0].Type)
			assert.Equal(t, tt.job.ID, events[0].ID)
		})
	}
}
