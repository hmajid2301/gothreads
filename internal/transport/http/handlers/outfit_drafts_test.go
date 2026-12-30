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
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitOutfitDraftHandlers(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	withItem := url.Values{"item_ids": {itemID.String()}}

	tests := []struct {
		name          string
		method        string
		pathID        string
		form          url.Values
		call          func(h *handlers.OutfitHandler) http.HandlerFunc
		setupMock     func(svc *mocks.MockOutfitService)
		wantStatus    int
		wantHeader    map[string]string
		wantInBody    []string
		wantEmptyBody bool
	}{
		{
			name:   "create draft with no items",
			method: http.MethodPost,
			form:   url.Values{"name": {""}},
			call:   func(h *handlers.OutfitHandler) http.HandlerFunc { return h.CreateDraft },
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().CreateDraft(mock.Anything, mock.Anything, service.CreateOutfitInput{ItemIDs: []uuid.UUID{}}).
					Return(service.Outfit{ID: outfitID, IsDraft: true}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: map[string]string{"HX-Push-Url": fmt.Sprintf("/outfits/%s/edit", outfitID)},
			wantInBody: []string{fmt.Sprintf(`hx-put="/outfits/%s/draft"`, outfitID), fmt.Sprintf(`hx-post="/outfits/%s/publish"`, outfitID), ">Saved<"},
		},
		{
			name:   "create draft keeps the planned day in the url",
			method: http.MethodPost,
			form:   url.Values{"planned_on": {"2027-01-09"}},
			call:   func(h *handlers.OutfitHandler) http.HandlerFunc { return h.CreateDraft },
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().CreateDraft(mock.Anything, mock.Anything, mock.Anything).Return(service.Outfit{ID: outfitID, IsDraft: true}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: map[string]string{"HX-Push-Url": fmt.Sprintf("/outfits/%s/edit?date=2027-01-09", outfitID)},
		},
		{
			name:   "create draft in the calendar modal keeps the calendar url",
			method: http.MethodPost,
			form:   url.Values{"planned_on": {"2027-01-09"}, "calendar_view": {"week"}},
			call:   func(h *handlers.OutfitHandler) http.HandlerFunc { return h.CreateDraft },
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().CreateDraft(mock.Anything, mock.Anything, mock.Anything).Return(service.Outfit{ID: outfitID, IsDraft: true}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: map[string]string{"HX-Push-Url": ""},
			wantInBody: []string{fmt.Sprintf(`hx-post="/outfits/%s/publish"`, outfitID)},
		},
		{
			name:       "create draft rejects bad item id",
			method:     http.MethodPost,
			form:       url.Values{"item_ids": {"nope"}},
			call:       func(h *handlers.OutfitHandler) http.HandlerFunc { return h.CreateDraft },
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:   "save draft",
			method: http.MethodPut,
			pathID: outfitID.String(),
			form:   withItem,
			call:   func(h *handlers.OutfitHandler) http.HandlerFunc { return h.SaveDraft },
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().SaveDraft(mock.Anything, outfitID, service.CreateOutfitInput{ItemIDs: []uuid.UUID{itemID}}).
					Return(service.Outfit{ID: outfitID, IsDraft: true}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="draft-status"`, `hx-swap-oob="true"`, ">Saved<"},
		},
		{
			name:   "autosave landing after publish is dropped without a toast",
			method: http.MethodPut,
			pathID: outfitID.String(),
			form:   withItem,
			call:   func(h *handlers.OutfitHandler) http.HandlerFunc { return h.SaveDraft },
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().SaveDraft(mock.Anything, outfitID, mock.Anything).Return(service.Outfit{}, service.ErrOutfitNotDraft)
			},
			wantStatus:    http.StatusNoContent,
			wantEmptyBody: true,
		},
		{
			name:   "save draft on missing outfit",
			method: http.MethodPut,
			pathID: outfitID.String(),
			form:   withItem,
			call:   func(h *handlers.OutfitHandler) http.HandlerFunc { return h.SaveDraft },
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().SaveDraft(mock.Anything, outfitID, mock.Anything).Return(service.Outfit{}, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Outfit not found"},
		},
		{
			name:       "save draft bad id",
			method:     http.MethodPut,
			pathID:     "nope",
			call:       func(h *handlers.OutfitHandler) http.HandlerFunc { return h.SaveDraft },
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:   "publish draft redirects to outfit",
			method: http.MethodPost,
			pathID: outfitID.String(),
			form:   withItem,
			call:   func(h *handlers.OutfitHandler) http.HandlerFunc { return h.PublishDraft },
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().PublishDraft(mock.Anything, outfitID, mock.Anything).Return(service.Outfit{ID: outfitID, Name: "Tee + Jeans"}, nil)
			},
			wantStatus: http.StatusOK,
			wantHeader: map[string]string{"HX-Redirect": fmt.Sprintf("/outfits/%s", outfitID)},
			wantInBody: []string{"Tee + Jeans outfit created!"},
		},
		{
			name:       "publish draft needs items",
			method:     http.MethodPost,
			pathID:     outfitID.String(),
			call:       func(h *handlers.OutfitHandler) http.HandlerFunc { return h.PublishDraft },
			setupMock:  func(*mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:   "publish finished outfit conflicts",
			method: http.MethodPost,
			pathID: outfitID.String(),
			form:   withItem,
			call:   func(h *handlers.OutfitHandler) http.HandlerFunc { return h.PublishDraft },
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().PublishDraft(mock.Anything, outfitID, mock.Anything).Return(service.Outfit{}, service.ErrOutfitNotDraft)
			},
			wantStatus: http.StatusConflict,
		},
		{
			name:   "delete draft",
			method: http.MethodDelete,
			pathID: outfitID.String(),
			call:   func(h *handlers.OutfitHandler) http.HandlerFunc { return h.DeleteDraft },
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().DeleteDraft(mock.Anything, outfitID).Return(nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Draft deleted"},
		},
		{
			name:   "delete finished outfit as draft is not found",
			method: http.MethodDelete,
			pathID: outfitID.String(),
			call:   func(h *handlers.OutfitHandler) http.HandlerFunc { return h.DeleteDraft },
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.EXPECT().DeleteDraft(mock.Anything, outfitID).Return(service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(t, tt.method, "/outfits", strings.NewReader(tt.form.Encode()), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			tt.call(handler)(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for k, v := range tt.wantHeader {
				assert.Equal(t, v, w.Header().Get(k))
			}
			for _, want := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), want)
			}
			if tt.wantEmptyBody {
				assert.Empty(t, w.Body.String())
			}
		})
	}
}

func TestUnitShowOutfitDrafts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		drafts     []service.Outfit
		err        error
		wantStatus int
		wantInBody []string
	}{
		{name: "lists drafts", drafts: []service.Outfit{{ID: uuid.Must(uuid.NewV7()), IsDraft: true}}, wantStatus: http.StatusOK, wantInBody: []string{"Untitled draft", "1 drafts"}},
		{name: "error", err: assert.AnError, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, weather := setupOutfitMockTest(t)
			svc.EXPECT().ListDraftOutfits(mock.Anything, int32(50)).Return(tt.drafts, tt.err)
			weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil).Maybe()

			req := authedRequest(t, http.MethodGet, "/outfits?tab=drafts", nil, uuid.Must(uuid.NewV7()))
			w := httptest.NewRecorder()
			handler.ShowOutfits(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, want := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), want)
			}
		})
	}
}
