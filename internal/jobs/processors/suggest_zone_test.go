package processors_test

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/jobs/processors"
	"gothreads/internal/jobs/processors/mocks"
	"gothreads/internal/service"
)

func TestUnitSuggestJobsUseThePayloadZone(t *testing.T) {
	t.Parallel()

	jobID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name     string
		timezone string
		want     string
	}{
		{name: "zone saved at enqueue", timezone: `,"timezone":"Pacific/Auckland"`, want: "Pacific/Auckland"},
		{name: "payload from before zones is UTC", want: "UTC"},
		{name: "invalid zone is UTC", timezone: `,"timezone":"Mars/Olympus"`, want: "UTC"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			payload := []byte(`{"job_id":"` + jobID.String() + `"` + tt.timezone + `}`)
			var outfitZone, tripZone string
			outfits := mocks.NewMockOutfitSuggestService(t)
			outfits.EXPECT().ProcessSuggestOutfitJob(mock.Anything, mock.Anything).
				RunAndReturn(func(ctx context.Context, _ service.ProcessSuggestOutfitJobInput) error {
					outfitZone = clock.Location(ctx).String()
					return nil
				})
			trips := mocks.NewMockTripSuggestService(t)
			trips.EXPECT().ProcessSuggestTripJob(mock.Anything, jobID).
				RunAndReturn(func(ctx context.Context, _ uuid.UUID) error {
					tripZone = clock.Location(ctx).String()
					return nil
				})

			require.NoError(t, (&processors.OutfitSuggest{Svc: outfits}).Process(t.Context(), payload))
			require.NoError(t, (&processors.TripSuggest{Svc: trips}).Process(t.Context(), payload))

			assert.Equal(t, tt.want, outfitZone)
			assert.Equal(t, tt.want, tripZone)
		})
	}
}
