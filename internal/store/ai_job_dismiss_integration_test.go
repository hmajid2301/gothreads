package store_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationDismissOutfitSuggestJob(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	jobs := store.NewItemUploadStore(db.New(pool))
	owner, other := createUser(t, pool), createUser(t, pool)
	ctx := authContext(t.Context(), owner)

	tests := []struct {
		name          string
		kind          string
		user          uuid.UUID
		wantErr       error
		wantDismissed bool
	}{
		{name: "owner cancels a running suggestion", kind: service.OutfitSuggestJobKind, user: owner, wantDismissed: true},
		{name: "another user cannot cancel it", kind: service.OutfitSuggestJobKind, user: other, wantErr: service.ErrNotFound},
		{name: "kind must match the job", kind: service.OutfitRateJobKind, user: owner, wantErr: service.ErrNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job, err := jobs.CreateJob(ctx, service.CreateJobInput{UserID: owner, Kind: service.OutfitSuggestJobKind, Status: service.JobStatusProcessing, Payload: []byte(`{}`)})
			require.NoError(t, err)

			err = jobs.DismissAIJob(ctx, service.DismissAIJobInput{ID: job.ID, UserID: tt.user, Kind: tt.kind})

			require.ErrorIs(t, err, tt.wantErr)
			var dismissed bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT payload ? 'ai_dismissed' FROM jobs WHERE id = $1`, job.ID).Scan(&dismissed))
			assert.Equal(t, tt.wantDismissed, dismissed)
		})
	}
}
