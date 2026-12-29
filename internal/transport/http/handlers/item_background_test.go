package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
)

func TestUnitQueuePhotoBackground(t *testing.T) {
	t.Parallel()
	user, item, job := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	for _, tc := range []struct {
		name   string
		target string
		err    error
		status int
		body   string
	}{
		{name: "queued", target: "cover", status: http.StatusOK, body: "Removing background"},
		{name: "foreign item", target: "cover", err: service.ErrItemNotFound, status: http.StatusNotFound, body: "Photo not found"},
		{name: "bad photo ID", target: "bad", status: http.StatusBadRequest, body: "Invalid photo ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, svc := setupMockTest(t)
			if tc.target == "cover" {
				svc.EXPECT().QueuePhotoBackground(mock.Anything, service.QueuePhotoBackgroundInput{ItemID: item, ExpectedURL: "/images/items/owner/tee.jpg"}).Return(service.QueuedPhotoBackground{JobID: job, SourceURL: "/images/items/owner/tee.jpg"}, tc.err).Once()
			}
			if tc.err == nil && tc.status == http.StatusOK {
				svc.EXPECT().GetItem(mock.Anything, item).Return(service.Item{ID: item, ImageURL: "/images/items/owner/tee.jpg"}, nil).Once()
			}
			req := authedRequest(t, http.MethodPost, "/", strings.NewReader(`{"image_url":"/images/items/owner/tee.jpg"}`), user)
			req.SetPathValue("id", item.String())
			req.SetPathValue("photoID", tc.target)
			w := httptest.NewRecorder()

			h.QueuePhotoBackground(w, req)

			assert.Equal(t, tc.status, w.Code)
			assert.Contains(t, w.Body.String(), tc.body)
		})
	}
}
