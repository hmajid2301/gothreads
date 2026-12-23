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

func TestUnitItemHandler_ReplaceImage(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		files      [][]byte
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody []string
	}{
		{
			name:   "replaces the photo",
			pathID: itemID.String(),
			files:  [][]byte{testLargePNGBytes},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().ReplaceItemImage(mock.Anything, userID, itemID, testLargePNGBytes).
					Return(service.Item{ID: itemID, Name: "Shirt", ImageURL: "/images/items/new.png"}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="item-photo" hx-swap-oob="true"`, `src="/images/items/new.png"`, "Photo replaced"},
		},
		{
			name:   "item not found",
			pathID: itemID.String(),
			files:  [][]byte{testLargePNGBytes},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().ReplaceItemImage(mock.Anything, userID, itemID, mock.Anything).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Item not found"},
		},
		{
			name:   "service error",
			pathID: itemID.String(),
			files:  [][]byte{testLargePNGBytes},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().ReplaceItemImage(mock.Anything, userID, itemID, mock.Anything).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to replace photo"},
		},
		{
			name:   "replaces with a webp photo",
			pathID: itemID.String(),
			files:  [][]byte{testWebPBytes},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().ReplaceItemImage(mock.Anything, userID, itemID, testWebPBytes).
					Return(service.Item{ID: itemID, Name: "Shirt", ImageURL: "/images/items/new.png"}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Photo replaced"},
		},
		{
			name:   "replaces with a photo smaller than 512 bytes",
			pathID: itemID.String(),
			files:  [][]byte{testPNGBytes},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().ReplaceItemImage(mock.Anything, userID, itemID, testPNGBytes).
					Return(service.Item{ID: itemID, Name: "Shirt", ImageURL: "/images/items/new.png"}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Photo replaced"},
		},
		{
			name:   "converts an avif saved as .jpg to jpeg",
			pathID: itemID.String(),
			files:  [][]byte{testAVIFBytes},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().ReplaceItemImage(mock.Anything, userID, itemID, mock.MatchedBy(func(data []byte) bool {
					return http.DetectContentType(data) == "image/jpeg"
				})).Return(service.Item{ID: itemID, Name: "Chinos", ImageURL: "/images/items/new.jpg"}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Photo replaced"},
		},
		{name: "short non-image", pathID: itemID.String(), files: [][]byte{[]byte("hello")}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Only JPG, PNG or WebP allowed"}},
		{name: "two photos", pathID: itemID.String(), files: [][]byte{testLargePNGBytes, testLargePNGBytes}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Choose one photo"}},
		{name: "no photo", pathID: itemID.String(), wantStatus: http.StatusBadRequest, wantInBody: []string{"No image provided"}},
		{name: "not an image", pathID: itemID.String(), files: [][]byte{bytes.Repeat([]byte("text "), 200)}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Only JPG, PNG or WebP allowed"}},
		{name: "invalid id", pathID: "nope", files: [][]byte{testLargePNGBytes}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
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
			for _, f := range tt.files {
				part, err := writer.CreateFormFile("image", "photo.png")
				require.NoError(t, err)
				_, err = part.Write(f)
				require.NoError(t, err)
			}
			require.NoError(t, writer.Close())

			req := authedRequest(t, http.MethodPut, "/items/"+tt.pathID+"/image", &body, userID)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.ReplaceImage(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}
