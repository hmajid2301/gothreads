package handlers_test

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitUpdateItem_Retailer(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		contentType  string
		body         string
		wantStatus   int
		wantRetailer string
		wantInBody   string
	}{
		{
			name:         "form value is trimmed",
			contentType:  "application/x-www-form-urlencoded",
			body:         url.Values{"name": {"Shirt"}, "category": {"Tops"}, "retailer": {"  Selfridges "}}.Encode(),
			wantStatus:   http.StatusOK,
			wantRetailer: "Selfridges",
		},
		{
			name:        "form value is optional",
			contentType: "application/x-www-form-urlencoded",
			body:        url.Values{"name": {"Shirt"}, "category": {"Tops"}}.Encode(),
			wantStatus:  http.StatusOK,
		},
		{
			name:         "json value",
			contentType:  "application/json",
			body:         `{"name":"Shirt","category":"Tops","retailer":"Arket"}`,
			wantStatus:   http.StatusOK,
			wantRetailer: "Arket",
		},
		{
			name:        "over 100 characters is rejected",
			contentType: "application/x-www-form-urlencoded",
			body:        url.Values{"name": {"Shirt"}, "category": {"Tops"}, "retailer": {strings.Repeat("x", 101)}}.Encode(),
			wantStatus:  http.StatusBadRequest,
			wantInBody:  "toast-container",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.wantStatus == http.StatusOK {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.MatchedBy(func(in service.UpdateItemInput) bool {
					return in.Retailer == tt.wantRetailer
				})).Return(service.Item{ID: itemID, Name: "Shirt", Category: "Tops"}, nil)
			}

			req := authedRequest(t, http.MethodPut, "/items/{id}", strings.NewReader(tt.body), userID)
			req.Header.Set("Content-Type", tt.contentType)
			req.Header.Set("HX-Request", "true")
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			handler.UpdateItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
		})
	}
}

func TestUnitCreateByHand_Retailer(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		retailer   string
		wantStatus int
		want       string
	}{
		{name: "trimmed and passed on", retailer: " Selfridges ", wantStatus: http.StatusOK, want: "Selfridges"},
		{name: "over 100 characters is rejected", retailer: strings.Repeat("x", 101), wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.wantStatus == http.StatusOK {
				svc.EXPECT().CreateItem(mock.Anything, userID, mock.MatchedBy(func(in service.CreateItemInput) bool {
					return in.Retailer == tt.want
				})).Return(service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Shirt"}, nil)
			}

			form := url.Values{"name": {"Shirt"}, "category": {"Tops"}, "retailer": {tt.retailer}}
			req := authedRequest(t, http.MethodPost, "/items/by-hand", strings.NewReader(form.Encode()), userID)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.CreateByHand(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
		})
	}
}

func TestUnitItemForms_RetailerSuggestions(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		listErr error
		serve   func(h *handlers.ItemHandler, w http.ResponseWriter, r *http.Request)
		path    string
		want    string
	}{
		{
			name:  "edit form lists used retailers",
			serve: (*handlers.ItemHandler).EditItem,
			path:  "/items/{id}/edit",
			want:  `<datalist id="retailers"><option value="Arket"></option><option value="Selfridges"></option></datalist>`,
		},
		{
			name:  "new form lists used retailers",
			serve: (*handlers.ItemHandler).ShowNewItem,
			path:  "/items/new",
			want:  `<datalist id="retailers"><option value="Arket"></option><option value="Selfridges"></option></datalist>`,
		},
		{
			name:    "a failed lookup still renders the form",
			listErr: errors.New("db down"),
			serve:   (*handlers.ItemHandler).EditItem,
			path:    "/items/{id}/edit",
			want:    `<datalist id="retailers"></datalist>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockItemService(t)
			svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, Name: "Shirt", Category: "Tops"}, nil).Maybe()
			svc.EXPECT().ListMaterialSuggestions(mock.Anything).Return(service.CommonMaterials, nil).Maybe()
			allowPendingPhotos(svc, itemID)
			svc.EXPECT().ActiveCopies(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
			var retailers []string
			if tt.listErr == nil {
				retailers = []string{"Arket", "Selfridges"}
			}
			svc.EXPECT().ListRetailers(mock.Anything).Return(retailers, tt.listErr)
			handler := handlers.NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)

			req := authedRequest(t, http.MethodGet, tt.path, nil, userID)
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			tt.serve(handler, w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Contains(t, w.Body.String(), tt.want)
		})
	}
}
