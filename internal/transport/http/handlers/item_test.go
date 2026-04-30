package handlers_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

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
			name: "success",
			body: `{"name":"Blue Shirt","category":"Tops","brand":"Uniqlo"}`,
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
			name:       "invalid json",
			body:       `{invalid`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "validation error empty name",
			body:       `{"name":"","category":"Tops"}`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "service error",
			body: `{"name":"Blue Shirt","category":"Tops"}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("CreateItem", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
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
			name:   "success",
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
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "not found",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("GetItem", mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "service error",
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
			name: "success",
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
			name: "empty list",
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("ListItems", mock.Anything, mock.Anything).Return([]service.Item{}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "[]",
		},
		{
			name: "service error",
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

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		body       string
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
		wantToast  bool
	}{
		{
			name:   "success",
			pathID: itemID.String(),
			body:   `{"name":"Updated Shirt","category":"Bottoms"}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("UpdateItem", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(service.Item{
					ID:       itemID,
					UserID:   userID,
					Name:     "Updated Shirt",
					Category: "Bottoms",
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Updated Shirt",
		},
		{
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			body:       `{"name":"Shirt","category":"Tops"}`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "invalid json",
			pathID:     itemID.String(),
			body:       `{invalid`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "validation error bad category",
			pathID:     itemID.String(),
			body:       `{"name":"Shirt","category":"InvalidCategory"}`,
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "not found",
			pathID: itemID.String(),
			body:   `{"name":"Shirt","category":"Tops"}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("UpdateItem", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "service error",
			pathID: itemID.String(),
			body:   `{"name":"Shirt","category":"Tops"}`,
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("UpdateItem", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodPut, "/items/{id}", strings.NewReader(tt.body), userID)
			req.Header.Set("Content-Type", "application/json")
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.UpdateItem(w, req)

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
			name:   "success",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("DeleteItem", mock.Anything, mock.Anything, mock.Anything).Return(nil)
			},
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "not found",
			pathID: itemID.String(),
			setupMock: func(svc *mocks.MockItemService) {
				svc.On("DeleteItem", mock.Anything, mock.Anything, mock.Anything).Return(service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "service error",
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
		wantInBody     string
		wantToast      bool
	}{
		{
			name: "success",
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
			name: "no image file",
			buildReq: func() *http.Request {
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				_ = writer.Close()
				req := authedRequest(http.MethodPost, "/items/upload", &buf, userID)
				req.Header.Set("Content-Type", writer.FormDataContentType())
				return req
			},
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "file too small",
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
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantInBody: "too small",
		},
		{
			name: "service error",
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
			wantStatus: http.StatusInternalServerError,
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
				assert.Contains(t, w.Header().Get("HX-Redirect"), tt.wantRedirectID)
			}
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.wantToast {
				assert.Contains(t, w.Header().Get("HX-Trigger"), "add-toast")
			}
		})
	}
}

func TestUploadManual(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		buildReq   func() *http.Request
		setupMock  func(*mocks.MockItemService)
		wantStatus int
		wantInBody string
		wantToast  bool
	}{
		{
			name: "success",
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
			name: "missing name",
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
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "missing image",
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
			setupMock:  func(svc *mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
			wantInBody: "Photo is required",
		},
		{
			name: "service error",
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
			wantStatus: http.StatusInternalServerError,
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
			if tt.wantToast {
				assert.Contains(t, w.Header().Get("HX-Trigger"), "add-toast")
			}
		})
	}
}
