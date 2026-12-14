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
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitUpdateItem_ClearsDraft(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		isDraft   bool
		wantClear bool
	}{
		{name: "draft is cleared", isDraft: true, wantClear: true},
		{name: "finished item untouched", isDraft: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.Anything).
				Return(service.Item{ID: itemID, Name: "Tee", Category: "Tops", IsDraft: tt.isDraft}, nil)
			if tt.wantClear {
				svc.EXPECT().SetItemDraft(mock.Anything, itemID, false).Return(service.Item{ID: itemID}, nil)
			}

			req := authedRequest(t, http.MethodPut, "/items/"+itemID.String(), strings.NewReader(`{"name":"Tee","category":"Tops"}`), userID)
			req.Header.Set("Content-Type", "application/json")
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			handler.UpdateItem(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
		})
	}
}

func TestUnitPublishItem(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		setup      func(*mocks.MockItemService)
		wantStatus int
		wantBody   string
	}{
		{
			name:       "publishes",
			pathID:     itemID.String(),
			setup:      func(svc *mocks.MockItemService) { svc.EXPECT().PublishItem(mock.Anything, itemID).Return(nil) },
			wantStatus: http.StatusOK,
		},
		{
			name:   "empty category is rejected",
			pathID: itemID.String(),
			setup: func(svc *mocks.MockItemService) {
				svc.EXPECT().PublishItem(mock.Anything, itemID).Return(service.ErrInvalidItem)
			},
			wantStatus: http.StatusBadRequest,
			wantBody:   "Pick a category",
		},
		{
			name:   "not found",
			pathID: itemID.String(),
			setup: func(svc *mocks.MockItemService) {
				svc.EXPECT().PublishItem(mock.Anything, itemID).Return(service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{name: "bad id", pathID: "nope", setup: func(*mocks.MockItemService) {}, wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			tt.setup(svc)

			req := authedRequest(t, http.MethodPost, "/items/"+tt.pathID+"/publish", nil, userID)
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.PublishItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantBody)
			if tt.wantStatus == http.StatusOK {
				assert.Equal(t, "/items/"+itemID.String(), w.Header().Get("HX-Redirect"))
			}
		})
	}
}

func TestUnitShowWardrobe_DraftsFilter(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	handler, itemSvc, _ := setupWardrobeTest(t)
	draft := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Imported Tee", IsDraft: true}
	itemSvc.EXPECT().ListItems(mock.Anything).Return([]service.Item{draft}, nil)
	itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil)
	itemSvc.EXPECT().SearchItems(mock.Anything, mock.MatchedBy(func(f service.ItemFilter) bool { return f.DraftsOnly })).Return([]service.Item{draft}, nil)
	itemSvc.EXPECT().ListRecentItemUploads(mock.Anything, userID, int32(20)).Return(nil, nil)
	itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

	req := authedRequest(t, http.MethodGet, "/wardrobe?filter=drafts", nil, userID)
	w := httptest.NewRecorder()
	handler.ShowWardrobe(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Imported Tee")
	assert.Contains(t, w.Body.String(), ">Draft<")
}
