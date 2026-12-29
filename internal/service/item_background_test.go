package service_test

import (
	"encoding/json"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestUnitQueuePhotoBackground(t *testing.T) {
	t.Parallel()
	owner, itemID, photoID, jobID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	const cover = "/images/items/owner/cover.jpg"
	const detail = "/images/items/owner/detail.jpg"
	for _, tc := range []struct {
		name      string
		owner     uuid.UUID
		photo     uuid.UUID
		luminance *float32
		source    string
		expected  string
		wantErr   error
	}{
		{name: "cover", owner: owner, source: cover},
		{name: "detail", owner: owner, photo: photoID, source: detail},
		{name: "already a cutout", owner: owner, luminance: new(float32), wantErr: service.ErrPhotoBackgroundUnavailable},
		{name: "not the owner", owner: uuid.Must(uuid.NewV7()), wantErr: service.ErrItemNotFound},
		{name: "missing photo", owner: owner, photo: uuid.Must(uuid.NewV7()), wantErr: service.ErrItemNotFound},
		{name: "stale gallery must not queue a different image", owner: owner, expected: detail, wantErr: service.ErrItemNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			svc, store, uploads, _, _, _, jobs := newTestItemService(t)
			expectItemWithPhotos(store.MockItemQueries, db.Item{ID: itemID, UserID: owner, Name: "Oxford shirt", ImageUrl: new(cover), ImageLuminance: tc.luminance}, []db.ListItemPhotosRow{{ID: photoID, ImageUrl: detail}})
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: tc.owner, IsAuthenticated: true})
			if tc.wantErr == nil {
				expectPendingPhotoJobs(uploads, owner, itemID, 0)
				jobs.EXPECT().EnqueueItemPhoto(mock.Anything, mock.MatchedBy(func(in service.EnqueueItemPhotoInput) bool {
					var payload map[string]any
					require.NoError(t, json.Unmarshal(in.Job.Payload, &payload))
					return in.Job.UserID == owner && in.ItemID == itemID && !in.KeepBackground && !in.AdoptSource && in.ExistingPhotoURL == tc.source && payload["existing_photo_url"] == tc.source
				})).Return(service.JobSnapshot{ID: jobID}, nil).Once()
			}

			got, err := svc.QueuePhotoBackground(ctx, service.QueuePhotoBackgroundInput{ItemID: itemID, PhotoID: tc.photo, ExpectedURL: tc.expected})

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, jobID, got.JobID)
			assert.Equal(t, tc.source, got.SourceURL)
		})
	}
}
