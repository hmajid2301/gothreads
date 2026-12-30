package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitUpdateOutfitFlashesWornDays(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	tee, jeans, boots := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	mon, tue := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	tooMany := make([]uuid.UUID, 51)
	for i := range tooMany {
		tooMany[i] = uuid.Must(uuid.NewV7())
	}

	tests := []struct {
		name      string
		edit      service.OutfitEdit
		wantFlash *flash.Message
	}{
		{
			name:      "several worn days",
			edit:      service.OutfitEdit{WornDays: []time.Time{mon, tue}, PreviousItemIDs: []uuid.UUID{tee, jeans}},
			wantFlash: &flash.Message{Kind: flash.OutfitWornDaysUpdated, IDs: []uuid.UUID{outfitID, tee, jeans}, N: 2},
		},
		{
			name:      "one worn day names it",
			edit:      service.OutfitEdit{WornDays: []time.Time{tue}, PreviousItemIDs: []uuid.UUID{tee}},
			wantFlash: &flash.Message{Kind: flash.OutfitWornDaysUpdated, IDs: []uuid.UUID{outfitID, tee}, N: 1, On: "2026-12-29"},
		},
		{name: "no worn day keeps the normal save", edit: service.OutfitEdit{PreviousItemIDs: []uuid.UUID{tee}}},
		{name: "too many previous pieces to undo", edit: service.OutfitEdit{WornDays: []time.Time{tue}, PreviousItemIDs: tooMany}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupOutfitEditTest(t)
			tt.edit.Outfit = service.Outfit{ID: outfitID, Name: "Navy Errands"}
			svc.EXPECT().EditOutfit(mock.Anything, outfitID, mock.Anything).Return(tt.edit, nil)
			body := url.Values{"name": {"Navy Errands"}, "item_ids": {tee.String(), boots.String()}}.Encode()
			req := authedRequest(t, http.MethodPut, fmt.Sprintf("/outfits/%s", outfitID), strings.NewReader(body), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetPathValue("id", outfitID.String())
			w := httptest.NewRecorder()

			handler.UpdateOutfit(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, fmt.Sprintf("/outfits/%s", outfitID), w.Header().Get("HX-Redirect"))
			got, ok := flashFrom(w)
			if tt.wantFlash == nil {
				assert.False(t, ok)
				return
			}
			assert.True(t, ok)
			assert.Equal(t, *tt.wantFlash, got)
		})
	}
}

func TestUnitUndoOutfitEdit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	tee, jeans := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	day := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	valid := fmt.Sprintf(`{"item_ids":[%q,%q]}`, tee, jeans)

	tests := []struct {
		name        string
		body        string
		restore     []uuid.UUID
		restoreErr  error
		wantStatus  int
		wantRefresh bool
		wantFlash   *flash.Message
		wantBody    string
	}{
		{name: "puts the outfit and its worn days back", body: valid, restore: []uuid.UUID{tee, jeans}, wantStatus: http.StatusOK, wantRefresh: true, wantFlash: &flash.Message{Kind: flash.OutfitEditUndone, N: 1}},
		{name: "a single piece sent as a string", body: fmt.Sprintf(`{"item_ids":%q}`, tee), restore: []uuid.UUID{tee}, wantStatus: http.StatusOK, wantRefresh: true, wantFlash: &flash.Message{Kind: flash.OutfitEditUndone, N: 1}},
		{name: "no pieces", body: `{}`, wantStatus: http.StatusBadRequest, wantBody: "item_ids is required"},
		{name: "not a uuid", body: `{"item_ids":["nope"]}`, wantStatus: http.StatusBadRequest},
		{name: "malformed body", body: `{`, wantStatus: http.StatusBadRequest},
		{name: "outfit or piece gone", body: valid, restore: []uuid.UUID{tee, jeans}, restoreErr: service.ErrOutfitNotFound, wantStatus: http.StatusNotFound, wantBody: "That outfit or one of its pieces is gone"},
		{name: "store failure", body: valid, restore: []uuid.UUID{tee, jeans}, restoreErr: assert.AnError, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupOutfitEditTest(t)
			if tt.restore != nil {
				svc.EXPECT().RestoreOutfitItems(mock.Anything, service.RestoreOutfitItemsInput{OutfitID: outfitID, ItemIDs: tt.restore}).
					Return(service.OutfitWornSync{Days: []time.Time{day}}, tt.restoreErr)
			}
			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/outfits/%s/undo-edit", outfitID), strings.NewReader(tt.body), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/json")
			req.SetPathValue("id", outfitID.String())
			w := httptest.NewRecorder()

			handler.UndoOutfitEdit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRefresh, w.Header().Get("HX-Refresh") == "true")
			assert.Contains(t, w.Body.String(), tt.wantBody)
			got, ok := flashFrom(w)
			assert.Equal(t, tt.wantFlash != nil, ok)
			if tt.wantFlash != nil {
				assert.Equal(t, *tt.wantFlash, got)
			}
		})
	}
}

func setupOutfitEditTest(t *testing.T) (*handlers.OutfitHandler, *mocks.MockOutfitService) {
	t.Helper()

	svc := mocks.NewMockOutfitService(t)
	handler := handlers.NewOutfitHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc).WithValidator(httptransport.NewRequestValidator())
	return handler, svc
}

func flashFrom(w *httptest.ResponseRecorder) (flash.Message, bool) {
	for _, c := range w.Result().Cookies() {
		if c.Name != flash.CookieName || c.Value == "" {
			continue
		}
		m, err := flash.Decode(c.Value)
		return m, err == nil
	}
	return flash.Message{}, false
}
