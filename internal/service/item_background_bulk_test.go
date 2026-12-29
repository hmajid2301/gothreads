package service_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestUnitQueueBulkPhotoBackgrounds(t *testing.T) {
	t.Parallel()
	const url = "/images/items/owner/cardigan.jpg"
	owner := uuid.Must(uuid.NewV7())
	tests := []struct {
		name                    string
		rows                    []db.Item
		wantQueued, wantSkipped int
	}{
		{name: "queues only eligible covers", rows: []db.Item{
			{UserID: owner, ImageUrl: new(url)},
			{UserID: owner},
			{UserID: owner, ImageUrl: new(url), ImageLuminance: new(float32)},
			{UserID: uuid.Must(uuid.NewV7()), ImageUrl: new(url)},
			{UserID: owner, ImageUrl: new(url)},
			{},
		}, wantQueued: 2, wantSkipped: 4},
		{name: "all skipped", rows: []db.Item{{UserID: owner}, {UserID: owner, ImageUrl: new(url), ImageLuminance: new(float32)}}, wantSkipped: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, store, uploads, _, _, _, jobs := newTestItemService(t)
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
			var ids []uuid.UUID
			var batchIDs []string
			for _, row := range tt.rows {
				row.ID = uuid.Must(uuid.NewV7())
				ids = append(ids, row.ID, row.ID)
				if row.UserID == uuid.Nil {
					store.EXPECT().GetItem(mock.Anything, row.ID).Return(db.GetItemRow{}, pgx.ErrNoRows).Once()
					continue
				}
				expectItemWithPhotos(store.MockItemQueries, row, nil)
				if row.UserID == owner && row.ImageUrl != nil && row.ImageLuminance == nil {
					expectPendingPhotoJobs(uploads, owner, row.ID, 0)
					jobs.EXPECT().EnqueueItemPhoto(mock.Anything, mock.MatchedBy(func(in service.EnqueueItemPhotoInput) bool {
						return in.ItemID == row.ID && in.ExistingPhotoURL == url && in.LowPriority && !in.KeepBackground
					})).RunAndReturn(func(_ context.Context, in service.EnqueueItemPhotoInput) (service.JobSnapshot, error) {
						var state map[string]string
						require.NoError(t, json.Unmarshal(in.Job.Payload, &state))
						batchIDs = append(batchIDs, state["background_batch_id"])
						return service.JobSnapshot{ID: uuid.Must(uuid.NewV7())}, nil
					}).Once()
				}
			}

			if tt.wantQueued > 0 {
				store.EXPECT().SealPhotoBackgroundBatch(mock.Anything, mock.MatchedBy(func(in db.SealPhotoBackgroundBatchParams) bool {
					return in.UserID == owner && len(batchIDs) == tt.wantQueued && in.BatchID == batchIDs[0]
				})).Return(nil).Once()
			}
			got, err := svc.QueueBulkPhotoBackgrounds(ctx, ids)

			require.NoError(t, err)
			assert.Equal(t, tt.wantQueued, got.Queued)
			assert.Equal(t, tt.wantSkipped, got.Skipped)
			require.Len(t, batchIDs, tt.wantQueued)
			for _, batch := range batchIDs {
				assert.Equal(t, got.BatchID.String(), batch)
			}
		})
	}
}
