package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitFitHandler(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	checkID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Rust Bomber Jacket", Category: "Outerwear"}
	rated := item
	rated.Fit = service.ItemFit{Level: service.FitWell, SetBy: service.FitSetByYou}
	done := service.FitCheck{ID: checkID, ItemID: itemID, Status: "done", Level: service.FitBadly, Verdict: "Too tight"}

	tests := []struct {
		name       string
		method     string
		path       string
		call       func(h *handlers.FitHandler) http.HandlerFunc
		values     map[string]string
		body       string
		setup      func(svc *mocks.MockFitService)
		wantStatus int
		wantHeader map[string]string
		wantInBody []string
	}{
		{
			name:   "set level renders the fit tab",
			method: http.MethodPut,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.SetLevel },
			values: map[string]string{"id": itemID.String()},
			body:   `{"level":4}`,
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().SetLevel(mock.Anything, itemID, service.FitWell).Return(rated, nil)
				svc.EXPECT().ItemFitView(mock.Anything, itemID).Return(service.ItemFitView{Item: rated, RuleCount: 5}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Fits well", "Set by you"},
		},
		{
			name:   "set level accepts a string from json-enc",
			method: http.MethodPut,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.SetLevel },
			values: map[string]string{"id": itemID.String()},
			body:   `{"level":"0"}`,
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().SetLevel(mock.Anything, itemID, service.FitNone).Return(item, nil)
				svc.EXPECT().ItemFitView(mock.Anything, itemID).Return(service.ItemFitView{Item: item}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{name: "set level out of range", method: http.MethodPut, call: func(h *handlers.FitHandler) http.HandlerFunc { return h.SetLevel }, values: map[string]string{"id": itemID.String()}, body: `{"level":6}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"level"}},
		{name: "set level bad item id", method: http.MethodPut, call: func(h *handlers.FitHandler) http.HandlerFunc { return h.SetLevel }, values: map[string]string{"id": "nope"}, body: `{"level":3}`, wantStatus: http.StatusBadRequest},
		{
			name:   "set level missing item",
			method: http.MethodPut,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.SetLevel },
			values: map[string]string{"id": itemID.String()},
			body:   `{"level":3}`,
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().SetLevel(mock.Anything, itemID, service.FitWearable).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Item not found"},
		},
		{
			name:   "start check redirects to the check page",
			method: http.MethodPost,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.StartCheck },
			values: map[string]string{"id": itemID.String()},
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().StartCheck(mock.Anything, userID, itemID).Return(service.FitCheck{ID: checkID, Status: "pending"}, nil)
			},
			wantStatus: http.StatusNoContent,
			wantHeader: map[string]string{"HX-Redirect": fmt.Sprintf("/items/%s/fit/checks/%s", itemID, checkID)},
		},
		{
			name:   "start check without photos",
			method: http.MethodPost,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.StartCheck },
			values: map[string]string{"id": itemID.String()},
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().StartCheck(mock.Anything, userID, itemID).Return(service.FitCheck{}, service.ErrFitPhotosRequired)
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantInBody: []string{"Add at least one fit photo first"},
		},
		{
			name:   "show check",
			method: http.MethodGet,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.ShowCheck },
			values: map[string]string{"id": itemID.String(), "checkID": checkID.String()},
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().GetCheck(mock.Anything, itemID, checkID).Return(done, nil)
				svc.EXPECT().ItemFitView(mock.Anything, itemID).Return(service.ItemFitView{Item: rated}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Too tight", "Was: Fits well", "Save fit"},
		},
		{
			name:   "show missing check",
			method: http.MethodGet,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.ShowCheck },
			values: map[string]string{"id": itemID.String(), "checkID": checkID.String()},
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().GetCheck(mock.Anything, itemID, checkID).Return(service.FitCheck{}, service.ErrFitCheckNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:   "save check",
			method: http.MethodPost,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.SaveCheck },
			values: map[string]string{"id": itemID.String(), "checkID": checkID.String()},
			body:   `{"level":"3"}`,
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().SaveCheck(mock.Anything, service.SaveCheckInput{ItemID: itemID, CheckID: checkID, Level: service.FitWearable}).Return(item, nil)
			},
			wantStatus: http.StatusNoContent,
			wantHeader: map[string]string{"HX-Redirect": fmt.Sprintf("/items/%s?tab=fit", itemID)},
		},
		{name: "save check needs a level", method: http.MethodPost, call: func(h *handlers.FitHandler) http.HandlerFunc { return h.SaveCheck }, values: map[string]string{"id": itemID.String(), "checkID": checkID.String()}, body: `{"level":0}`, wantStatus: http.StatusBadRequest},
		{
			name:   "save already saved",
			method: http.MethodPost,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.SaveCheck },
			values: map[string]string{"id": itemID.String(), "checkID": checkID.String()},
			body:   `{"level":2}`,
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().SaveCheck(mock.Anything, mock.Anything).Return(service.Item{}, service.ErrFitCheckState)
			},
			wantStatus: http.StatusConflict,
			wantInBody: []string{"This check was already saved or discarded"},
		},
		{
			name:   "discard",
			method: http.MethodPost,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.DiscardCheck },
			values: map[string]string{"id": itemID.String(), "checkID": checkID.String()},
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().DiscardCheck(mock.Anything, itemID, checkID).Return(nil)
			},
			wantStatus: http.StatusNoContent,
			wantHeader: map[string]string{"HX-Redirect": fmt.Sprintf("/items/%s?tab=fit", itemID)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockFitService(t)
			if tt.setup != nil {
				tt.setup(svc)
			}
			h := handlers.NewFitHandler(handlers.NewFitHandlerInput{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Service: svc, Validate: httptransport.NewRequestValidator()})

			var body io.Reader
			if tt.body != "" {
				body = strings.NewReader(tt.body)
			}
			req := authedRequest(t, tt.method, "/fit", body, userID)
			for k, v := range tt.values {
				req.SetPathValue(k, v)
			}
			w := httptest.NewRecorder()
			tt.call(h)(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, w.Body.String())
			for k, v := range tt.wantHeader {
				assert.Equal(t, v, w.Header().Get(k))
			}
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitItemTabs(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Rust Bomber Jacket", Category: "Outerwear"}

	tests := []struct {
		name       string
		target     string
		htmxTarget string
		withFit    bool
		wantInBody []string
		notInBody  []string
	}{
		{name: "overview by default", target: "/items/x", wantInBody: []string{"<!doctype html>", ">Details<", `aria-label="Item sections"`}},
		{name: "fit tab full page", target: "/items/x?tab=fit", withFit: true, wantInBody: []string{"<!doctype html>", "5 Outerwear fit rules"}, notInBody: []string{">Details<"}},
		{name: "fit tab panel only", target: "/items/x?tab=fit", htmxTarget: "item-tab", withFit: true, wantInBody: []string{"5 Outerwear fit rules"}, notInBody: []string{"<!doctype html>", "Item sections"}},
		{name: "wear tab panel only", target: "/items/x?tab=wear", htmxTarget: "item-tab", wantInBody: []string{fmt.Sprintf(`hx-get="/items/%s/wears"`, itemID)}, notInBody: []string{"<!doctype html>"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			items := mocks.NewMockItemService(t)
			items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
			fit := mocks.NewMockFitService(t)
			if tt.withFit {
				fit.EXPECT().ItemFitView(mock.Anything, itemID).Return(service.ItemFitView{Item: item, RuleCount: 5}, nil)
			}
			h := handlers.NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), items).WithFit(fit)

			req := authedRequest(t, http.MethodGet, tt.target, nil, userID)
			req.SetPathValue("id", itemID.String())
			if tt.htmxTarget != "" {
				req.Header.Set("HX-Request", "true")
				req.Header.Set("HX-Target", tt.htmxTarget)
			}
			w := httptest.NewRecorder()
			h.GetItem(w, req)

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
