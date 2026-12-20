package handlers_test

import (
	"fmt"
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

func TestUnitItemHandler_CareRendering(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		item       service.Item
		wantInBody []string
		notInBody  []string
	}{
		{
			name: "washing details, table hints per material and saved ai tips",
			item: service.Item{
				ID: itemID, Name: "Alnö", Category: "Shoes", WashingDetails: "Spot clean only",
				Materials: []service.Material{{Name: "Suede", Part: "Outer"}, {Name: "Leather", Part: "Lining"}, {Name: "Suede", Part: "Trims"}},
				CareAI:    "Brush when dry\nUse a protector spray",
			},
			wantInBody: []string{
				`id="item-care"`, "Spot clean only", "General care for suede", "General care for leather", "Brush clean when dry",
				"Care tips for this item", "<li>Brush when dry</li>", "<li>Use a protector spray</li>", "Refresh AI tips",
				fmt.Sprintf(`hx-post="/items/%s/care"`, itemID),
			},
		},
		{
			name:       "no care info still offers ai",
			item:       service.Item{ID: itemID, Name: "Tee", Category: "Tops", Materials: []service.Material{{Name: "Bamboo"}}},
			wantInBody: []string{`id="item-care"`, "Get care tips", fmt.Sprintf(`hx-post="/items/%s/care"`, itemID)},
			notInBody:  []string{"General care for", "Care tips for this item"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			svc.EXPECT().GetItem(mock.Anything, itemID).Return(tt.item, nil)

			req := authedRequest(t, http.MethodGet, "/items/"+itemID.String(), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()
			handler.GetItem(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			for _, s := range tt.wantInBody {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, body, s)
			}
			assert.LessOrEqual(t, strings.Count(body, "General care for suede"), 1)
		})
	}
}

func TestUnitItemHandler_SuggestCare(t *testing.T) {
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
			name:   "renders the care card with ai tips",
			pathID: itemID.String(),
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestCare(mock.Anything, service.SuggestCareInput{ItemID: itemID}).Return(service.Item{ID: itemID, Name: "Coat", CareAI: "Dry clean\nBrush after wear"}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="item-care"`, "<li>Dry clean</li>", "<li>Brush after wear</li>", "Refresh AI tips", "Only the photo you select is sent to AI."},
			notInBody:  []string{"<html"},
		},
		{name: "bad id", pathID: "nope", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
		{
			name:   "not found",
			pathID: itemID.String(),
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestCare(mock.Anything, service.SuggestCareInput{ItemID: itemID}).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Item not found"},
		},
		{
			name:   "ai unavailable",
			pathID: itemID.String(),
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestCare(mock.Anything, service.SuggestCareInput{ItemID: itemID}).Return(service.Item{}, service.ErrCareUnavailable)
			},
			wantStatus: http.StatusBadGateway,
			wantInBody: []string{"Couldn&#39;t get care tips right now"},
		},
		{
			name:   "unexpected error",
			pathID: itemID.String(),
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestCare(mock.Anything, service.SuggestCareInput{ItemID: itemID}).Return(service.Item{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to get care tips"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.setup != nil {
				tt.setup(svc)
			}

			req := authedRequest(t, http.MethodPost, "/items/"+tt.pathID+"/care", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()
			handler.SuggestCare(w, req)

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
