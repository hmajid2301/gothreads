package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func setupOutfitMockTest(t *testing.T) (*handlers.OutfitHandler, *mocks.MockOutfitService) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := mocks.NewMockOutfitService(t)
	handler := handlers.NewOutfitHandler(logger, svc)
	return handler, svc
}

func TestShowOutfits(t *testing.T) {
	t.Parallel()

	t.Run("renders outfits page", func(t *testing.T) {
		t.Parallel()

		handler, svc := setupOutfitMockTest(t)

		svc.On("ListOutfits", mock.Anything).Return([]service.Outfit{
			{ID: uuid.Must(uuid.NewV7()), Name: "Casual", Items: []db.Item{}},
		}, nil)

		req := authedRequest(http.MethodGet, "/outfits", nil, uuid.Must(uuid.NewV7()))
		w := httptest.NewRecorder()

		handler.ShowOutfits(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "Casual")
	})

	t.Run("returns 500 on service error", func(t *testing.T) {
		t.Parallel()

		handler, svc := setupOutfitMockTest(t)

		svc.On("ListOutfits", mock.Anything).Return([]service.Outfit(nil), assert.AnError)

		req := authedRequest(http.MethodGet, "/outfits", nil, uuid.Must(uuid.NewV7()))
		w := httptest.NewRecorder()

		handler.ShowOutfits(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestShowOutfitBuilder(t *testing.T) {
	t.Parallel()

	t.Run("renders builder page", func(t *testing.T) {
		t.Parallel()

		handler, svc := setupOutfitMockTest(t)

		svc.On("ListItemsForBuilder", mock.Anything).Return([]db.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"},
		}, nil)

		req := authedRequest(http.MethodGet, "/outfits/new", nil, uuid.Must(uuid.NewV7()))
		w := httptest.NewRecorder()

		handler.ShowOutfitBuilder(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "Shirt")
	})

	t.Run("returns 500 on service error", func(t *testing.T) {
		t.Parallel()

		handler, svc := setupOutfitMockTest(t)

		svc.On("ListItemsForBuilder", mock.Anything).Return([]db.Item(nil), assert.AnError)

		req := authedRequest(http.MethodGet, "/outfits/new", nil, uuid.Must(uuid.NewV7()))
		w := httptest.NewRecorder()

		handler.ShowOutfitBuilder(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestCreateOutfit(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		body       string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantToast  bool
	}{
		{
			name: "success",
			body: fmt.Sprintf(`{"name":"Weekend","item_ids":["%s"]}`, itemID.String()),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("CreateOutfit", mock.Anything, userID, mock.MatchedBy(func(input service.CreateOutfitInput) bool {
					return input.Name == "Weekend"
				})).Return(service.Outfit{
					ID:        outfitID,
					Name:      "Weekend",
					Items:     []db.Item{{ID: itemID}},
					CreatedAt: time.Now(),
				}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "invalid json",
			body:       `{invalid`,
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "validation error empty name",
			body:       `{"name":"","item_ids":["` + itemID.String() + `"]}`,
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "validation error no items",
			body:       `{"name":"Test","item_ids":[]}`,
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "invalid item id",
			body: `{"name":"Test","item_ids":["not-a-uuid"]}`,
			setupMock: func(svc *mocks.MockOutfitService) {
			},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "service invalid outfit error",
			body: fmt.Sprintf(`{"name":"Weekend","item_ids":["%s"]}`, itemID.String()),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("CreateOutfit", mock.Anything, userID, mock.Anything).Return(service.Outfit{}, service.ErrInvalidOutfit)
			},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "service internal error",
			body: fmt.Sprintf(`{"name":"Weekend","item_ids":["%s"]}`, itemID.String()),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("CreateOutfit", mock.Anything, userID, mock.Anything).Return(service.Outfit{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantToast:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodPost, "/outfits", strings.NewReader(tt.body), userID)
			req.Header.Set("Content-Type", "application/json")
			req.SetPathValue("id", "")
			w := httptest.NewRecorder()

			handler.CreateOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
			}
		})
	}
}

func TestGetOutfit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantInBody string
		wantToast  bool
	}{
		{
			name:   "success",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("GetOutfit", mock.Anything, outfitID).Return(service.Outfit{
					ID:        outfitID,
					Name:      "Date Night",
					Items:     []db.Item{},
					CreatedAt: time.Now(),
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Date Night",
		},
		{
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "not found",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("GetOutfit", mock.Anything, outfitID).Return(service.Outfit{}, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "internal error",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("GetOutfit", mock.Anything, outfitID).Return(service.Outfit{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantToast:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodGet, "/outfits/"+tt.pathID, nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.GetOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
			}
		})
	}
}

func TestDeleteOutfit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantToast  bool
	}{
		{
			name:   "success",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("DeleteOutfit", mock.Anything, outfitID).Return(nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:   "not found",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("DeleteOutfit", mock.Anything, outfitID).Return(service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantToast:  true,
		},
		{
			name:   "internal error",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("DeleteOutfit", mock.Anything, outfitID).Return(assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantToast:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodDelete, "/outfits/"+tt.pathID, nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.DeleteOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
			}
		})
	}
}
