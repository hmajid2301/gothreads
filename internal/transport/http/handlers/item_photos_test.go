package handlers_test

import (
	"bytes"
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

func TestUnitItemHandler_AddPhoto(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())
	reloaded := service.Item{ID: itemID, Name: "Tee", ImageURL: "/images/front.png", Photos: []service.ItemPhoto{{ID: photoID, ImageURL: "/images/back.png"}}}

	tests := []struct {
		name       string
		pathID     string
		file       []byte
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody []string
	}{
		{
			name:   "adds and re-renders gallery",
			pathID: itemID.String(),
			file:   testLargePNGBytes,
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().AddItemPhoto(mock.Anything, service.AddItemPhotoInput{UserID: userID, ItemID: itemID, ImageData: testLargePNGBytes}).Return(service.ItemPhoto{ID: photoID}, nil)
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(reloaded, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="item-gallery"`, `src="/images/back.png?w=480"`, "Photo added"},
		},
		{
			name:   "limit reached",
			pathID: itemID.String(),
			file:   testLargePNGBytes,
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().AddItemPhoto(mock.Anything, mock.Anything).Return(service.ItemPhoto{}, service.ErrItemPhotoLimit)
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantInBody: []string{"maximum number of photos"},
		},
		{
			name:   "item not found",
			pathID: itemID.String(),
			file:   testLargePNGBytes,
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().AddItemPhoto(mock.Anything, mock.Anything).Return(service.ItemPhoto{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:   "service error",
			pathID: itemID.String(),
			file:   testLargePNGBytes,
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().AddItemPhoto(mock.Anything, mock.Anything).Return(service.ItemPhoto{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to upload photo"},
		},
		{
			name:   "converts an avif saved as .jpg to jpeg",
			pathID: itemID.String(),
			file:   testAVIFBytes,
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().AddItemPhoto(mock.Anything, mock.MatchedBy(func(in service.AddItemPhotoInput) bool {
					return http.DetectContentType(in.ImageData) == "image/jpeg"
				})).Return(service.ItemPhoto{ID: photoID}, nil)
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(reloaded, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Photo added"},
		},
		{name: "not an image", pathID: itemID.String(), file: []byte("hello"), wantStatus: http.StatusBadRequest, wantInBody: []string{"Only JPG, PNG or WebP allowed"}},
		{name: "no photo", pathID: itemID.String(), wantStatus: http.StatusBadRequest},
		{name: "invalid id", pathID: "nope", file: testLargePNGBytes, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}

			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			if tt.file != nil {
				part, err := writer.CreateFormFile("image", "back.png")
				require.NoError(t, err)
				_, err = part.Write(tt.file)
				require.NoError(t, err)
			}
			require.NoError(t, writer.Close())

			req := authedRequest(t, http.MethodPost, "/items/"+tt.pathID+"/photos", &body, userID)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.AddPhoto(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitItemHandler_PhotoActions(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	photoID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		action     string
		photoID    string
		svcErr     error
		wantStatus int
		wantInBody string
	}{
		{name: "delete", action: "delete", photoID: photoID.String(), wantStatus: http.StatusOK, wantInBody: "Photo removed"},
		{name: "delete missing", action: "delete", photoID: photoID.String(), svcErr: service.ErrItemNotFound, wantStatus: http.StatusNotFound, wantInBody: "Photo not found"},
		{name: "delete error", action: "delete", photoID: photoID.String(), svcErr: assert.AnError, wantStatus: http.StatusInternalServerError},
		{name: "cover", action: "cover", photoID: photoID.String(), wantStatus: http.StatusOK, wantInBody: "Cover photo updated"},
		{name: "cover missing", action: "cover", photoID: photoID.String(), svcErr: service.ErrItemNotFound, wantStatus: http.StatusNotFound},
		{name: "cover error", action: "cover", photoID: photoID.String(), svcErr: assert.AnError, wantStatus: http.StatusInternalServerError},
		{name: "bad photo id", action: "delete", photoID: "nope", wantStatus: http.StatusBadRequest, wantInBody: "Invalid photo ID"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			valid := tt.photoID == photoID.String()
			if valid {
				switch tt.action {
				case "delete":
					svc.EXPECT().DeleteItemPhoto(mock.Anything, itemID, photoID).Return(tt.svcErr)
				case "cover":
					svc.EXPECT().SetItemPhotoAsCover(mock.Anything, itemID, photoID).Return(tt.svcErr)
				}
				if tt.svcErr == nil {
					svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Name: "Tee", ImageURL: "/images/items/owner/tee.jpg"}, nil)
				}
			}

			req := authedRequest(t, http.MethodPost, "/items/x/photos/y", nil, userID)
			req.SetPathValue("id", itemID.String())
			req.SetPathValue("photoID", tt.photoID)
			w := httptest.NewRecorder()

			if tt.action == "delete" {
				handler.DeletePhoto(w, req)
			} else {
				handler.SetPhotoAsCover(w, req)
			}

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
			if tt.wantStatus == http.StatusOK {
				assert.Contains(t, w.Body.String(), `hx-swap-oob="innerHTML:#care-photo-options"`)
				assert.Contains(t, w.Body.String(), `name="photo" value="/images/items/owner/tee.jpg"`)
			}
		})
	}
}
