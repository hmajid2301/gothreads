package handlers_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
)

func TestUnitItemFavourite(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name       string
		method     string
		path       string
		want       bool
		err        error
		wantStatus int
		wantBody   []string
	}{
		{
			name: "PUT stars", method: http.MethodPut, path: itemID.String(), want: true, wantStatus: http.StatusOK,
			wantBody: []string{`aria-pressed="true"`, `hx-delete="/items/` + itemID.String() + `/favourite"`, `id="item-favourite"`},
		},
		{
			name: "DELETE unstars", method: http.MethodDelete, path: itemID.String(), want: false, wantStatus: http.StatusOK,
			wantBody: []string{`aria-pressed="false"`, `hx-put="/items/` + itemID.String() + `/favourite"`},
		},
		{name: "another user's item is not found", method: http.MethodPut, path: itemID.String(), want: true, err: service.ErrItemNotFound, wantStatus: http.StatusNotFound},
		{name: "invalid id", method: http.MethodPut, path: "nope", wantStatus: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.wantStatus != http.StatusBadRequest {
				svc.EXPECT().SetItemFavourite(mock.Anything, itemID, tt.want).Return(service.Item{ID: itemID, Favourite: tt.want}, tt.err)
			}
			req := authedRequest(t, tt.method, "/items/"+tt.path+"/favourite", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.path)
			w := httptest.NewRecorder()
			handler.SetFavourite(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitItemInWash(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name       string
		method     string
		path       string
		want       bool
		err        error
		wantStatus int
		wantBody   []string
	}{
		{
			name: "PUT puts it in the wash", method: http.MethodPut, path: itemID.String(), want: true, wantStatus: http.StatusOK,
			wantBody: []string{
				`id="item-wash" hx-swap-oob="true"`, fmt.Sprintf(`hx-post="/items/%s/wash"`, itemID), ">Mark washed<",
				`id="laundry-status" hx-swap-oob="true"`, ">In the wash<", fmt.Sprintf(`hx-delete="/items/%s/in-wash"`, itemID),
			},
		},
		{
			name: "DELETE takes it out", method: http.MethodDelete, path: itemID.String(), want: false, wantStatus: http.StatusOK,
			wantBody: []string{`id="item-wash" hx-swap-oob="true"`, fmt.Sprintf(`hx-put="/items/%s/in-wash"`, itemID), ">Put in wash<", "Clean · 3 wears left"},
		},
		{name: "another user's item is not found", method: http.MethodPut, path: itemID.String(), want: true, err: service.ErrItemNotFound, wantStatus: http.StatusNotFound},
		{name: "invalid id", method: http.MethodPut, path: "nope", wantStatus: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupMockTest(t)
			if tt.wantStatus != http.StatusBadRequest {
				svc.EXPECT().SetItemInWash(mock.Anything, itemID, tt.want).Return(service.Item{ID: itemID, InWash: tt.want}, tt.err)
				if tt.err == nil {
					svc.EXPECT().GetItem(mock.Anything, itemID).Return(service.Item{ID: itemID, InWash: tt.want, Laundry: service.Laundry{WearsSinceWash: 2, Threshold: 5}}, nil)
				}
			}
			req := authedRequest(t, tt.method, fmt.Sprintf("/items/%s/in-wash", tt.path), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.path)
			w := httptest.NewRecorder()

			handler.SetInWash(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitOutfitFavourite(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name       string
		method     string
		want       bool
		err        error
		wantStatus int
		wantBody   string
	}{
		{name: "PUT stars", method: http.MethodPut, want: true, wantStatus: http.StatusOK, wantBody: `aria-pressed="true" aria-label="Favourite" title="Remove from favourites" class="group border-border`},
		{name: "DELETE unstars", method: http.MethodDelete, want: false, wantStatus: http.StatusOK, wantBody: `<span class="hidden md:inline">Favourite</span>`},
		{name: "missing outfit", method: http.MethodPut, want: true, err: service.ErrOutfitNotFound, wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc, _ := setupOutfitMockTest(t)
			svc.EXPECT().SetFavourite(mock.Anything, outfitID, tt.want).Return(service.Outfit{ID: outfitID, Favourite: tt.want}, tt.err)
			req := authedRequest(t, tt.method, "/outfits/"+outfitID.String()+"/favourite", nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", outfitID.String())
			w := httptest.NewRecorder()
			handler.SetFavourite(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantBody)
		})
	}
}
