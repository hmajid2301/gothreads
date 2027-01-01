package handlers_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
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
			wantInBody: []string{"Fits well", "Set by you", `id="item-fit-row" hx-swap-oob="true"`, `id="item-chips" hx-swap-oob="true"`, `href="#fit"`},
		},
		{
			name:   "partial renders the fit panel",
			method: http.MethodGet,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.Partial },
			values: map[string]string{"id": itemID.String()},
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().ItemFitView(mock.Anything, itemID).Return(service.ItemFitView{Item: rated, RuleCount: 5}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"5 Outerwear fit rules", "Set by you", `hx-target="#item-fit-details"`},
		},
		{
			name:   "partial for a missing item",
			method: http.MethodGet,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.Partial },
			values: map[string]string{"id": itemID.String()},
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().ItemFitView(mock.Anything, itemID).Return(service.ItemFitView{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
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
			name:   "start check with an unknown commit still redirects to the check page",
			method: http.MethodPost,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.StartCheck },
			values: map[string]string{"id": itemID.String()},
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().StartCheck(mock.Anything, userID, itemID).Return(service.FitCheck{ID: checkID, ItemID: itemID}, service.ErrJobDispatchCommitUnknown)
			},
			wantStatus: http.StatusNoContent,
			wantHeader: map[string]string{"HX-Redirect": fmt.Sprintf("/items/%s/fit/checks/%s", itemID, checkID)},
		},
		{
			name:   "start check rollback asks to try again",
			method: http.MethodPost,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.StartCheck },
			values: map[string]string{"id": itemID.String()},
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().StartCheck(mock.Anything, userID, itemID).Return(service.FitCheck{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Couldn&#39;t start the fit check. Try again."},
		},
		{
			name:   "save check with an unknown commit asks to retry",
			method: http.MethodPost,
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.SaveCheck },
			values: map[string]string{"id": itemID.String(), "checkID": checkID.String()},
			body:   `{"level":"3"}`,
			setup: func(svc *mocks.MockFitService) {
				svc.EXPECT().SaveCheck(mock.Anything, service.SaveCheckInput{ItemID: itemID, CheckID: checkID, Level: service.FitWearable}).Return(service.Item{}, service.ErrFitSaveCommitUnknown)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Couldn&#39;t confirm the save. Try again."},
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
			wantInBody: []string{"Fit check not found", fmt.Sprintf(`href="/items/%s#fit"`, itemID)},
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
			wantHeader: map[string]string{"HX-Redirect": fmt.Sprintf("/items/%s#fit", itemID)},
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
			wantHeader: map[string]string{"HX-Redirect": fmt.Sprintf("/items/%s#fit", itemID)},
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
	item := service.Item{ID: itemID, Name: "Rust Bomber Jacket", Category: "Outerwear", Fit: service.ItemFit{Level: service.FitWell}}
	check := service.FitCheck{ID: uuid.Must(uuid.NewV7()), Tip: "Sleeves a touch long", CreatedAt: time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)}
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name         string
		target       string
		htmxTarget   string
		check        *service.FitCheck
		checkErr     error
		skipCheck    bool
		wantStatus   int
		wantLocation string
		wantInBody   []string
		notInBody    []string
	}{
		{name: "old wear tab redirects to history", target: "/items/x?tab=wear", wantStatus: http.StatusFound, wantLocation: fmt.Sprintf("/items/%s?tab=history", itemID)},
		{name: "old fit tab redirects to the fit section", target: "/items/x?tab=fit", wantStatus: http.StatusFound, wantLocation: fmt.Sprintf("/items/%s#fit", itemID)},
		{name: "old repairs tab redirects to care and repairs", target: "/items/x?tab=repairs", wantStatus: http.StatusFound, wantLocation: fmt.Sprintf("/items/%s#care-repairs", itemID)},
		{
			name: "overview by default with fit and care sections", target: "/items/x", check: &check, wantStatus: http.StatusOK,
			wantInBody: []string{
				"<!doctype html>", ">Details<", `aria-label="Item sections"`, `id="fit"`, `id="care-repairs"`,
				fmt.Sprintf(`hx-get="/items/%s/fit"`, itemID), `hx-trigger="toggle once from:closest details"`, "Fit details",
				fmt.Sprintf(`hx-get="/items/%s/repairs"`, itemID), `hx-trigger="revealed"`,
				"Fits well</span>", ">checked 3 Nov · Sleeves a touch long</p>", "Re-check",
			},
		},
		{
			name: "no fit check yet", target: "/items/x", checkErr: service.ErrFitCheckNotFound, wantStatus: http.StatusOK,
			wantInBody: []string{fmt.Sprintf(`href="/items/%s/fit/photos"`, itemID), ">Add fit photos<"},
			notInBody:  []string{"Re-check", "checked "},
		},
		{
			name: "fit check failure still renders the page", target: "/items/x", checkErr: errors.New("db down"), wantStatus: http.StatusOK,
			wantInBody: []string{"Rust Bomber Jacket", ">Add fit photos<"},
			notInBody:  []string{"Re-check"},
		},
		{
			name: "history panel only", target: "/items/x?tab=history", htmxTarget: "item-tab", skipCheck: true, wantStatus: http.StatusOK,
			wantInBody: []string{fmt.Sprintf(`hx-get="/items/%s/wears"`, itemID), `id="item-tabs" hx-swap-oob="true"`},
			notInBody:  []string{"<!doctype html>", `id="fit"`},
		},
		{
			name: "history keeps a month of this year", target: fmt.Sprintf("/items/x?tab=history&month=%s", now.Format("2006-01")),
			htmxTarget: "item-tab", skipCheck: true, wantStatus: http.StatusOK,
			wantInBody: []string{fmt.Sprintf(`name="month" value="%s"`, now.Format("2006-01"))},
		},
		{
			name: "history drops a month outside this year", target: "/items/x?tab=history&month=2020-01", htmxTarget: "item-tab", skipCheck: true, wantStatus: http.StatusOK,
			wantInBody: []string{`name="month" value=""`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			items := mocks.NewMockItemService(t)
			fit := mocks.NewMockFitService(t)
			if tt.wantStatus != http.StatusFound {
				items.EXPECT().ActiveCopies(mock.Anything, mock.Anything).Return(nil, nil)
				items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				allowPendingPhotos(items, itemID)
				var found service.FitCheck
				if tt.check != nil {
					found = *tt.check
				}
				if !tt.skipCheck {
					fit.EXPECT().LatestFitCheck(mock.Anything, itemID).Return(found, tt.checkErr)
				}
			}
			h := handlers.NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), items).WithFit(fit)

			req := authedRequest(t, http.MethodGet, tt.target, nil, userID)
			req = req.WithContext(clock.WithNow(req.Context(), now))
			req.SetPathValue("id", itemID.String())
			if tt.htmxTarget != "" {
				req.Header.Set("HX-Request", "true")
				req.Header.Set("HX-Target", tt.htmxTarget)
			}
			w := httptest.NewRecorder()
			h.GetItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantLocation, w.Header().Get("Location"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitFitPhotoAndRuleHandlers(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	ruleID := uuid.Must(uuid.NewV7())
	guideID := uuid.Must(uuid.NewV7())
	jobID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Rust Bomber Jacket", Category: "Outerwear"}
	rules := []service.FitRule{{ID: ruleID, Name: "Collar", Rule: "Sits flat"}}
	photo := testPNGBytes

	expectRulesPage := func(svc *mocks.MockFitService, items *mocks.MockItemService, withItem bool) {
		svc.EXPECT().ListRules(mock.Anything, "Outerwear").Return(rules, nil)
		want := uuid.Nil
		if withItem {
			items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
			want = itemID
		}
		svc.EXPECT().ListGuides(mock.Anything, "Outerwear", want).Return(nil, nil)
	}

	tests := []struct {
		name       string
		method     string
		target     string
		call       func(h *handlers.FitHandler) http.HandlerFunc
		values     map[string]string
		body       string
		file       []byte
		setup      func(svc *mocks.MockFitService, items *mocks.MockItemService)
		wantStatus int
		wantInBody []string
	}{
		{
			name: "photos page", method: http.MethodGet, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.ShowPhotos },
			values: map[string]string{"id": itemID.String()},
			setup: func(svc *mocks.MockFitService, _ *mocks.MockItemService) {
				svc.EXPECT().ItemFitView(mock.Anything, itemID).Return(service.ItemFitView{Item: item}, nil)
			},
			wantStatus: http.StatusOK, wantInBody: []string{"0 of 5 poses", "<!doctype html>"},
		},
		{
			name: "upload a pose", method: http.MethodPost, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.UploadPhoto },
			values: map[string]string{"id": itemID.String(), "pose": "arms_up"},
			file:   photo,
			setup: func(svc *mocks.MockFitService, _ *mocks.MockItemService) {
				svc.EXPECT().UploadFitPhoto(mock.Anything, service.UploadFitPhotoInput{UserID: userID, ItemID: itemID, Pose: service.FitPoseArmsUp, ImageData: photo}).Return(service.FitPhoto{}, nil)
				svc.EXPECT().ItemFitView(mock.Anything, itemID).Return(service.ItemFitView{Item: item, Photos: []service.FitPhoto{{Pose: service.FitPoseArmsUp, ImageURL: "/images/a.png"}}}, nil)
			},
			wantStatus: http.StatusOK, wantInBody: []string{"1 of 5 poses", `id="fit-photos"`},
		},
		{
			name: "unknown pose", method: http.MethodPost, target: "/x",
			call:       func(h *handlers.FitHandler) http.HandlerFunc { return h.UploadPhoto },
			values:     map[string]string{"id": itemID.String(), "pose": "handstand"},
			file:       photo,
			wantStatus: http.StatusNotFound,
		},
		{
			name: "remove a pose", method: http.MethodDelete, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.DeletePhoto },
			values: map[string]string{"id": itemID.String(), "pose": "front"},
			setup: func(svc *mocks.MockFitService, _ *mocks.MockItemService) {
				svc.EXPECT().DeleteFitPhoto(mock.Anything, itemID, service.FitPoseFront).Return(nil)
				svc.EXPECT().ItemFitView(mock.Anything, itemID).Return(service.ItemFitView{Item: item}, nil)
			},
			wantStatus: http.StatusOK, wantInBody: []string{"0 of 5 poses"},
		},
		{
			name: "rules page for an item", method: http.MethodGet, target: "/fit/rules/Outerwear?item=" + itemID.String(),
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.ShowRules },
			values: map[string]string{"category": "Outerwear"},
			setup: func(svc *mocks.MockFitService, items *mocks.MockItemService) {
				expectRulesPage(svc, items, true)
			},
			wantStatus: http.StatusOK, wantInBody: []string{"What the check looks for · Outerwear", "Only for Rust Bomber Jacket"},
		},
		{
			name: "unknown category", method: http.MethodGet, target: "/x",
			call:       func(h *handlers.FitHandler) http.HandlerFunc { return h.ShowRules },
			values:     map[string]string{"category": "Hats"},
			wantStatus: http.StatusNotFound,
		},
		{
			name: "add rule", method: http.MethodPost, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.AddRule },
			values: map[string]string{"category": "Outerwear"},
			body:   fmt.Sprintf(`{"name":"Collar","rule":"Sits flat","item_id":%q}`, itemID),
			setup: func(svc *mocks.MockFitService, items *mocks.MockItemService) {
				svc.EXPECT().AddRule(mock.Anything, "Outerwear", service.FitRule{Name: "Collar", Rule: "Sits flat"}).Return(rules, nil)
				expectRulesPage(svc, items, true)
			},
			wantStatus: http.StatusOK, wantInBody: []string{`id="fit-rules"`, "Collar"},
		},
		{
			name: "add rule too long", method: http.MethodPost, target: "/x",
			call:       func(h *handlers.FitHandler) http.HandlerFunc { return h.AddRule },
			values:     map[string]string{"category": "Outerwear"},
			body:       `{"name":"` + strings.Repeat("n", 33) + `","rule":"x"}`,
			wantStatus: http.StatusBadRequest, wantInBody: []string{"name"},
		},
		{
			name: "accept suggestion links the guide", method: http.MethodPost, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.AcceptRule },
			values: map[string]string{"category": "Outerwear"},
			body:   fmt.Sprintf(`{"name":"Length","rule":"Below the hip","guide_id":%q,"item_id":""}`, guideID),
			setup: func(svc *mocks.MockFitService, items *mocks.MockItemService) {
				svc.EXPECT().AddRule(mock.Anything, "Outerwear", service.FitRule{Name: "Length", Rule: "Below the hip", GuideID: guideID}).Return(rules, nil)
				expectRulesPage(svc, items, false)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "update rule", method: http.MethodPut, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.UpdateRule },
			values: map[string]string{"category": "Outerwear", "ruleID": ruleID.String()},
			body:   `{"name":"Collar","rule":"Lies flat"}`,
			setup: func(svc *mocks.MockFitService, items *mocks.MockItemService) {
				svc.EXPECT().UpdateRule(mock.Anything, service.UpdateRuleInput{Category: "Outerwear", ID: ruleID, Name: "Collar", Rule: "Lies flat"}).Return(rules, nil)
				expectRulesPage(svc, items, false)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "move rule", method: http.MethodPost, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.MoveRule },
			values: map[string]string{"category": "Outerwear", "ruleID": ruleID.String()},
			body:   `{"delta":-1}`,
			setup: func(svc *mocks.MockFitService, items *mocks.MockItemService) {
				svc.EXPECT().MoveRule(mock.Anything, service.MoveRuleInput{Category: "Outerwear", ID: ruleID, Delta: -1}).Return(rules, nil)
				expectRulesPage(svc, items, false)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "move rule bad delta", method: http.MethodPost, target: "/x",
			call:       func(h *handlers.FitHandler) http.HandlerFunc { return h.MoveRule },
			values:     map[string]string{"category": "Outerwear", "ruleID": ruleID.String()},
			body:       `{"delta":3}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "delete rule", method: http.MethodDelete, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.DeleteRule },
			values: map[string]string{"category": "Outerwear", "ruleID": ruleID.String()},
			body:   fmt.Sprintf(`{"item_id":%q}`, itemID),
			setup: func(svc *mocks.MockFitService, items *mocks.MockItemService) {
				svc.EXPECT().DeleteRule(mock.Anything, "Outerwear", ruleID).Return(rules, nil)
				expectRulesPage(svc, items, true)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "update a stale rule returns the fresh list", method: http.MethodPut, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.UpdateRule },
			values: map[string]string{"category": "Outerwear", "ruleID": ruleID.String()},
			body:   `{"name":"Collar","rule":"Lies flat"}`,
			setup: func(svc *mocks.MockFitService, items *mocks.MockItemService) {
				svc.EXPECT().UpdateRule(mock.Anything, mock.Anything).Return(nil, service.ErrFitRuleNotFound)
				expectRulesPage(svc, items, false)
			},
			wantStatus: http.StatusConflict, wantInBody: []string{`id="fit-rules"`, "Collar", "That rule changed in another tab"},
		},
		{
			name: "move a stale rule returns the fresh list", method: http.MethodPost, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.MoveRule },
			values: map[string]string{"category": "Outerwear", "ruleID": ruleID.String()},
			body:   `{"delta":1}`,
			setup: func(svc *mocks.MockFitService, items *mocks.MockItemService) {
				svc.EXPECT().MoveRule(mock.Anything, mock.Anything).Return(nil, service.ErrFitRuleNotFound)
				expectRulesPage(svc, items, false)
			},
			wantStatus: http.StatusConflict, wantInBody: []string{`id="fit-rules"`, "That rule changed in another tab"},
		},
		{
			name: "delete a stale rule returns the fresh list", method: http.MethodDelete, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.DeleteRule },
			values: map[string]string{"category": "Outerwear", "ruleID": ruleID.String()},
			setup: func(svc *mocks.MockFitService, items *mocks.MockItemService) {
				svc.EXPECT().DeleteRule(mock.Anything, "Outerwear", ruleID).Return(nil, service.ErrFitRuleNotFound)
				expectRulesPage(svc, items, false)
			},
			wantStatus: http.StatusConflict, wantInBody: []string{`id="fit-rules"`, "That rule changed in another tab"},
		},
		{
			name: "add link guide", method: http.MethodPost, target: "/x",
			call: func(h *handlers.FitHandler) http.HandlerFunc { return h.AddLinkGuide },
			body: fmt.Sprintf(`{"category":"Outerwear","url":"https://example.com/fit","item_id":%q}`, itemID),
			setup: func(svc *mocks.MockFitService, items *mocks.MockItemService) {
				svc.EXPECT().AddLinkGuide(mock.Anything, service.AddLinkGuideInput{Category: "Outerwear", ItemID: itemID, URL: "https://example.com/fit"}).Return(service.FitGuide{}, nil)
				expectRulesPage(svc, items, true)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "add link guide unreadable", method: http.MethodPost, target: "/x",
			call: func(h *handlers.FitHandler) http.HandlerFunc { return h.AddLinkGuide },
			body: `{"category":"Outerwear","url":"https://example.com/fit"}`,
			setup: func(svc *mocks.MockFitService, _ *mocks.MockItemService) {
				svc.EXPECT().AddLinkGuide(mock.Anything, mock.Anything).Return(service.FitGuide{}, service.ErrFitGuideUnreadable)
			},
			wantStatus: http.StatusUnprocessableEntity, wantInBody: []string{"Couldn&#39;t read that page"},
		},
		{
			name: "add link guide bad url", method: http.MethodPost, target: "/x",
			call:       func(h *handlers.FitHandler) http.HandlerFunc { return h.AddLinkGuide },
			body:       `{"category":"Outerwear","url":"not a url"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "add link guide bad category", method: http.MethodPost, target: "/x",
			call:       func(h *handlers.FitHandler) http.HandlerFunc { return h.AddLinkGuide },
			body:       `{"category":"Hats","url":"https://example.com"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "delete guide", method: http.MethodDelete, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.DeleteGuide },
			values: map[string]string{"guideID": guideID.String()},
			body:   `{"category":"Outerwear"}`,
			setup: func(svc *mocks.MockFitService, items *mocks.MockItemService) {
				svc.EXPECT().DeleteGuide(mock.Anything, guideID).Return(nil)
				expectRulesPage(svc, items, false)
			},
			wantStatus: http.StatusOK,
		},
		{
			name: "suggest rules starts a job", method: http.MethodPost, target: "/x",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.SuggestRules },
			values: map[string]string{"guideID": guideID.String()},
			body:   `{"category":"Outerwear"}`,
			setup: func(svc *mocks.MockFitService, _ *mocks.MockItemService) {
				svc.EXPECT().StartRuleSuggestions(mock.Anything, userID, guideID).Return(jobID, nil)
			},
			wantStatus: http.StatusOK, wantInBody: []string{"Reading the guide…", jobID.String()},
		},
		{
			name: "suggestions ready", method: http.MethodGet, target: "/x?category=Outerwear&item_id=",
			call:   func(h *handlers.FitHandler) http.HandlerFunc { return h.RuleSuggestions },
			values: map[string]string{"guideID": guideID.String(), "jobID": jobID.String()},
			setup: func(svc *mocks.MockFitService, _ *mocks.MockItemService) {
				svc.EXPECT().RuleSuggestions(mock.Anything, userID, jobID).Return(service.JobStatusCompleted, []ai.FitRuleSuggestion{{Name: "Length", Rule: "Below the hip"}}, nil)
			},
			wantStatus: http.StatusOK, wantInBody: []string{"Below the hip", `hx-post="/fit/rules/Outerwear/accept"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockFitService(t)
			items := mocks.NewMockItemService(t)
			if tt.setup != nil {
				tt.setup(svc, items)
			}
			h := handlers.NewFitHandler(handlers.NewFitHandlerInput{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Service: svc, Items: items, Validate: httptransport.NewRequestValidator()})

			var body io.Reader
			contentType := ""
			switch {
			case tt.file != nil:
				var buf bytes.Buffer
				writer := multipart.NewWriter(&buf)
				part, err := writer.CreateFormFile("image", "pose.png")
				require.NoError(t, err)
				_, err = part.Write(tt.file)
				require.NoError(t, err)
				require.NoError(t, writer.Close())
				body, contentType = &buf, writer.FormDataContentType()
			case tt.body != "":
				body = strings.NewReader(tt.body)
			}
			req := authedRequest(t, tt.method, tt.target, body, userID)
			if contentType != "" {
				req.Header.Set("Content-Type", contentType)
			}
			for k, v := range tt.values {
				req.SetPathValue(k, v)
			}
			w := httptest.NewRecorder()
			tt.call(h)(w, req)

			assert.Equal(t, tt.wantStatus, w.Code, w.Body.String())
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			if tt.wantStatus == http.StatusConflict {
				assert.Empty(t, w.Header().Get("HX-Reswap"), "the fresh list must swap in")
			}
		})
	}
}

func TestUnitGetItemSentence(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Navy Overshirt", Category: "Outerwear", WearCount: 2}
	wears := []service.WearEvent{{WornOn: time.Date(2025, 3, 2, 0, 0, 0, 0, time.UTC)}, {WornOn: time.Date(2025, 4, 9, 0, 0, 0, 0, time.UTC)}}

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantInBody string
	}{
		{name: "first and last wear fill the sentence", wantStatus: http.StatusOK, wantInBody: "</span> since March 2025, most recently on 9 Apr 2025."},
		{name: "a wear failure fails the page", err: errors.New("db down"), wantStatus: http.StatusInternalServerError, wantInBody: "Failed to get item"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			items := mocks.NewMockItemService(t)
			items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
			items.EXPECT().ActiveCopies(mock.Anything, mock.Anything).Return(nil, nil)
			allowPendingPhotos(items, itemID)
			lister := mocks.NewMockItemWearLister(t)
			lister.EXPECT().ListItemWear(mock.Anything, itemID).Return(wears, tt.err)
			h := handlers.NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), items).WithWears(lister)

			req := authedRequest(t, http.MethodGet, "/items/x", nil, userID)
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()
			h.GetItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
		})
	}
}

func TestUnitGetItemStateBanner(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	repairID := uuid.Must(uuid.NewV7())
	dropped := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	repairs := []service.Repair{
		{ID: uuid.Must(uuid.NewV7()), DoneBy: "Denim Doctor", DoneOn: &dropped},
		{ID: repairID, DoneBy: "Tailor Joe", DroppedOn: &dropped},
	}

	tests := []struct {
		name       string
		item       service.Item
		listErr    error
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name: "at repair shows the open repair", item: service.Item{ID: itemID, Name: "Navy Check Suit", AtRepair: true}, wantStatus: http.StatusOK,
			wantInBody: []string{"At Tailor Joe since 2 Dec", fmt.Sprintf(`hx-get="/repairs/%s/collect?from=item"`, repairID)},
			notInBody:  []string{"Denim Doctor"},
		},
		{name: "repair lookup failure fails the page", item: service.Item{ID: itemID, AtRepair: true}, listErr: errors.New("db down"), wantStatus: http.StatusInternalServerError},
		{
			name: "not at repair skips the lookup", item: service.Item{ID: itemID, Name: "Navy Check Suit"}, wantStatus: http.StatusOK,
			wantInBody: []string{`<div id="item-state-banner" hidden></div>`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			items := mocks.NewMockItemService(t)
			items.EXPECT().GetItem(mock.Anything, itemID).Return(tt.item, nil)
			items.EXPECT().ActiveCopies(mock.Anything, mock.Anything).Return(nil, nil)
			allowPendingPhotos(items, itemID)
			lister := mocks.NewMockItemRepairLister(t)
			if tt.item.AtRepair {
				lister.EXPECT().ListItemRepairs(mock.Anything, itemID).Return(repairs, tt.listErr)
			}
			h := handlers.NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), items).WithRepairs(lister)

			req := authedRequest(t, http.MethodGet, "/items/x", nil, userID)
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()
			h.GetItem(w, req)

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
