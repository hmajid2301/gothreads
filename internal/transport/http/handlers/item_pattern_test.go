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

func TestUnitItemHandler_UpdatePattern(t *testing.T) {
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
			name: "passes pattern to the service",
			form: url.Values{"name": {"Tee"}, "category": {"Tops"}, "pattern": {"polka_dot"}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, service.UpdateItemInput{Name: "Tee", Category: "Tops", Pattern: "polka_dot"}).
					Return(service.Item{ID: itemID}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "invalid pattern",
			form:       url.Values{"name": {"Tee"}, "category": {"Tops"}, "pattern": {"spotted"}},
			wantStatus: http.StatusBadRequest,
			wantInBody: "Pattern must be one of",
		},
		{
			name: "service rejects pattern",
			form: url.Values{"name": {"Tee"}, "category": {"Tops"}, "pattern": {"check"}},
			setupMock: func(svc *mocks.MockItemService) {
				svc.EXPECT().UpdateItem(mock.Anything, itemID, mock.Anything).Return(service.Item{}, service.ErrInvalidPattern)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: "Unknown pattern",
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

func TestUnitItemHandler_SuggestPattern(t *testing.T) {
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
				s.EXPECT().SuggestPattern(mock.Anything, itemID).Return("check", nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="pattern-picker"`, `name="pattern" value="check" checked`, "Suggested by AI"},
			notInBody:  []string{"<html", `value="stripes" checked`},
		},
		{name: "bad id", pathID: "nope", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
		{
			name:   "not found",
			pathID: itemID.String(),
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestPattern(mock.Anything, itemID).Return("", service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Item not found"},
		},
		{
			name:   "ai unavailable",
			pathID: itemID.String(),
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestPattern(mock.Anything, itemID).Return("", service.ErrPatternUnavailable)
			},
			wantStatus: http.StatusBadGateway,
			wantInBody: []string{"Couldn&#39;t suggest a pattern right now. Pick one yourself."},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.setup != nil {
				tt.setup(svc)
			}
			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/items/%s/pattern", itemID), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.SuggestPattern(w, req)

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
