package handlers_test

	import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/imageprocessing"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

var testPNGBytes = func() []byte {
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}()

var testLargePNGBytes = func() []byte {
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := range 200 {
		for x := range 200 {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}()

func setupMockTest(t *testing.T) (*handlers.ItemHandler, *mocks.MockItemService) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := mocks.NewMockItemService(t)
	handler := handlers.NewItemHandler(logger, svc)
	return handler, svc
}

func authedRequest(method, target string, body io.Reader, userID uuid.UUID) *http.Request {
	req := httptest.NewRequest(method, target, body)
	req = req.WithContext(auth.SetInContext(context.Background(), auth.User{UserID: userID, IsAuthenticated: true}))
	return req
}

func TestCreateItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		body       string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
		wantToast  bool
	}{
		{
			name:       "returns 201 with created item",
			body:       `{"name":"Blue Shirt","category":"Tops","brand":"Uniqlo"}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("CreateItem", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{
					ID:       uuid.Must(uuid.NewV7()),
					UserID:   userID,
					Name:     "Blue Shirt",
					Category: "Tops",
					Brand:    "Uniqlo",
				}, nil)
			},
			wantStatus: http.StatusCreated,
			wantInBody: "Blue Shirt",
		},
		{
			name:       "returns 400 when body is malformed JSON",
			body:       `{invalid`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "returns 400 when required fields are missing",
			body:       `{"name":"","category":"Tops"}`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "returns 500 when service fails",
			body: `{"name":"Blue Shirt","category":"Tops"}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("CreateItem", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
		{
			name:       "returns 400 when name exceeds max length",
			body:       fmt.Sprintf(`{"name":"%s","category":"Tops"}`, strings.Repeat("a", 256)),
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "returns 400 when image_url is invalid",
			body:       `{"name":"Test Shirt","category":"Tops","image_url":"not-a-url"}`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodPost, "/api/items", strings.NewReader(tt.body), userID)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			handler.CreateItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.wantToast {
				assert.Contains(t, w.Header().Get("HX-Trigger"), "add-toast")
			}
		})
	}
}

func TestGetItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
		wantToast  bool
	}{
		{
			name:   "returns 200 with item detail page",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("GetItem", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{
					ID:       itemID,
					UserID:   userID,
					Name:     "Test Shirt",
					Category: "Tops",
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Test Shirt",
		},
		{
			name:       "returns 400 when path ID is not a UUID",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "returns 404 when item does not exist",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("GetItem", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "returns 500 when service fails",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("GetItem", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantToast:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodGet, "/items/{id}", nil, userID)
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.GetItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.wantToast {
				assert.Contains(t, w.Header().Get("HX-Trigger"), "add-toast")
			}
		})
	}
}

func TestListItems(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
	}{
		{
			name: "returns 200 with items as JSON",
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("ListItems", mock.Anything, mock.Anything).Return([]service.Item{
					{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Shirt 1", Category: "Tops"},
					{ID: uuid.Must(uuid.NewV7()), UserID: userID, Name: "Shirt 2", Category: "Bottoms"},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Shirt 1",
		},
		{
			name: "returns 200 with empty array when no items",
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("ListItems", mock.Anything, mock.Anything).Return([]service.Item{}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "[]",
		},
		{
			name: "returns 500 when service fails",
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("ListItems", mock.Anything, mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodGet, "/api/items", nil, userID)
			w := httptest.NewRecorder()

			handler.ListItems(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
		})
	}
}

func TestUpdateItem(t *testing.T) {
	t.Parallel()

	t.Run("redirects to item detail with success toast", func(t *testing.T) {
		t.Parallel()

		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		handler, svc := setupMockTest(t)
		svc.On("UpdateItem", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(service.Item{
			ID:       itemID,
			UserID:   userID,
			Name:     "Updated Shirt",
			Category: "Bottoms",
		}, nil)

		form := url.Values{}
		form.Set("name", "Updated Shirt")
		form.Set("category", "Bottoms")
		req := authedRequest(http.MethodPut, "/items/{id}", strings.NewReader(form.Encode()), userID)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("id", itemID.String())
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Header().Get("HX-Location"), itemID.String())
		hxTrigger := w.Header().Get("HX-Trigger")
		assert.Contains(t, hxTrigger, "add-toast")
		assert.Contains(t, hxTrigger, "success")
	})

	t.Run("returns 400 when path ID is not a UUID", func(t *testing.T) {
		t.Parallel()

		handler, _ := setupMockTest(t)

		form := url.Values{}
		form.Set("name", "Shirt")
		form.Set("category", "Tops")
		req := authedRequest(http.MethodPut, "/items/{id}", strings.NewReader(form.Encode()), uuid.Must(uuid.NewV7()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("id", "not-a-uuid")
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Header().Get("HX-Trigger"), "add-toast")
	})

	t.Run("returns 400 when category is invalid", func(t *testing.T) {
		t.Parallel()

		itemID := uuid.Must(uuid.NewV7())
		handler, _ := setupMockTest(t)

		form := url.Values{}
		form.Set("name", "Shirt")
		form.Set("category", "InvalidCategory")
		req := authedRequest(http.MethodPut, "/items/{id}", strings.NewReader(form.Encode()), uuid.Must(uuid.NewV7()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("id", itemID.String())
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Contains(t, w.Header().Get("HX-Trigger"), "add-toast")
	})

	t.Run("returns 404 when item does not exist", func(t *testing.T) {
		t.Parallel()

		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		handler, svc := setupMockTest(t)
		svc.On("UpdateItem", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, service.ErrItemNotFound)

		form := url.Values{}
		form.Set("name", "Shirt")
		form.Set("category", "Tops")
		req := authedRequest(http.MethodPut, "/items/{id}", strings.NewReader(form.Encode()), userID)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("id", itemID.String())
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusNotFound, w.Code)
		assert.Contains(t, w.Header().Get("HX-Trigger"), "add-toast")
	})

	t.Run("returns 500 when service fails", func(t *testing.T) {
		t.Parallel()

		userID := uuid.Must(uuid.NewV7())
		itemID := uuid.Must(uuid.NewV7())

		handler, svc := setupMockTest(t)
		svc.On("UpdateItem", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, assert.AnError)

		form := url.Values{}
		form.Set("name", "Shirt")
		form.Set("category", "Tops")
		req := authedRequest(http.MethodPut, "/items/{id}", strings.NewReader(form.Encode()), userID)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("id", itemID.String())
		w := httptest.NewRecorder()

		handler.UpdateItem(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestDeleteItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantToast  bool
	}{
		{
			name:   "returns 204 on successful delete",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("DeleteItem", mock.Anything, mock.Anything, mock.Anything).Return(nil)
			},
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "returns 400 when path ID is not a UUID",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "returns 404 when item does not exist",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("DeleteItem", mock.Anything, mock.Anything, mock.Anything).Return(service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "returns 500 when service fails",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("DeleteItem", mock.Anything, mock.Anything, mock.Anything).Return(assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodDelete, "/items/{id}", nil, userID)
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.DeleteItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantToast {
				assert.Contains(t, w.Header().Get("HX-Trigger"), "add-toast")
			}
		})
	}
}

func TestUploadAndAnalyze(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name           string
		buildReq       func() *http.Request
		setupMock      func(*mocks.MockItemService)
		wantStatus     int
		wantRedirectID string
		wantToastMsg   string
	}{
		{
			name: "redirects to edit page with AI source",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				part, _ := writer.CreateFormFile("image", "test.png")
				_, _ = part.Write(testLargePNGBytes)
				_ = writer.Close()
				req := authedRequest(http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("UploadAndAnalyze", mock.Anything, mock.Anything, mock.Anything).Return(service.UploadAndAnalyzeResult{
					Item: service.Item{
						ID:       itemID,
						UserID:   userID,
						Name:     "Red Shirt",
						Category: "Tops",
					},
				}, nil)
			},
			wantStatus:     http.StatusOK,
			wantRedirectID: itemID.String(),
		},
		{
			name: "returns 400 when no image is provided",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				_ = writer.Close()
				req := authedRequest(http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock:    func(svc *mocks.MockItemService) {},
			wantStatus:   http.StatusBadRequest,
			wantToastMsg: "No image provided",
		},
		{
			name: "returns 400 when image is too small to validate",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				part, _ := writer.CreateFormFile("image", "tiny.png")
				_, _ = part.Write(testPNGBytes)
				_ = writer.Close()
				req := authedRequest(http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock:    func(svc *mocks.MockItemService) {},
			wantStatus:   http.StatusBadRequest,
			wantToastMsg: "too small",
		},
		{
			name: "returns 500 when service fails",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				part, _ := writer.CreateFormFile("image", "test.png")
				_, _ = part.Write(testLargePNGBytes)
				_ = writer.Close()
				req := authedRequest(http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("UploadAndAnalyze", mock.Anything, mock.Anything, mock.Anything).Return(service.UploadAndAnalyzeResult{}, assert.AnError)
			},
			wantStatus:   http.StatusInternalServerError,
			wantToastMsg: "Upload failed",
		},
		{
			name: "returns 413 when file is larger than 15MB",
			buildReq: func() *http.Request {
				largeData := make([]byte, imageprocessing.MaxImageSize+1)
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				part, _ := writer.CreateFormFile("image", "large.png")
				_, _ = part.Write(largeData)
				_ = writer.Close()
				req := authedRequest(http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock:    func(svc *mocks.MockItemService) {},
			wantStatus:   http.StatusRequestEntityTooLarge,
			wantToastMsg: "File larger than 15MB",
		},
		{
			name: "returns 400 when image type is not allowed",
			buildReq: func() *http.Request {
				invalidData := make([]byte, 600)
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				part, _ := writer.CreateFormFile("image", "test.dat")
				_, _ = part.Write(invalidData)
				_ = writer.Close()
				req := authedRequest(http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock:    func(svc *mocks.MockItemService) {},
			wantStatus:   http.StatusBadRequest,
			wantToastMsg: "Only JPEG, PNG, WEBP allowed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := tt.buildReq()
			w := httptest.NewRecorder()

			handler.UploadAndAnalyze(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantRedirectID != "" {
				assert.Contains(t, w.Header().Get("HX-Location"), tt.wantRedirectID)
			}
			if tt.wantToastMsg != "" {
				assert.Contains(t, w.Header().Get("HX-Trigger"), tt.wantToastMsg)
			}
		})
	}
}

func TestUploadManual(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		buildReq     func() *http.Request
		setupMock    func(*mocks.MockItemService)
		wantStatus   int
		wantInBody   string
		wantToastMsg string
	}{
		{
			name: "returns 200 with created item",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				_ = writer.WriteField("name", "Blue Shirt")
				_ = writer.WriteField("category", "Tops")
				part, _ := writer.CreateFormFile("image", "test.png")
				_, _ = part.Write(testLargePNGBytes)
				_ = writer.Close()
				req := authedRequest(http.MethodPost, "/items/upload/manual", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("UploadManual", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{
					ID:       uuid.Must(uuid.NewV7()),
					UserID:   userID,
					Name:     "Blue Shirt",
					Category: "Tops",
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Blue Shirt",
		},
		{
			name: "returns 400 when name is missing",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				_ = writer.WriteField("category", "Tops")
				part, _ := writer.CreateFormFile("image", "test.png")
				_, _ = part.Write(testLargePNGBytes)
				_ = writer.Close()
				req := authedRequest(http.MethodPost, "/items/upload/manual", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock:    func(svc *mocks.MockItemService) {},
			wantStatus:   http.StatusBadRequest,
			wantToastMsg: "Name and category are required",
		},
		{
			name: "returns 400 when image is missing",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				_ = writer.WriteField("name", "Blue Shirt")
				_ = writer.WriteField("category", "Tops")
				_ = writer.Close()
				req := authedRequest(http.MethodPost, "/items/upload/manual", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock:    func(svc *mocks.MockItemService) {},
			wantStatus:   http.StatusBadRequest,
			wantToastMsg: "Photo is required",
		},
		{
			name: "returns 500 when service fails",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				_ = writer.WriteField("name", "Blue Shirt")
				_ = writer.WriteField("category", "Tops")
				part, _ := writer.CreateFormFile("image", "test.png")
				_, _ = part.Write(testLargePNGBytes)
				_ = writer.Close()
				req := authedRequest(http.MethodPost, "/items/upload/manual", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("UploadManual", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, assert.AnError)
			},
			wantStatus:   http.StatusInternalServerError,
			wantToastMsg: "Failed to create item",
		},
		{
			name: "returns 413 when multipart form fails to parse",
			buildReq: func() *http.Request {
				req := authedRequest(http.MethodPost, "/items/upload/manual", strings.NewReader(""), userID)
				req.Header.Set("Content-Type", "multipart/form-data")
				return req
			},
			setupMock:    func(svc *mocks.MockItemService) {},
			wantStatus:   http.StatusRequestEntityTooLarge,
			wantToastMsg: "File too large",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := tt.buildReq()
			w := httptest.NewRecorder()

			handler.UploadManual(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.wantToastMsg != "" {
				assert.Contains(t, w.Header().Get("HX-Trigger"), tt.wantToastMsg)
			}
		})
	}
}

func TestShowNewItem(t *testing.T) {
	t.Parallel()

	t.Run("returns 200 with new item page", func(t *testing.T) {
		t.Parallel()

		handler, _ := setupMockTest(t)
		userID := uuid.Must(uuid.NewV7())
		req := authedRequest(http.MethodGet, "/items/new", nil, userID)
		w := httptest.NewRecorder()

		handler.ShowNewItem(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestEditItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		query      string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
		wantToast  bool
	}{
		{
			name:   "returns 200 with edit page and AI source",
			pathID: itemID.String(),
			query:  "source=ai",
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("GetItem", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{
					ID:       itemID,
					UserID:   userID,
					Name:     "Test Shirt",
					Category: "Tops",
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Test Shirt",
		},
		{
			name:   "returns 200 with edit page without AI source",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("GetItem", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{
					ID:       itemID,
					UserID:   userID,
					Name:     "Test Shirt",
					Category: "Tops",
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Test Shirt",
		},
		{
			name:       "returns 400 when path ID is not a UUID",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "returns 404 when item does not exist",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("GetItem", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "returns 500 when service fails",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("GetItem", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantToast:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodGet, "/items/{id}/edit", nil, userID)
			req.SetPathValue("id", tt.pathID)
			if tt.query != "" {
				req.URL.RawQuery = tt.query
			}
			w := httptest.NewRecorder()

			handler.EditItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.wantToast {
				assert.Contains(t, w.Header().Get("HX-Trigger"), "add-toast")
			}
		})
	}
}
