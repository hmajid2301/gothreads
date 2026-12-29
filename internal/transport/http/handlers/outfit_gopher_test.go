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

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitShowBuilderGopher(t *testing.T) {
	t.Parallel()

	owner := uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000001")
	tee := uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000002")
	other := uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000003")
	match := service.Outfit{ID: uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000004"), Name: "Oxford Look"}
	editing := uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000005")
	oldTee := service.Item{ID: tee, Name: "White Tee", Category: "Tops"}
	newTee := service.Item{ID: other, Name: `Blue & "Grey" Tee`, Category: "Tops"}
	for _, tt := range []struct {
		name   string
		query  string
		ids    []uuid.UUID
		items  []service.Item
		status int
		label  string
		edit   uuid.UUID
		match  service.Outfit
		lookup error
	}{
		{name: "empty", status: http.StatusOK, label: "Gopher holding an empty hanger"},
		{name: "latest same-slot item", query: strings.Join([]string{tee.String(), other.String()}, ","), ids: []uuid.UUID{tee, other}, items: []service.Item{oldTee, newTee}, status: http.StatusOK, label: `Gopher wearing Blue &amp; &#34;Grey&#34; Tee`, match: match},
		{name: "edit warns only", query: tee.String(), ids: []uuid.UUID{tee}, items: []service.Item{oldTee}, status: http.StatusOK, label: "Gopher wearing White Tee", edit: editing, match: match},
		{name: "lookup failure keeps the preview working", query: tee.String(), ids: []uuid.UUID{tee}, items: []service.Item{oldTee}, status: http.StatusOK, label: "Gopher wearing White Tee", lookup: assert.AnError},
		{name: "stale item", query: other.String(), ids: []uuid.UUID{other}, status: http.StatusOK, label: "Gopher holding an empty hanger"},
		{name: "malformed item", query: "wrong", status: http.StatusBadRequest},
		{name: "too many distinct items", query: gopherIDList(51), status: http.StatusBadRequest},
		{name: "fifty distinct items", query: gopherIDList(50), ids: gopherIDs(50), status: http.StatusOK, label: "Gopher holding an empty hanger"},
		{name: "large repeated selection is deduplicated", query: fmt.Sprintf("%s%s", strings.Repeat(fmt.Sprintf("%s,", tee), 100), tee), ids: []uuid.UUID{tee}, items: []service.Item{oldTee}, status: http.StatusOK, label: "Gopher wearing White Tee"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockOutfitService(t)
			if tt.ids != nil {
				svc.EXPECT().ListBuilderGopherItems(mock.Anything, tt.ids).Return(tt.items, nil).Once()
				lookupErr := tt.lookup
				if tt.match.ID == uuid.Nil && lookupErr == nil {
					lookupErr = service.ErrNotFound
				}
				svc.EXPECT().FindOutfitWithItems(mock.Anything, service.FindOutfitWithItemsInput{UserID: owner, ItemIDs: tt.ids, ExcludeID: tt.edit}).Return(tt.match, lookupErr).Once()
			}
			h := handlers.NewOutfitHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)
			query := url.Values{"items": {tt.query}}
			if tt.edit != uuid.Nil {
				query.Set("exclude_id", tt.edit.String())
			}
			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/outfits/new/gopher?%s", query.Encode()), nil, owner)
			w := httptest.NewRecorder()

			h.ShowBuilderGopher(w, req)

			assert.Equal(t, tt.status, w.Code)
			if tt.status == http.StatusBadRequest {
				assert.Contains(t, w.Body.String(), "Invalid outfit pieces")
			}
			if tt.status == http.StatusOK {
				assert.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
				assert.Contains(t, w.Body.String(), fmt.Sprintf(`aria-label="%s"`, tt.label))
				assert.Contains(t, w.Body.String(), `motion-safe:animate-gopher-pop`)
				assert.Contains(t, w.Body.String(), `id="builder-reuse-notice" hx-swap-oob="true"`)
				if tt.match.ID == uuid.Nil {
					assert.NotContains(t, w.Body.String(), "You already have this outfit")
				} else {
					assert.Contains(t, w.Body.String(), tt.match.Name)
					assert.Contains(t, w.Body.String(), fmt.Sprintf(`href="/outfits/%s"`, tt.match.ID))
					assert.Equal(t, tt.edit == uuid.Nil, strings.Contains(w.Body.String(), "Save as a new outfit anyway"))
				}
			}
		})
	}
}

func gopherIDs(n int) []uuid.UUID {
	ids := make([]uuid.UUID, n)
	for i := range ids {
		ids[i] = uuid.FromStringOrNil(fmt.Sprintf("01a00000-0000-7000-8000-%012d", i+100))
	}
	return ids
}

func gopherIDList(n int) string {
	parts := make([]string, 0, n)
	for _, id := range gopherIDs(n) {
		parts = append(parts, id.String())
	}
	return strings.Join(parts, ",")
}
