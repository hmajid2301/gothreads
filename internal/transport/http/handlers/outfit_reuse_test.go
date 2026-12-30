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
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/handlers"
)

func TestUnitOutfitBuilderReuseSave(t *testing.T) {
	t.Parallel()

	userID := uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000001")
	itemID := uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000002")
	originalID := uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000003")
	newID := uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000004")

	for _, tc := range []struct {
		name          string
		publish       bool
		allow         string
		day           string
		planningError error
		wantDuplicate bool
		wantRedirect  string
		wantFlash     flash.Kind
	}{
		{name: "create reuses", wantRedirect: fmt.Sprintf("/outfits/%s", originalID), wantFlash: "outfit_reused"},
		{name: "publish reuses and plans", publish: true, day: "2030-10-12", wantRedirect: "/calendar?date=2030-10-12", wantFlash: "outfit_reused_planned"},
		{name: "failed plan still opens original", day: "2030-10-12", planningError: assert.AnError, wantRedirect: fmt.Sprintf("/outfits/%s", originalID), wantFlash: "outfit_reused_plan_failed"},
		{name: "create explicitly allows copy", allow: "true", wantDuplicate: true, wantRedirect: fmt.Sprintf("/outfits/%s", newID)},
		{name: "publish explicitly allows copy", publish: true, allow: "true", wantDuplicate: true, wantRedirect: fmt.Sprintf("/outfits/%s", newID)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			h, svc, _, planner := setupOutfitPlanTest(t)
			in := service.CreateOutfitInput{
				Name: "Copy name", Description: "A weekday look", Tags: []string{"work"}, Seasons: []string{"autumn"},
				ItemIDs: []uuid.UUID{itemID}, AllowDuplicate: tc.wantDuplicate,
			}
			result := service.Outfit{ID: originalID, Name: "Original Oxford", Reused: true}
			if tc.wantDuplicate {
				result = service.Outfit{ID: newID, Name: in.Name}
			}
			handle := (*handlers.OutfitHandler).CreateOutfit
			path := "/outfits"
			if tc.publish {
				handle = (*handlers.OutfitHandler).PublishDraft
				path = fmt.Sprintf("/outfits/%s/publish", newID)
				svc.EXPECT().PublishDraft(mock.Anything, newID, in).Return(result, nil).Once()
			} else {
				svc.EXPECT().CreateOutfit(mock.Anything, userID, in).Return(result, nil).Once()
			}
			if tc.day != "" {
				planner.EXPECT().SetEntry(mock.Anything, mock.MatchedBy(func(in service.CalendarSetEntryInput) bool {
					return in.OutfitID == originalID && in.Ref.Day.Format("2006-01-02") == tc.day && in.Append
				})).Return(service.OutfitDay{}, tc.planningError).Once()
			}
			form := url.Values{
				"name": {"Copy name"}, "description": {"A weekday look"}, "tags": {"work"}, "seasons": {"autumn"},
				"item_ids": {itemID.String()}, "allow_duplicate": {tc.allow}, "planned_on": {tc.day},
			}
			req := authedRequest(t, http.MethodPost, path, strings.NewReader(form.Encode()), userID)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetPathValue("id", newID.String())
			w := httptest.NewRecorder()

			handle(h, w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, tc.wantRedirect, w.Header().Get("HX-Redirect"))
			cookies := w.Result().Cookies()
			if tc.wantFlash == "" {
				assert.Empty(t, cookies)
				return
			}
			require.Len(t, cookies, 1)
			assert.Equal(t, flash.CookieName, cookies[0].Name)
			msg, err := flash.Decode(cookies[0].Value)
			require.NoError(t, err)
			assert.Equal(t, tc.wantFlash, msg.Kind)
			if tc.day != "" && tc.planningError == nil {
				assert.Equal(t, []uuid.UUID{originalID}, msg.IDs)
			}
		})
	}
}
