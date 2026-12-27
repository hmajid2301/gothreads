package handlers_test

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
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
	item := service.Item{ID: itemID, Name: "Navy Oxford Shirt", ImageURL: "/images/front.png", Photos: []service.ItemPhoto{{ID: uuid.Must(uuid.NewV7()), ImageURL: "/images/back.png"}}}
	full := item
	full.Photos = make([]service.ItemPhoto, service.MaxItemPhotos-1)
	queued := service.ItemUpload{ID: uuid.Must(uuid.NewV7()), Kind: service.ItemPhotoJobKind, Status: service.ItemUploadStatusQueued, SourceFilename: "back.png", Photo: &service.ItemUploadPhoto{ItemID: itemID, ItemName: item.Name}}
	png := photoFile{name: "back.png", data: testLargePNGBytes}

	tests := []struct {
		name           string
		pathID         string
		files          []photoFile
		keepBackground string
		setupMock      func(*mocks.MockItemService)
		wantStatus     int
		wantInBody     []string
		wantNotInBody  []string
	}{
		{
			name:   "queues one job per photo and shows them in the dock",
			pathID: itemID.String(),
			files:  []photoFile{png, {name: "detail.png", data: testLargePNGBytes}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(0, nil)
				svc.EXPECT().AddItemPhoto(mock.Anything, service.AddItemPhotoInput{UserID: userID, ItemID: itemID, Filename: "back.png", ImageData: testLargePNGBytes}).Return(queued, nil).Once()
				svc.EXPECT().AddItemPhoto(mock.Anything, service.AddItemPhotoInput{UserID: userID, ItemID: itemID, Filename: "detail.png", ImageData: testLargePNGBytes}).Return(queued, nil).Once()
				svc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return([]service.ItemUpload{queued}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`id="item-gallery"`, fmt.Sprintf(`hx-get="/items/%s/photos?have=2"`, itemID), `hx-trigger="every 2s"`,
				`id="item-upload-queue-panel"`, `hx-swap-oob="outerHTML"`,
			},
			wantNotInBody: []string{"Adding 2 photos", `id="add-photos"`},
		},
		{
			name:           "keep background is sent with every photo",
			pathID:         itemID.String(),
			files:          []photoFile{png},
			keepBackground: "1",
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(0, nil)
				svc.EXPECT().AddItemPhoto(mock.Anything, service.AddItemPhotoInput{UserID: userID, ItemID: itemID, Filename: "back.png", ImageData: testLargePNGBytes, KeepBackground: true}).Return(queued, nil)
				svc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return([]service.ItemUpload{queued}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="item-upload-queue-panel"`},
		},
		{
			name:   "too many photos for the room left",
			pathID: itemID.String(),
			files:  []photoFile{png, png},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(full, nil)
				svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(0, nil)
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantInBody: []string{"You can add 1 more photo"},
		},
		{
			name:   "photos still processing shrink the room left",
			pathID: itemID.String(),
			files:  []photoFile{png, png, png},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(service.MaxItemPhotos-3, nil)
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantInBody: []string{"You can add 2 more photos"},
		},
		{
			name:   "limit reached while queueing",
			pathID: itemID.String(),
			files:  []photoFile{png},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(0, nil)
				svc.EXPECT().AddItemPhoto(mock.Anything, mock.Anything).Return(service.ItemUpload{}, service.ErrItemPhotoLimit)
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantInBody: []string{"maximum number of photos"},
		},
		{
			name:   "item not found",
			pathID: itemID.String(),
			files:  []photoFile{png},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:   "a failed photo still shows the ones that were queued",
			pathID: itemID.String(),
			files:  []photoFile{png, {name: "detail.png", data: testLargePNGBytes}, {name: "label.png", data: testLargePNGBytes}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(0, nil)
				svc.EXPECT().AddItemPhoto(mock.Anything, mock.MatchedBy(func(in service.AddItemPhotoInput) bool { return in.Filename != "detail.png" })).Return(queued, nil).Twice()
				svc.EXPECT().AddItemPhoto(mock.Anything, mock.MatchedBy(func(in service.AddItemPhotoInput) bool { return in.Filename == "detail.png" })).Return(service.ItemUpload{}, assert.AnError).Once()
				svc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return([]service.ItemUpload{queued}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`hx-trigger="every 2s"`, `id="item-upload-queue-panel"`, "Added 2 of 3 photos; 1 couldn&#39;t be added"},
		},
		{
			name:   "a failed upload list leaves the dock alone",
			pathID: itemID.String(),
			files:  []photoFile{png},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(0, nil)
				svc.EXPECT().AddItemPhoto(mock.Anything, mock.Anything).Return(queued, nil)
				svc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return(nil, assert.AnError)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{`hx-trigger="every 2s"`, "Adding 1 photo"},
			wantNotInBody: []string{`id="item-upload-queue-panel"`},
		},
		{
			name:   "service error",
			pathID: itemID.String(),
			files:  []photoFile{png},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(0, nil)
				svc.EXPECT().AddItemPhoto(mock.Anything, mock.Anything).Return(service.ItemUpload{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to upload photo"},
		},
		{
			name:   "converts an avif saved as .jpg to jpeg",
			pathID: itemID.String(),
			files:  []photoFile{{name: "back.jpg", data: testAVIFBytes}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(0, nil)
				svc.EXPECT().AddItemPhoto(mock.Anything, mock.MatchedBy(func(in service.AddItemPhotoInput) bool {
					return http.DetectContentType(in.ImageData) == "image/jpeg"
				})).Return(queued, nil)
				svc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`hx-trigger="every 2s"`},
		},
		{name: "not an image", pathID: itemID.String(), files: []photoFile{{name: "a.png", data: []byte("hello")}}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Only JPG, PNG or WebP allowed"}},
		{name: "no photo", pathID: itemID.String(), wantStatus: http.StatusBadRequest},
		{name: "invalid id", pathID: "nope", files: []photoFile{png}, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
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
				part, err := writer.CreateFormFile("image", f.name)
				require.NoError(t, err)
				_, err = part.Write(f.data)
				require.NoError(t, err)
			}
			removeBackground := "1"
			if tt.keepBackground == "1" {
				removeBackground = ""
			}
			require.NoError(t, writer.WriteField("remove_background", removeBackground))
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
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitItemHandler_Photos(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Navy Oxford Shirt", ImageURL: "/images/front.png", Photos: []service.ItemPhoto{{ID: uuid.Must(uuid.NewV7()), ImageURL: "/images/back.png"}}}

	tests := []struct {
		name       string
		have       string
		pending    int
		photos     int
		getErr     error
		wantStatus int
		wantIn     []string
		wantNotIn  []string
	}{
		{name: "nothing new while photos are pending", have: "2", pending: 1, wantStatus: http.StatusNoContent},
		{name: "new photo while others are pending keeps polling", have: "1", pending: 1, wantStatus: http.StatusOK, wantIn: []string{`src="/images/back.png?w=480"`, `hx-trigger="every 2s"`, "?have=2"}},
		{name: "deleted item stops polling without a toast", have: "1", getErr: service.ErrItemNotFound, wantStatus: 286, wantNotIn: []string{"toast"}},
		{name: "a failed reload keeps the gallery without a toast", have: "1", getErr: assert.AnError, wantStatus: http.StatusNoContent, wantNotIn: []string{"toast"}},
		{name: "a poll leaves the add-photos form alone", have: "1", pending: 1, wantStatus: http.StatusOK, wantNotIn: []string{`id="add-photos"`}},
		{name: "reaching the limit swaps the form for the limit note", have: "1", photos: service.MaxItemPhotos, wantStatus: http.StatusOK, wantIn: []string{`<p id="add-photos" hx-swap-oob="true"`, "maximum of 8"}},
		{name: "all photos done stops polling", have: "1", wantStatus: http.StatusOK, wantIn: []string{`id="item-gallery"`, `hx-swap-oob="innerHTML:#care-photo-options"`}, wantNotIn: []string{`hx-trigger="every 2s"`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			polled := item
			if tt.photos > 0 {
				polled.Photos = make([]service.ItemPhoto, tt.photos)
			}
			svc.EXPECT().GetItem(mock.Anything, itemID).Return(polled, tt.getErr)
			if tt.getErr == nil {
				svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(tt.pending, nil)
			}

			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/items/%s/photos?have=%s", itemID, tt.have), nil, userID)
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			handler.Photos(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.getErr != nil {
				assert.Equal(t, "none", w.Header().Get("HX-Reswap"))
			}
			for _, s := range tt.wantIn {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotIn {
				assert.NotContains(t, w.Body.String(), s)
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
		photos     int
		pending    int
		wantStatus int
		wantIn     []string
		wantNotIn  []string
	}{
		{name: "delete", action: "delete", photoID: photoID.String(), wantStatus: http.StatusOK, wantIn: []string{"Photo removed"}, wantNotIn: []string{`hx-trigger="every 2s"`, `id="add-photos"`}},
		{name: "delete while photos are pending keeps polling", action: "delete", photoID: photoID.String(), pending: 2, wantStatus: http.StatusOK, wantIn: []string{`hx-trigger="every 2s"`}},
		{
			name: "delete below the limit brings back the add-photos form", action: "delete", photoID: photoID.String(), photos: service.MaxItemPhotos - 1, wantStatus: http.StatusOK,
			wantIn: []string{`<form id="add-photos" hx-swap-oob="true"`},
		},
		{name: "delete missing", action: "delete", photoID: photoID.String(), svcErr: service.ErrItemNotFound, wantStatus: http.StatusNotFound, wantIn: []string{"Photo not found"}},
		{name: "delete error", action: "delete", photoID: photoID.String(), svcErr: assert.AnError, wantStatus: http.StatusInternalServerError},
		{name: "cover", action: "cover", photoID: photoID.String(), wantStatus: http.StatusOK, wantIn: []string{"Cover photo updated"}, wantNotIn: []string{`hx-trigger="every 2s"`}},
		{name: "cover while photos are pending keeps polling", action: "cover", photoID: photoID.String(), pending: 1, wantStatus: http.StatusOK, wantIn: []string{`hx-trigger="every 2s"`}},
		{name: "cover missing", action: "cover", photoID: photoID.String(), svcErr: service.ErrItemNotFound, wantStatus: http.StatusNotFound},
		{name: "cover error", action: "cover", photoID: photoID.String(), svcErr: assert.AnError, wantStatus: http.StatusInternalServerError},
		{name: "bad photo id", action: "delete", photoID: "nope", wantStatus: http.StatusBadRequest, wantIn: []string{"Invalid photo ID"}},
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
					reloaded := service.Item{ID: itemID, Name: "Tee", ImageURL: "/images/items/owner/tee.jpg", Photos: make([]service.ItemPhoto, tt.photos)}
					svc.EXPECT().GetItem(mock.Anything, itemID).Return(reloaded, nil)
					svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(tt.pending, nil)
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
			for _, s := range tt.wantIn {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotIn {
				assert.NotContains(t, w.Body.String(), s)
			}
			if tt.wantStatus == http.StatusOK {
				assert.Contains(t, w.Body.String(), `hx-swap-oob="innerHTML:#care-photo-options"`)
				assert.Contains(t, w.Body.String(), `name="photo" value="/images/items/owner/tee.jpg"`)
			}
		})
	}
}

func TestUnitItemHandler_PagesPollPendingPhotos(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Navy Oxford Shirt", Category: "Tops", ImageURL: "/images/front.png"}

	tests := []struct {
		name    string
		edit    bool
		pending int
		want    bool
	}{
		{name: "edit page polls while photos are pending", edit: true, pending: 2, want: true},
		{name: "edit page doesn't poll when nothing is pending", edit: true},
		{name: "detail page polls while photos are pending", pending: 1, want: true},
		{name: "detail page doesn't poll when nothing is pending"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
			svc.EXPECT().CountPendingItemPhotos(mock.Anything, userID, itemID).Return(tt.pending, nil)
			req := authedRequest(t, http.MethodGet, "/items/x", nil, userID)
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			if tt.edit {
				svc.EXPECT().ListMaterialSuggestions(mock.Anything).Return(nil, nil)
				handler.EditItem(w, req)
			} else {
				svc.EXPECT().ActiveCopies(mock.Anything, mock.Anything).Return(nil, nil)
				handler.GetItem(w, req)
			}

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, tt.want, strings.Contains(w.Body.String(), `hx-trigger="every 2s"`))
			assert.Contains(t, w.Body.String(), `id="add-photos"`)
		})
	}
}

type photoFile struct {
	name string
	data []byte
}

func allowPendingPhotos(svc *mocks.MockItemService, itemID uuid.UUID) {
	svc.EXPECT().CountPendingItemPhotos(mock.Anything, mock.Anything, itemID).Return(0, nil).Maybe()
}
