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
		wantInBody string
	}{
		{
			name: "saves type and material rows from the form",
			form: url.Values{
				"name": {"Watch"}, "category": {"Accessories"}, "accessory_type": {"Watch"},
				"material_name": {"  Polyester ", "Elastane", "Cowhide leather", ""}, "material_percent": {"70", "20", " 10 ", ""},
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{
					Name: "Watch", Category: "Accessories", AccessoryType: "Watch",
					Materials: []service.Material{
						{Name: "Polyester", Percent: intPtr(70)}, {Name: "Elastane", Percent: intPtr(20)}, {Name: "Cowhide leather", Percent: intPtr(10)}, {Name: ""},
					},
				}).Return(service.Item{ID: itemID}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "material percent not a number",
			form:       url.Values{"name": {"Tee"}, "category": {"Tops"}, "material_name": {"Cotton"}, "material_percent": {"lots"}},
			wantStatus: http.StatusBadRequest,
			wantInBody: "whole numbers from 1 to 100",
		},
		{
			name: "material percentages over 100",
			form: url.Values{"name": {"Tee"}, "category": {"Tops"}, "material_name": {"Cotton", "Linen"}, "material_percent": {"60", "50"}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.Anything).Return(service.Item{}, service.ErrMaterialsOver100)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: "add up to more than 100%",
		},
		{
			name: "saves material parts from the form",
			form: url.Values{
				"name": {"Coat"}, "category": {"Outerwear"},
				"material_name": {"Cotton", "Polyester"}, "material_percent": {"60", "100"}, "material_part": {"Outer", "Lining"},
			},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{
					Name: "Coat", Category: "Outerwear",
					Materials: []service.Material{
						{Name: "Cotton", Percent: intPtr(60), Part: "Outer"},
						{Name: "Polyester", Percent: intPtr(100), Part: "Lining"},
					},
				}).Return(service.Item{ID: itemID}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "unknown accessory type",
			form:       url.Values{"name": {"Pin"}, "category": {"Accessories"}, "accessory_type": {"Brooch"}},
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
			assert.Contains(t, w.Body.String(), tt.wantInBody)
		})
	}
}

func TestUnitItemHandler_AccessoryTypeAndMaterialRendering(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	watch := service.Item{
		ID: itemID, Name: "Watch", Category: "Accessories", AccessoryType: "Watch",
		Materials: []service.Material{{Name: "Steel", Percent: intPtr(90)}, {Name: "Leather"}},
	}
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
			wantInBody: []string{`x-show="category === 'Accessories'"`, `<option value="Watch" selected>`, `name="material_name"`, `name="material_part"`, `&#34;name&#34;:&#34;Steel&#34;,&#34;percent&#34;:&#34;90&#34;`, `list="material-suggestions"`, `list="material-part-suggestions"`, `<option value="Bamboo">`, `<option value="Outer">`, "+ Add material", "+ Add material parts"},
		},
		{
			name:       "detail page joins materials",
			item:       watch,
			wantInBody: []string{"Materials", "90% Steel, Leather"},
		},
		{
			name:       "detail page shows material parts",
			item:       service.Item{ID: itemID, Name: "Coat", Category: "Outerwear", Materials: []service.Material{{Name: "Cotton", Percent: intPtr(60), Part: "Outer"}, {Name: "Fleece", Part: "Lining"}}},
			wantInBody: []string{"Outer: 60% Cotton, Lining: Fleece"},
		},
		{
			name:       "detail page shows add prompt when materials are empty",
			item:       tee,
			wantInBody: []string{"Add materials"},
			notInBody:  []string{"90% Steel", "Accessory</p>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			svc.EXPECT().GetItem(mock.Anything, itemID).Return(tt.item, nil)
			allowPendingPhotos(svc, itemID)
			if tt.edit {
				svc.EXPECT().ListMaterialSuggestions(mock.Anything).Return([]string{"Bamboo", "Cotton"}, nil)
			}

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
			name: "zero means never wash",
			form: url.Values{"name": {"Belt"}, "category": {"Tops"}, "laundry_threshold": {"0"}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{Name: "Belt", Category: "Tops", LaundryThreshold: intPtr(0)}).Return(service.Item{ID: itemID}, nil)
			},
			wantStatus: http.StatusOK,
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

func intPtr(n int) *int {
	return &n
}
