package handlers_test

import (
	"fmt"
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

func TestUnitItemHandler_UpdateOuterwearType(t *testing.T) {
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
			name: "saves the type from the form",
			form: url.Values{"name": {"Mac"}, "category": {"Outerwear"}, "outerwear_type": {"Raincoat"}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{
					Name: "Mac", Category: "Outerwear", OuterwearType: "Raincoat",
				}).Return(service.Item{ID: itemID}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "blank type is allowed",
			form: url.Values{"name": {"Mac"}, "category": {"Outerwear"}, "outerwear_type": {""}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{
					Name: "Mac", Category: "Outerwear",
				}).Return(service.Item{ID: itemID}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "unknown outerwear type",
			form:       url.Values{"name": {"Cape"}, "category": {"Outerwear"}, "outerwear_type": {"Cape"}},
			wantStatus: http.StatusBadRequest,
			wantInBody: "must be one of: Jumper Cardigan",
		},
		{
			name:       "accessory type is not an outerwear type",
			form:       url.Values{"name": {"Hat"}, "category": {"Outerwear"}, "outerwear_type": {"Hat"}},
			wantStatus: http.StatusBadRequest,
			wantInBody: "must be one of: Jumper Cardigan",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}

			req := authedRequest(t, http.MethodPut, fmt.Sprintf("/items/%s", itemID), strings.NewReader(tt.form.Encode()), uuid.Must(uuid.NewV7()))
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
