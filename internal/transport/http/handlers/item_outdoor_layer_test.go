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
)

func TestUnitItemHandler_UpdateOutdoorLayer(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	yes, no := true, false

	tests := []struct {
		name       string
		form       url.Values
		want       *bool
		wantStatus int
	}{
		{name: "override ticked", form: url.Values{"outdoor_layer_mode": {"override"}, "outdoor_layer": {"true"}}, want: &yes, wantStatus: http.StatusOK},
		{name: "override unticked", form: url.Values{"outdoor_layer_mode": {"override"}}, want: &no, wantStatus: http.StatusOK},
		{name: "default mode ignores checkbox", form: url.Values{"outdoor_layer_mode": {"default"}, "outdoor_layer": {"true"}}, want: nil, wantStatus: http.StatusOK},
		{name: "mode missing", form: url.Values{"outdoor_layer": {"true"}}, want: nil, wantStatus: http.StatusOK},
		{name: "unknown mode", form: url.Values{"outdoor_layer_mode": {"bogus"}}, wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.wantStatus == http.StatusOK {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.MatchedBy(func(in service.UpdateItemInput) bool {
					return assert.ObjectsAreEqual(tt.want, in.OutdoorLayer)
				})).Return(service.Item{ID: itemID}, nil)
			}

			form := tt.form
			form.Set("name", "Parka")
			form.Set("category", "Outerwear")
			req := authedRequest(t, http.MethodPut, "/items/"+itemID.String(), strings.NewReader(form.Encode()), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("HX-Request", "true")
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			handler.UpdateItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
		})
	}
}
