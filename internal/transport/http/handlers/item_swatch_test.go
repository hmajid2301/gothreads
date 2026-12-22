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

func TestUnitItemHandler_UpdateColorSwatch(t *testing.T) {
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
			name: "saves a two word swatch",
			form: url.Values{"name": {"Oxford"}, "category": {"Tops"}, "color": {"Sky"}, "color_swatch": {"Light blue"}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{
					Name: "Oxford", Category: "Tops", Color: "Sky", ColorSwatch: "Light blue",
				}).Return(service.Item{ID: itemID}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "blank swatch is allowed",
			form: url.Values{"name": {"Oxford"}, "category": {"Tops"}, "color_swatch": {""}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{Name: "Oxford", Category: "Tops"}).Return(service.Item{ID: itemID}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "unknown swatch",
			form:       url.Values{"name": {"Oxford"}, "category": {"Tops"}, "color_swatch": {"Teal"}},
			wantStatus: http.StatusBadRequest,
			wantInBody: "must be one of",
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

func TestUnitItemHandler_SuggestSwatch(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		setup      func(*mocks.MockItemService)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name:   "returns the picker with the suggestion selected",
			pathID: itemID.String(),
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestSwatch(mock.Anything, itemID).Return("Light blue", nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="swatch-picker"`, `name="color_swatch" value="Light blue" checked`, "Suggested from the photo"},
			notInBody:  []string{"<html", `value="Navy" checked`},
		},
		{name: "bad id", pathID: "nope", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
		{
			name:   "not found",
			pathID: itemID.String(),
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestSwatch(mock.Anything, itemID).Return("", service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Item not found"},
		},
		{
			name:   "ai unavailable",
			pathID: itemID.String(),
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestSwatch(mock.Anything, itemID).Return("", service.ErrSwatchUnavailable)
			},
			wantStatus: http.StatusBadGateway,
			wantInBody: []string{"Couldn&#39;t suggest a colour right now"},
		},
		{
			name:   "unexpected error",
			pathID: itemID.String(),
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestSwatch(mock.Anything, itemID).Return("", assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to suggest a colour"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.setup != nil {
				tt.setup(svc)
			}

			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/items/%s/swatch", tt.pathID), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.SuggestSwatch(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}
