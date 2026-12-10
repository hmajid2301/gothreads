package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitItemHandler_UpdateAccessoryTypeAndMaterial(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		form       url.Values
		setupMock  func(*mocks.MockItemService)
		wantStatus int
	}{
		{
			name: "saves type and trimmed material from the form",
			form: url.Values{"name": {"Watch"}, "category": {"Accessories"}, "accessory_type": {"Watch"}, "material": {"  Steel "}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{
					Name: "Watch", Category: "Accessories", AccessoryType: "Watch", Material: "Steel",
				}).Return(service.Item{ID: itemID}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "unknown accessory type",
			form:       url.Values{"name": {"Pin"}, "category": {"Accessories"}, "accessory_type": {"Brooch"}},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "material too long",
			form:       url.Values{"name": {"Tee"}, "category": {"Tops"}, "material": {strings.Repeat("x", 101)}},
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}

			req := authedRequest(t, http.MethodPut, "/items/"+itemID.String(), strings.NewReader(tt.form.Encode()), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("HX-Request", "true")
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			handler.UpdateItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
		})
	}
}

func TestUnitItemHandler_AccessoryTypeAndMaterialRendering(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	watch := service.Item{ID: itemID, Name: "Watch", Category: "Accessories", AccessoryType: "Watch", Material: "Steel"}
	tee := service.Item{ID: itemID, Name: "Tee", Category: "Tops"}

	tests := []struct {
		name       string
		item       service.Item
		edit       bool
		wantInBody []string
		notInBody  []string
	}{
		{
			name:       "edit page preselects type and fills material",
			item:       watch,
			edit:       true,
			wantInBody: []string{`x-show="category === 'Accessories'"`, `<option value="Watch" selected>`, `id="material"`, `value="Steel"`, `list="material-suggestions"`},
		},
		{
			name:       "detail page shows both",
			item:       watch,
			wantInBody: []string{"Accessory</p>", "Material</p>", "Steel"},
		},
		{
			name:      "detail page hides empty tiles",
			item:      tee,
			notInBody: []string{"Accessory</p>", "Material</p>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			svc.EXPECT().GetItem(mock.Anything, itemID).Return(tt.item, nil)

			path := "/items/" + itemID.String()
			if tt.edit {
				path += "/edit"
			}
			req := authedRequest(t, http.MethodGet, path, nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			if tt.edit {
				handler.EditItem(w, req)
			} else {
				handler.GetItem(w, req)
			}

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitItemHandler_UpdateItemLaundryThreshold(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	override := 7

	tests := []struct {
		name       string
		form       url.Values
		setupMock  func(*mocks.MockItemService)
		wantStatus int
	}{
		{
			name: "blank inherits",
			form: url.Values{"name": {"Tee"}, "category": {"Tops"}, "laundry_threshold": {""}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{Name: "Tee", Category: "Tops"}).Return(service.Item{ID: itemID}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "sets the override",
			form: url.Values{"name": {"Tee"}, "category": {"Tops"}, "laundry_threshold": {"7"}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{Name: "Tee", Category: "Tops", LaundryThreshold: &override}).Return(service.Item{ID: itemID}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "zero rejected",
			form:       url.Values{"name": {"Tee"}, "category": {"Tops"}, "laundry_threshold": {"0"}},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "over max rejected",
			form:       url.Values{"name": {"Tee"}, "category": {"Tops"}, "laundry_threshold": {"31"}},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "non-numeric rejected",
			form:       url.Values{"name": {"Tee"}, "category": {"Tops"}, "laundry_threshold": {"abc"}},
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}

			req := authedRequest(t, http.MethodPut, "/items/"+itemID.String(), strings.NewReader(tt.form.Encode()), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("HX-Request", "true")
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			handler.UpdateItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
		})
	}
}
