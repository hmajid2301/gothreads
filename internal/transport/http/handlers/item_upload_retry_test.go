package handlers_test

import (
	"bytes"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitItemHandler_RetryUpload(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	queued := service.ItemUpload{ID: uuid.Must(uuid.NewV7()), Kind: service.ItemAnalyzeUploadJobKind, SourceFilename: "shirt.png", Status: service.ItemUploadStatusQueued}

	tests := []struct {
		name       string
		pathID     string
		err        error
		wantStatus int
		wantInBody string
	}{
		{name: "bad id", pathID: "nope", wantStatus: http.StatusBadRequest, wantInBody: "Invalid upload ID"},
		{name: "queues a retry", pathID: jobID.String(), wantStatus: http.StatusOK, wantInBody: `id="item-upload-queue-panel"`},
		{name: "photo no longer kept", pathID: jobID.String(), err: service.ErrUploadPhotoGone, wantStatus: http.StatusConflict, wantInBody: "Upload it again"},
		{name: "not retryable", pathID: jobID.String(), err: service.ErrUploadNotRetryable, wantStatus: http.StatusConflict, wantInBody: "can&#39;t be retried"},
		{name: "not found", pathID: jobID.String(), err: service.ErrNotFound, wantStatus: http.StatusNotFound, wantInBody: "Upload not found"},
		{name: "unexpected error", pathID: jobID.String(), err: errors.New("db down"), wantStatus: http.StatusInternalServerError, wantInBody: "Couldn&#39;t retry"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.pathID == jobID.String() {
				svc.EXPECT().RetryUpload(mock.Anything, service.RetryUploadInput{UserID: userID, JobID: jobID}).Return(queued, tt.err)
			}
			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/items/uploads/%s/retry", tt.pathID), nil, userID)
			req.SetPathValue("jobID", tt.pathID)
			w := httptest.NewRecorder()

			handler.RetryUpload(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
		})
	}
}

func TestUnitItemHandler_ReuploadPhoto(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	photo := testLargePNGBytes

	tests := []struct {
		name       string
		files      int
		setup      func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
	}{
		{name: "no photo", wantStatus: http.StatusBadRequest, wantInBody: "No image provided"},
		{name: "two photos", files: 2, wantStatus: http.StatusBadRequest, wantInBody: "Choose one photo"},
		{
			name:  "queues the new photo",
			files: 1,
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().ReuploadPhoto(mock.Anything, service.ReuploadPhotoInput{
					UserID: userID, JobID: jobID, File: service.UploadFileInput{Filename: "photo.png", ImageData: photo},
				}).Return(service.ItemUpload{ID: uuid.Must(uuid.NewV7()), Kind: service.ItemAnalyzeUploadJobKind, Status: service.ItemUploadStatusQueued}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: `id="item-upload-queue-panel"`,
		},
		{
			name:  "upload already replaced",
			files: 1,
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().ReuploadPhoto(mock.Anything, mock.Anything).Return(service.ItemUpload{}, service.ErrUploadNotRetryable)
			},
			wantStatus: http.StatusConflict,
			wantInBody: "can&#39;t be retried",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.setup != nil {
				tt.setup(svc)
			}
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			for range tt.files {
				part, err := writer.CreateFormFile("image", "photo.png")
				require.NoError(t, err)
				_, err = part.Write(photo)
				require.NoError(t, err)
			}
			require.NoError(t, writer.Close())
			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/items/uploads/%s/photo", jobID), &body, userID)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			req.SetPathValue("jobID", jobID.String())
			w := httptest.NewRecorder()

			handler.ReuploadPhoto(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
		})
	}
}
