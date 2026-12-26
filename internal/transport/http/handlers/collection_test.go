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

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/outfitformula"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCollectionHandler_List(t *testing.T) {
	t.Parallel()

	target := 10
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy shirt", Category: "Tops", ImageURL: "/images/a.png", ColorSwatch: "Navy"}
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Brown boots", Category: "Shoes", Color: "brown"}
	capsule := service.Collection{
		ID: uuid.Must(uuid.NewV7()), Name: "Autumn capsule", Season: "autumn", Target: &target, Active: 7,
		Items: []service.Item{shirt, boots}, Preview: []service.Item{shirt, boots},
	}
	done := service.Collection{ID: uuid.Must(uuid.NewV7()), Name: "Ten by ten", Target: &target, Active: 10}

	tests := []struct {
		name       string
		query      string
		season     string
		rows       []service.Collection
		err        error
		wantStatus int
		wantInBody []string
	}{
		{name: "cards with progress", rows: []service.Collection{capsule, done}, wantStatus: http.StatusOK, wantInBody: []string{
			"Autumn capsule", "7/10", "Complete", "card-tilt", `aria-current="page"`, "New collection", "7 items",
			`alt="Navy shirt"`, "bg-swatch-soft-navy", `aria-label="Brown boots"`, "bg-swatch-soft-brown", "bg-swatch-navy", "bg-swatch-brown",
		}},
		{name: "season filter", query: "?season=autumn", season: "autumn", rows: []service.Collection{capsule}, wantStatus: http.StatusOK, wantInBody: []string{"Autumn capsule"}},
		{name: "unknown season is ignored", query: "?season=monsoon", wantStatus: http.StatusOK, wantInBody: []string{"No collections yet"}},
		{name: "empty state", wantStatus: http.StatusOK, wantInBody: []string{"No collections yet", "capsule"}},
		{name: "error", err: assert.AnError, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newCollectionHandlerEnv(t)
			env.collections.EXPECT().List(mock.Anything, tt.season).Return(tt.rows, tt.err)

			w := httptest.NewRecorder()
			env.handler.List(w, authedRequest(t, http.MethodGet, "/collections"+tt.query, nil, env.userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCollectionHandler_Show(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	top := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White tee", Category: "Tops", ImageURL: "/images/tee.png", ColorSwatch: "White"}
	draft := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "New shirt", Category: "Tops", IsDraft: true}
	old := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Old jeans", Category: "Bottoms", Archived: true}
	full := service.CollectionDetail{
		Collection: service.Collection{ID: id, Name: "Capsule", Description: "Cosy layers"},
		Groups:     []service.SlotGroup{{Label: "Tops", Items: []service.Item{top, draft}}},
		Archived:   []service.Item{old},
		Count:      outfitformula.Result{Valid: 12, Good: 8, OK: 4, Layers: 3, Rejected: outfitformula.Rejections{Season: 2, Colour: 5}},
		Outfits:    []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Office look"}},
		More:       true,
	}

	tests := []struct {
		name          string
		detail        service.CollectionDetail
		err           error
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name: "count panel, groups, archived strip and outfits", detail: full, wantStatus: http.StatusOK,
			wantInBody: []string{
				"12 outfits", "Good 8 · OK 4", "Can layer with 3", "Why not more?", "Season", "Colour", "top–bottom pair only",
				`data-slot-group="Tops"`, "White tee", "Draft", "data-archived-strip", "Old jeans", "Office look", "Show all",
				fmt.Sprintf("/outfits?collection=%s", id), fmt.Sprintf("/outfits/new?collection=%s", id), `name="collection_id"`,
				fmt.Sprintf(`hx-delete="/collections/%s/items/%s"`, id, top.ID), "Delete collection?", fmt.Sprintf(`name="collection_id" value="%s"`, id),
				"bg-photo-tint", "object-contain",
			},
			wantNotInBody: []string{"Formality</span>", "Pattern</span>", "card-tilt"},
		},
		{
			name:          "no outfits hint",
			detail:        service.CollectionDetail{Collection: service.Collection{ID: id, Name: "Shoes only"}, Groups: []service.SlotGroup{{Label: "Shoes", Items: []service.Item{{Category: "Shoes"}}}}},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"0 outfits", "Add a top and a bottom, or a dress", "No saved outfits use only these items yet."},
			wantNotInBody: []string{"data-archived-strip", "Why not more?"},
		},
		{
			name:       "capped",
			detail:     service.CollectionDetail{Collection: service.Collection{ID: id}, Count: outfitformula.Result{Valid: 10000, Capped: true}},
			wantStatus: http.StatusOK,
			wantInBody: []string{"10,000+ outfits"},
		},
		{name: "not found", err: service.ErrCollectionNotFound, wantStatus: http.StatusNotFound},
		{name: "error", err: assert.AnError, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newCollectionHandlerEnv(t)
			env.collections.EXPECT().Get(mock.Anything, id).Return(tt.detail, tt.err)

			w := httptest.NewRecorder()
			env.handler.Show(w, env.request(t, http.MethodGet, "/collections/"+id.String(), "", map[string]string{"id": id.String()}))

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

func TestUnitCollectionHandler_Create(t *testing.T) {
	t.Parallel()

	id, itemA, itemB, outfitID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	ten := 10

	tests := []struct {
		name         string
		body         string
		want         *service.CreateCollectionInput
		err          error
		wantStatus   int
		wantRedirect string
		wantRetarget string
		wantInBody   string
	}{
		{
			name:       "items from the bulk bar",
			body:       fmt.Sprintf(`{"name":"  Autumn   capsule ","season":"autumn","target":"10","item_ids":[%q,%q]}`, itemA, itemB),
			want:       &service.CreateCollectionInput{Name: "Autumn capsule", Season: "autumn", Target: &ten, ItemIDs: []uuid.UUID{itemA, itemB}},
			wantStatus: http.StatusOK, wantRedirect: "/collections/" + id.String(),
		},
		{
			name:       "single item from json-enc",
			body:       fmt.Sprintf(`{"name":"Work","target":"","item_ids":%q}`, itemA),
			want:       &service.CreateCollectionInput{Name: "Work", ItemIDs: []uuid.UUID{itemA}},
			wantStatus: http.StatusOK, wantRedirect: "/collections/" + id.String(),
		},
		{
			name:       "from an outfit",
			body:       fmt.Sprintf(`{"name":"Weekend","from_outfit_id":%q}`, outfitID),
			want:       &service.CreateCollectionInput{Name: "Weekend", ItemIDs: []uuid.UUID{}, FromOutfitID: &outfitID},
			wantStatus: http.StatusOK, wantRedirect: "/collections/" + id.String(),
		},
		{name: "missing name", body: `{"name":"   "}`, wantStatus: http.StatusBadRequest, wantRetarget: "#collection-create-errors", wantInBody: "Invalid value for name"},
		{name: "long name", body: fmt.Sprintf(`{"name":%q}`, strings.Repeat("a", 61)), wantStatus: http.StatusBadRequest, wantRetarget: "#collection-create-errors", wantInBody: "at most 60"},
		{name: "target out of range", body: `{"name":"x","target":"201"}`, wantStatus: http.StatusBadRequest, wantRetarget: "#collection-create-errors"},
		{name: "unknown season", body: `{"name":"x","season":"monsoon"}`, wantStatus: http.StatusBadRequest, wantRetarget: "#collection-create-errors"},
		{name: "two sources", body: fmt.Sprintf(`{"name":"x","from_outfit_id":%q,"from_trip_id":%q}`, outfitID, outfitID), wantStatus: http.StatusBadRequest, wantRetarget: "#collection-create-errors"},
		{name: "bad item id", body: `{"name":"x","item_ids":["nope"]}`, wantStatus: http.StatusBadRequest, wantRetarget: "#collection-create-errors"},
		{
			name: "name taken", body: `{"name":"Capsule"}`,
			want: &service.CreateCollectionInput{Name: "Capsule", ItemIDs: []uuid.UUID{}}, err: service.ErrCollectionNameTaken,
			wantStatus: http.StatusBadRequest, wantRetarget: "#collection-create-errors", wantInBody: "You already have a collection called &#34;Capsule&#34;.",
		},
		{name: "invalid json", body: `{`, wantStatus: http.StatusBadRequest, wantInBody: "Invalid collection request"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newCollectionHandlerEnv(t)
			if tt.want != nil {
				want := *tt.want
				want.UserID = env.userID
				env.collections.EXPECT().Create(mock.Anything, want).Return(service.Collection{ID: id}, tt.err)
			}

			w := httptest.NewRecorder()
			env.handler.Create(w, env.request(t, http.MethodPost, "/collections", tt.body, nil))

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
			assert.Equal(t, tt.wantRetarget, w.Header().Get("HX-Retarget"))
			assert.Contains(t, w.Body.String(), tt.wantInBody)
			if tt.wantRedirect != "" {
				assert.Contains(t, w.Header().Get("Set-Cookie"), "gothreads_flash=")
			}
		})
	}
}

func TestUnitCollectionHandler_UpdateDelete(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	pathVals := map[string]string{"id": id.String()}

	t.Run("edit re-renders the header", func(t *testing.T) {
		t.Parallel()

		env := newCollectionHandlerEnv(t)
		env.collections.EXPECT().Update(mock.Anything, service.UpdateCollectionInput{ID: id, Name: "Winter", Season: "winter"}).Return(service.Collection{ID: id}, nil)
		env.collections.EXPECT().Get(mock.Anything, id).Return(service.CollectionDetail{Collection: service.Collection{ID: id, Name: "Winter"}}, nil)

		w := httptest.NewRecorder()
		env.handler.Update(w, env.request(t, http.MethodPut, "/collections/"+id.String(), `{"name":"Winter","season":"winter"}`, pathVals))

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `id="collection-header"`)
		assert.Contains(t, w.Body.String(), "Collection saved")
	})

	t.Run("edit to a taken name", func(t *testing.T) {
		t.Parallel()

		env := newCollectionHandlerEnv(t)
		env.collections.EXPECT().Update(mock.Anything, mock.Anything).Return(service.Collection{}, service.ErrCollectionNameTaken)

		w := httptest.NewRecorder()
		env.handler.Update(w, env.request(t, http.MethodPut, "/collections/"+id.String(), `{"name":"Office"}`, pathVals))

		assert.Equal(t, http.StatusBadRequest, w.Code)
		assert.Equal(t, "#collection-edit-errors", w.Header().Get("HX-Retarget"))
	})

	tests := []struct {
		name         string
		err          error
		wantStatus   int
		wantRedirect string
	}{
		{name: "delete redirects with a flash", wantStatus: http.StatusOK, wantRedirect: "/collections"},
		{name: "delete missing", err: service.ErrCollectionNotFound, wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newCollectionHandlerEnv(t)
			env.collections.EXPECT().Delete(mock.Anything, id).Return(tt.err)

			w := httptest.NewRecorder()
			env.handler.Delete(w, env.request(t, http.MethodDelete, "/collections/"+id.String(), "", pathVals))

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
		})
	}
}

func TestUnitCollectionHandler_Picker(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	member := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Member tee"}
	other := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Linen shirt"}

	env := newCollectionHandlerEnv(t)
	env.collections.EXPECT().MemberIDs(mock.Anything, id).Return([]uuid.UUID{member.ID}, nil)
	env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Query: "shirt"}).Return([]service.Item{member, other}, nil)

	w := httptest.NewRecorder()
	env.handler.Picker(w, env.request(t, http.MethodGet, "/collections/"+id.String()+"/picker?q=+shirt", "", map[string]string{"id": id.String()}))

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Linen shirt")
	assert.Contains(t, w.Body.String(), fmt.Sprintf(`value="%s"`, other.ID))
	assert.NotContains(t, w.Body.String(), "Member tee")
}

func TestUnitCollectionHandler_Members(t *testing.T) {
	t.Parallel()

	id, itemID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	detail := service.CollectionDetail{Collection: service.Collection{ID: id, Name: "Capsule"}}
	memberships := []service.CollectionMembership{{Collection: service.Collection{ID: id, Name: "Capsule"}, Member: true}}

	tests := []struct {
		name       string
		method     string
		target     string
		body       string
		setup      func(env collectionHandlerEnv)
		wantStatus int
		wantInBody []string
	}{
		{
			name: "add from the page", method: http.MethodPost, target: "/collections/" + id.String() + "/items",
			body: fmt.Sprintf(`{"item_ids":[%q]}`, itemID),
			setup: func(env collectionHandlerEnv) {
				env.collections.EXPECT().AddItems(mock.Anything, id, []uuid.UUID{itemID}).Return(1, nil)
				env.collections.EXPECT().Get(mock.Anything, id).Return(detail, nil)
			},
			wantStatus: http.StatusOK, wantInBody: []string{`id="collection-body"`, `hx-swap-oob="outerHTML:#collection-header"`, "Added 1 item"},
		},
		{
			name: "add from the item checklist", method: http.MethodPost, target: "/collections/" + id.String() + "/items",
			body: fmt.Sprintf(`{"item_ids":%q,"from":"item"}`, itemID),
			setup: func(env collectionHandlerEnv) {
				env.collections.EXPECT().AddItems(mock.Anything, id, []uuid.UUID{itemID}).Return(1, nil)
				env.collections.EXPECT().ForItem(mock.Anything, itemID).Return(memberships, nil)
			},
			wantStatus: http.StatusOK, wantInBody: []string{`id="item-collections"`, "checked", "Added 1 item"},
		},
		{name: "add needs items", method: http.MethodPost, target: "/collections/" + id.String() + "/items", body: `{"item_ids":[]}`, wantStatus: http.StatusBadRequest},
		{
			name: "add to a missing collection", method: http.MethodPost, target: "/collections/" + id.String() + "/items",
			body: fmt.Sprintf(`{"item_ids":[%q]}`, itemID),
			setup: func(env collectionHandlerEnv) {
				env.collections.EXPECT().AddItems(mock.Anything, id, mock.Anything).Return(0, service.ErrCollectionNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name: "remove from the page", method: http.MethodDelete, target: fmt.Sprintf("/collections/%s/items/%s", id, itemID),
			setup: func(env collectionHandlerEnv) {
				env.collections.EXPECT().RemoveItem(mock.Anything, id, itemID).Return(nil)
				env.collections.EXPECT().Summary(mock.Anything, id).Return(detail.Collection, nil)
				env.collections.EXPECT().Get(mock.Anything, id).Return(detail, nil)
			},
			wantStatus: http.StatusOK, wantInBody: []string{`id="collection-body"`, "Removed from Capsule"},
		},
		{
			name: "remove from the item checklist", method: http.MethodDelete, target: fmt.Sprintf("/collections/%s/items/%s?from=item", id, itemID),
			setup: func(env collectionHandlerEnv) {
				env.collections.EXPECT().RemoveItem(mock.Anything, id, itemID).Return(nil)
				env.collections.EXPECT().Summary(mock.Anything, id).Return(detail.Collection, nil)
				env.collections.EXPECT().ForItem(mock.Anything, itemID).Return(nil, nil)
			},
			wantStatus: http.StatusOK, wantInBody: []string{`id="item-collections"`, "No collections yet", "Removed from Capsule"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newCollectionHandlerEnv(t)
			if tt.setup != nil {
				tt.setup(env)
			}
			req := env.request(t, tt.method, tt.target, tt.body, map[string]string{"id": id.String(), "itemID": itemID.String()})

			w := httptest.NewRecorder()
			if tt.method == http.MethodPost {
				env.handler.AddItems(w, req)
			} else {
				env.handler.RemoveItem(w, req)
			}

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitCollectionHandler_ItemChecklist(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	in, out := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	env := newCollectionHandlerEnv(t)
	env.collections.EXPECT().ForItem(mock.Anything, itemID).Return([]service.CollectionMembership{
		{Collection: service.Collection{ID: in, Name: "Capsule"}, Member: true},
		{Collection: service.Collection{ID: out, Name: "Office"}},
	}, nil)

	w := httptest.NewRecorder()
	env.handler.ItemChecklist(w, env.request(t, http.MethodGet, "/items/"+itemID.String()+"/collections", "", map[string]string{"id": itemID.String()}))

	body := w.Body.String()
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, body, fmt.Sprintf(`hx-delete="/collections/%s/items/%s?from=item"`, in, itemID))
	assert.Contains(t, body, fmt.Sprintf(`hx-post="/collections/%s/items"`, out))
	assert.Contains(t, body, "New collection…")
	assert.Contains(t, body, "open-collection-create")
}

func TestUnitOutfitHandler_Collections(t *testing.T) {
	t.Parallel()

	collectionID := uuid.Must(uuid.NewV7())
	member := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Member tee", Category: "Tops"}
	other := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Other tee", Category: "Tops"}
	capsule := service.Collection{ID: collectionID, Name: "Capsule"}

	t.Run("suggest", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name       string
			ids        []uuid.UUID
			err        error
			wantStatus int
			wantToast  string
		}{
			{name: "limits AI to the collection", ids: []uuid.UUID{member.ID}, wantStatus: http.StatusOK, wantToast: "Outfit suggestion started"},
			{name: "empty collection", err: service.ErrEmptyCollection, wantStatus: http.StatusBadRequest, wantToast: "This collection has no wearable items"},
			{name: "missing collection", err: service.ErrCollectionNotFound, wantStatus: http.StatusNotFound, wantToast: "Collection not found"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				handler, svc, collections := setupOutfitCollectionTest(t)
				collections.EXPECT().ActiveItemIDs(mock.Anything, collectionID).Return(tt.ids, tt.err)
				if tt.err == nil {
					svc.EXPECT().EnqueueSuggestOutfit(mock.Anything, mock.Anything, service.SuggestOutfitRequest{OnlyItemIDs: tt.ids}).Return(uuid.Must(uuid.NewV7()), nil)
				}

				form := url.Values{"collection_id": {collectionID.String()}}
				req := authedRequest(t, http.MethodPost, "/outfits/suggest", strings.NewReader(form.Encode()), uuid.Must(uuid.NewV7()))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				w := httptest.NewRecorder()
				handler.SuggestOutfit(w, req)

				assert.Equal(t, tt.wantStatus, w.Code)
				assert.Contains(t, w.Body.String(), tt.wantToast)
			})
		}
	})

	t.Run("builder chip marks members", func(t *testing.T) {
		t.Parallel()

		handler, svc, collections := setupOutfitCollectionTest(t)
		svc.EXPECT().ListItemsForBuilder(mock.Anything).Return([]service.Item{member, other}, nil)
		svc.EXPECT().ListTagCounts(mock.Anything).Return(nil, nil)
		collections.EXPECT().Summary(mock.Anything, collectionID).Return(capsule, nil)
		collections.EXPECT().MemberIDs(mock.Anything, collectionID).Return([]uuid.UUID{member.ID}, nil)

		w := httptest.NewRecorder()
		handler.ShowOutfitBuilder(w, authedRequest(t, http.MethodGet, "/outfits/new?collection="+collectionID.String(), nil, uuid.Must(uuid.NewV7())))

		body := w.Body.String()
		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, body, "Only: Capsule")
		assert.Contains(t, body, "onlyCollection: true")
		assert.Equal(t, 1, strings.Count(body, `data-collection-member="true"`))
		assert.Contains(t, body, "$el.dataset.collectionMember")
	})

	t.Run("builder picker keeps to the collection only when asked", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name    string
			only    string
			want    []string
			notWant []string
		}{
			{name: "only members", only: "1", want: []string{member.Name, "only=1"}, notWant: []string{other.Name}},
			{name: "everything", only: "", want: []string{member.Name, other.Name}, notWant: []string{"only=1"}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				handler, svc, collections := setupOutfitCollectionTest(t)
				svc.EXPECT().ListItemsForBuilder(mock.Anything).Return([]service.Item{member, other}, nil)
				collections.EXPECT().Summary(mock.Anything, collectionID).Return(capsule, nil)
				collections.EXPECT().MemberIDs(mock.Anything, collectionID).Return([]uuid.UUID{member.ID}, nil)
				w := httptest.NewRecorder()

				handler.ShowBuilderPicker(w, authedRequest(t, http.MethodGet, fmt.Sprintf("/outfits/new/picker?slot=Tops&collection=%s&only=%s", collectionID, tt.only), nil, uuid.Must(uuid.NewV7())))

				body := w.Body.String()
				assert.Equal(t, http.StatusOK, w.Code)
				assert.Contains(t, body, fmt.Sprintf("collection=%s", collectionID))
				for _, s := range tt.want {
					assert.Contains(t, body, s)
				}
				for _, s := range tt.notWant {
					assert.NotContains(t, body, s)
				}
			})
		}
	})

	t.Run("builder ignores an unknown collection", func(t *testing.T) {
		t.Parallel()

		handler, svc, collections := setupOutfitCollectionTest(t)
		svc.EXPECT().ListItemsForBuilder(mock.Anything).Return([]service.Item{member}, nil)
		svc.EXPECT().ListTagCounts(mock.Anything).Return(nil, nil)
		collections.EXPECT().Summary(mock.Anything, collectionID).Return(service.Collection{}, service.ErrCollectionNotFound)

		w := httptest.NewRecorder()
		handler.ShowOutfitBuilder(w, authedRequest(t, http.MethodGet, "/outfits/new?collection="+collectionID.String(), nil, uuid.Must(uuid.NewV7())))

		assert.Equal(t, http.StatusOK, w.Code)
		assert.NotContains(t, w.Body.String(), "Only:")
		assert.Contains(t, w.Body.String(), "onlyCollection: false")
	})

	t.Run("outfits filter chip", func(t *testing.T) {
		t.Parallel()

		handler, svc, collections := setupOutfitCollectionTest(t)
		collections.EXPECT().Summary(mock.Anything, collectionID).Return(capsule, nil)
		collections.EXPECT().List(mock.Anything, "").Return([]service.Collection{capsule}, nil)
		svc.EXPECT().BrowseOutfits(mock.Anything, service.OutfitFilter{Collection: &collectionID, Sort: service.SortLongestWorn, Ratings: true, Archived: boolPtr(false)}).
			Return(service.OutfitBrowse{
				Outfits: []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Capsule look"}},
				Counts:  service.OutfitFacetCounts{Collection: map[uuid.UUID]int{collectionID: 1}},
			}, nil)

		w := httptest.NewRecorder()
		handler.ShowOutfits(w, authedRequest(t, http.MethodGet, "/outfits?collection="+collectionID.String(), nil, uuid.Must(uuid.NewV7())))

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), `aria-label="Remove filter: Collection: Capsule"`)
		assert.Contains(t, w.Body.String(), "Capsule look")
		assert.Contains(t, w.Body.String(), fmt.Sprintf(`name="collection" value="%s" checked`, collectionID))
	})
}

func TestUnitShowWardrobe_Collections(t *testing.T) {
	t.Parallel()

	collectionID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Capsule tee", Category: "Tops"}

	tests := []struct {
		name          string
		query         string
		collections   []service.Collection
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name: "collection filter chip", query: "?collection=" + collectionID.String(),
			collections: []service.Collection{{ID: collectionID, Name: "Capsule"}},
			wantInBody:  []string{`aria-label="Remove filter: Collection: Capsule"`, fmt.Sprintf(`name="collection" value="%s"`, collectionID), `href="/collections"`, "Add to collection…", "<option value=\"" + collectionID.String() + "\">Capsule</option>"},
		},
		{
			name:          "bulk panel without collections",
			wantInBody:    []string{"Add to collection…", "No collections yet", "New collection…"},
			wantNotInBody: []string{`name="collection_id"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			lister := mocks.NewMockCollectionLister(t)
			lister.EXPECT().List(mock.Anything, "").Return(tt.collections, nil)
			itemSvc := mocks.NewMockItemService(t)
			if tt.query != "" {
				itemSvc.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Collection: &collectionID, Sort: service.ItemSortCategory}).Return([]service.Item{item}, nil)
			} else {
				itemSvc.EXPECT().ListItems(mock.Anything).Return([]service.Item{item}, nil)
			}
			itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil)
			itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)
			handler := handlers.NewWardrobeHandler(handlers.NewWardrobeHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Service: itemSvc, Collections: lister,
			})

			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe"+tt.query, nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSharedHandler_CollectionScope(t *testing.T) {
	t.Parallel()

	collectionID, otherID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		path         string
		pathID       string
		wantStatus   int
		wantNext     bool
		wantLocation string
	}{
		{name: "root redirects to the collection", path: "/s/tok", wantStatus: http.StatusFound, wantLocation: "/s/tok/collections/" + collectionID.String()},
		{name: "the shared collection is allowed", path: "/s/tok/collections/" + collectionID.String(), pathID: collectionID.String(), wantStatus: http.StatusOK, wantNext: true},
		{name: "another collection is hidden", path: "/s/tok/collections/" + otherID.String(), pathID: otherID.String(), wantStatus: http.StatusNotFound},
		{name: "outfits are hidden", path: "/s/tok/outfits/" + collectionID.String(), pathID: collectionID.String(), wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, resolver, _ := setupSharedTest(t)
			resolver.EXPECT().ResolveShare(mock.Anything).Return(service.ShareOwner{Name: "Sam", CollectionID: &collectionID}, nil)

			var gotShare identity.Share
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotShare, _ = identity.GetShareFromContext(r.Context())
			})
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.SetPathValue("token", "tok")
			if tt.pathID != "" {
				req.SetPathValue("id", tt.pathID)
			}

			w := httptest.NewRecorder()
			handler.Middleware(next).ServeHTTP(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantLocation, w.Header().Get("Location"))
			if tt.wantNext {
				assert.Equal(t, &collectionID, gotShare.CollectionID)
				assert.Nil(t, gotShare.OutfitID)
			}
		})
	}
}

func TestUnitSharedHandler_ShowCollection(t *testing.T) {
	t.Parallel()

	collectionID := uuid.Must(uuid.NewV7())
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White tee", Category: "Tops", ImageURL: "/images/tee.png"}
	shoes := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Trainers", Category: "Shoes"}

	tests := []struct {
		name          string
		err           error
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name: "items by slot with no outfits or counts", wantStatus: http.StatusOK,
			wantInBody:    []string{"Capsule", "Cosy layers", "Autumn", `aria-label="Tops"`, `aria-label="Shoes"`, "White tee", "Trainers", "Sam</span>'s collection", "openItem(1)"},
			wantNotInBody: []string{`href="/outfits`, "/s/tok/outfits", "Archived", "hx-delete", `href="/collections`, "outfits from"},
		},
		{name: "not visible", err: service.ErrCollectionNotFound, wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resolver := mocks.NewMockShareResolver(t)
			collections := mocks.NewMockSharedCollectionReader(t)
			items := mocks.NewMockCollectionItemSearcher(t)
			handler := handlers.NewSharedHandler(handlers.NewSharedHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Resolver: resolver, Collections: collections, Items: items,
			})
			collections.EXPECT().Summary(mock.Anything, collectionID).Return(service.Collection{ID: collectionID, Name: "Capsule", Description: "Cosy layers", Season: "autumn"}, tt.err)
			if tt.err == nil {
				items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Collection: &collectionID}).Return([]service.Item{shoes, tee}, nil)
			}

			req := httptest.NewRequest(http.MethodGet, "/s/tok/collections/"+collectionID.String(), nil)
			req = req.WithContext(identity.SetShareInContext(t.Context(), identity.Share{Token: "tok", OwnerName: "Sam", CollectionID: &collectionID}))
			req.SetPathValue("id", collectionID.String())
			w := httptest.NewRecorder()
			handler.ShowCollection(w, req)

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

type collectionHandlerEnv struct {
	handler     *handlers.CollectionHandler
	collections *mocks.MockCollectionService
	items       *mocks.MockCollectionItemSearcher
	userID      uuid.UUID
}

func newCollectionHandlerEnv(t *testing.T) collectionHandlerEnv {
	t.Helper()

	env := collectionHandlerEnv{
		collections: mocks.NewMockCollectionService(t),
		items:       mocks.NewMockCollectionItemSearcher(t),
		userID:      uuid.Must(uuid.NewV7()),
	}
	env.handler = handlers.NewCollectionHandler(handlers.NewCollectionHandlerInput{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Collections: env.collections, Items: env.items, Validate: httptransport.NewRequestValidator(),
	})
	return env
}

func (e collectionHandlerEnv) request(t *testing.T, method, target, body string, pathValues map[string]string) *http.Request {
	t.Helper()

	req := authedRequest(t, method, target, strings.NewReader(body), e.userID)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range pathValues {
		req.SetPathValue(k, v)
	}
	return req
}

func setupOutfitCollectionTest(t *testing.T) (*handlers.OutfitHandler, *mocks.MockOutfitService, *mocks.MockOutfitCollections) {
	t.Helper()

	handler, svc, weather := setupOutfitMockTest(t)
	weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil).Maybe()
	weather.EXPECT().Forecast(mock.Anything).Return(nil, nil).Maybe()
	collections := mocks.NewMockOutfitCollections(t)
	require.NotNil(t, handler.WithCollections(collections))
	return handler, svc, collections
}
