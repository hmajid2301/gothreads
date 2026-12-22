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
	"gothreads/internal/service/carelabel"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitItemHandler_SuggestCareIcons(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	photo := "/images/items/u/label.png"
	current := url.Values{
		"care_present": {"1"}, "care_kind": {"dry_clean"}, "care_text": {"Dry clean"},
		"care_temp": {""}, "care_heat": {""}, "care_shade": {"false"},
	}
	suggested := []carelabel.Instruction{{Kind: carelabel.HandWash, Text: "Hand wash cold"}}

	tests := []struct {
		name       string
		pathID     string
		form       url.Values
		setup      func(*mocks.MockItemService)
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name:   "returns the care field with the new rows and the old rows for undo",
			pathID: itemID.String(),
			form:   withValues(current, url.Values{"care_notes": {"Hand wash cold"}}),
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestCareIcons(mock.Anything, service.SuggestCareIconsInput{ItemID: itemID, Notes: "Hand wash cold"}).Return(suggested, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="care-field"`, "Hand wash cold", "Filled from your care notes", "Undo", "Dry clean"},
			notInBody:  []string{"<html"},
		},
		{
			name:   "photo is passed through",
			pathID: itemID.String(),
			form:   url.Values{"care_photo": {photo}},
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestCareIcons(mock.Anything, service.SuggestCareIconsInput{ItemID: itemID, Photo: photo}).Return(suggested, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Filled from the care label photo"},
			notInBody:  []string{"Undo"},
		},
		{name: "bad id", pathID: "nope", wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid item ID"}},
		{name: "photo outside the image store", pathID: itemID.String(), form: url.Values{"care_photo": {"https://evil.test/x.png"}}, wantStatus: http.StatusBadRequest},
		{
			name:       "broken current rows",
			pathID:     itemID.String(),
			form:       url.Values{"care_present": {"1"}, "care_kind": {"bogus"}, "care_text": {"x"}, "care_temp": {""}, "care_heat": {""}, "care_shade": {"false"}, "care_notes": {"Hand wash"}},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Check the care instructions"},
		},
		{
			name:   "nothing to read",
			pathID: itemID.String(),
			form:   url.Values{},
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestCareIcons(mock.Anything, service.SuggestCareIconsInput{ItemID: itemID}).Return(nil, service.ErrCareIconsNoSource)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Add care notes or pick a care label photo first"},
		},
		{
			name:   "ai found nothing",
			pathID: itemID.String(),
			form:   url.Values{"care_notes": {"Lovely"}},
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestCareIcons(mock.Anything, service.SuggestCareIconsInput{ItemID: itemID, Notes: "Lovely"}).Return(nil, service.ErrCareIconsNotFound)
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantInBody: []string{"Couldn&#39;t find any care instructions"},
		},
		{
			name:   "not found",
			pathID: itemID.String(),
			form:   url.Values{"care_notes": {"Hand wash"}},
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestCareIcons(mock.Anything, mock.Anything).Return(nil, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Item not found"},
		},
		{
			name:   "ai unavailable",
			pathID: itemID.String(),
			form:   url.Values{"care_notes": {"Hand wash"}},
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().SuggestCareIcons(mock.Anything, mock.Anything).Return(nil, service.ErrCareUnavailable)
			},
			wantStatus: http.StatusBadGateway,
			wantInBody: []string{"Couldn&#39;t read the care instructions right now"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.setup != nil {
				tt.setup(svc)
			}
			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/items/%s/care-icons", tt.pathID), strings.NewReader(tt.form.Encode()), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.SuggestCareIcons(w, req)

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

func withValues(a, b url.Values) url.Values {
	out := url.Values{}
	for _, v := range []url.Values{a, b} {
		for k, vals := range v {
			out[k] = append(out[k], vals...)
		}
	}
	return out
}
