package handlers_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitSharedHandler_Middleware(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		resolveErr error
		wantStatus int
		wantNext   bool
		wantInBody string
	}{
		{name: "live link reaches handler with owner", wantStatus: http.StatusOK, wantNext: true},
		{name: "dead link is not found", resolveErr: service.ErrShareLinkNotFound, wantStatus: http.StatusNotFound, wantInBody: "isn't available"},
		{name: "resolver error", resolveErr: assert.AnError, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, resolver, _ := setupSharedTest(t)
			resolver.EXPECT().ResolveShare(mock.MatchedBy(func(ctx context.Context) bool {
				share, ok := identity.GetShareFromContext(ctx)
				return ok && share.Token == "tok"
			})).Return(service.ShareOwner{Name: "Sam"}, tt.resolveErr)

			var gotShare identity.Share
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotShare, _ = identity.GetShareFromContext(r.Context())
			})

			req := httptest.NewRequest(http.MethodGet, "/s/tok/wardrobe", nil)
			req.SetPathValue("token", "tok")
			w := httptest.NewRecorder()
			handler.Middleware(next).ServeHTTP(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
			if tt.wantNext {
				assert.Equal(t, identity.Share{Token: "tok", OwnerName: "Sam"}, gotShare)
				assert.Equal(t, "no-referrer", w.Header().Get("Referrer-Policy"))
			} else {
				assert.Zero(t, gotShare)
			}
		})
	}
}

func TestUnitSharedHandler_ShowWardrobe(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	price := &service.Money{Minor: 7999, Currency: "GBP"}

	tests := []struct {
		name          string
		items         []service.Item
		err           error
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name: "read-only grid linking to shared item pages",
			items: []service.Item{{
				ID: itemID, Name: "Blue Shirt", Category: "Tops", Price: price,
				Laundry: service.Laundry{WearsSinceWash: 2, Threshold: 3},
			}},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"Sam's closet", "Blue Shirt", "/s/tok/items/" + itemID.String(), "read-only"},
			wantNotInBody: []string{`href="/items/`, "Add Item", "/items/upload", "79.99", "2/3", "/sharing", "Logout"},
		},
		{name: "empty", wantStatus: http.StatusOK, wantInBody: []string{"no items yet"}},
		{name: "error", err: assert.AnError, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, _, items := setupSharedTest(t)
			items.EXPECT().ListItems(mock.Anything).Return(tt.items, tt.err)

			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, sharedRequest(t, "/s/tok/wardrobe"))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSharedHandler_ShowItem(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	item := service.Item{
		ID: itemID, Name: "Blue Shirt", Category: "Tops", Color: "Blue", WearCount: 4,
		Price: &service.Money{Minor: 7999, Currency: "GBP"}, SourceURL: "https://shop.example/shirt",
		Laundry: service.Laundry{WearsSinceWash: 2, Threshold: 3},
	}

	tests := []struct {
		name          string
		pathID        string
		callSvc       bool
		err           error
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name: "hides price, shop link, laundry and actions", pathID: itemID.String(), callSvc: true,
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"Blue Shirt", "4 times", "/s/tok/wardrobe"},
			wantNotInBody: []string{"79.99", "GBP", "shop.example", "/ wear", "Wear It Today", "Edit", "Delete", "hx-post", "hx-delete", "wash"},
		},
		{name: "not visible", pathID: itemID.String(), callSvc: true, err: service.ErrItemNotFound, wantStatus: http.StatusNotFound},
		{name: "error", pathID: itemID.String(), callSvc: true, err: assert.AnError, wantStatus: http.StatusInternalServerError},
		{name: "invalid id", pathID: "nope", wantStatus: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, _, items := setupSharedTest(t)
			if tt.callSvc {
				items.EXPECT().GetItem(mock.Anything, itemID).Return(item, tt.err)
			}

			req := sharedRequest(t, "/s/tok/items/"+tt.pathID)
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()
			handler.ShowItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSharedHandler_ShowOutfits(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name          string
		outfits       []service.Outfit
		err           error
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name:          "read-only list linking to shared outfit pages",
			outfits:       []service.Outfit{{ID: outfitID, Name: "Weekend", Items: []service.Item{{Category: "Tops"}}}},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"Sam&#39;s outfits", "Weekend", "/s/tok/outfits/" + outfitID.String()},
			wantNotInBody: []string{`href="/outfits/`, "New Outfit", "/outfits/new"},
		},
		{name: "empty", wantStatus: http.StatusOK, wantInBody: []string{"no outfits yet"}},
		{name: "error", err: assert.AnError, wantStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, _, _, outfits := setupSharedOutfitTest(t)
			outfits.EXPECT().ListOutfits(mock.Anything).Return(tt.outfits, tt.err)

			w := httptest.NewRecorder()
			handler.ShowOutfits(w, sharedRequest(t, "/s/tok/outfits"))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSharedHandler_ShowOutfit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	outfit := service.Outfit{ID: outfitID, Name: "Weekend", Items: []service.Item{{ID: itemID, Name: "Blue Shirt", Category: "Tops"}}}

	tests := []struct {
		name          string
		pathID        string
		callSvc       bool
		err           error
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name: "items link to shared item pages, no actions", pathID: outfitID.String(), callSvc: true,
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"Weekend", "Blue Shirt", "/s/tok/items/" + itemID.String(), "/s/tok/outfits"},
			wantNotInBody: []string{`href="/items/`, "Wear Today", "Delete", "hx-delete"},
		},
		{name: "not visible", pathID: outfitID.String(), callSvc: true, err: service.ErrOutfitNotFound, wantStatus: http.StatusNotFound},
		{name: "error", pathID: outfitID.String(), callSvc: true, err: assert.AnError, wantStatus: http.StatusInternalServerError},
		{name: "invalid id", pathID: "nope", wantStatus: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, _, _, outfits := setupSharedOutfitTest(t)
			if tt.callSvc {
				outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(outfit, tt.err)
			}

			req := sharedRequest(t, "/s/tok/outfits/"+tt.pathID)
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()
			handler.ShowOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func setupSharedTest(t *testing.T) (*handlers.SharedHandler, *mocks.MockShareResolver, *mocks.MockItemService) {
	t.Helper()

	h, resolver, items, _ := setupSharedOutfitTest(t)
	return h, resolver, items
}

func setupSharedOutfitTest(t *testing.T) (*handlers.SharedHandler, *mocks.MockShareResolver, *mocks.MockItemService, *mocks.MockOutfitService) {
	t.Helper()

	resolver := mocks.NewMockShareResolver(t)
	items := mocks.NewMockItemService(t)
	outfits := mocks.NewMockOutfitService(t)
	h := handlers.NewSharedHandler(handlers.NewSharedHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Resolver: resolver,
		Items:    items,
		Outfits:  outfits,
	})
	return h, resolver, items, outfits
}

func sharedRequest(t *testing.T, target string) *http.Request {
	t.Helper()

	req := httptest.NewRequest(http.MethodGet, target, nil)
	return req.WithContext(identity.SetShareInContext(t.Context(), identity.Share{Token: "tok", OwnerName: "Sam"}))
}
