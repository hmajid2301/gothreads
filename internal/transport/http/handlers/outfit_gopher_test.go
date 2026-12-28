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
	oldTee := service.Item{ID: tee, Name: "White Tee", Category: "Tops"}
	newTee := service.Item{ID: other, Name: `Blue & "Grey" Tee`, Category: "Tops"}
	for _, tt := range []struct {
		name   string
		query  string
		ids    []uuid.UUID
		items  []service.Item
		status int
		label  string
	}{
		{name: "empty", status: http.StatusOK, label: "Gopher holding an empty hanger"},
		{name: "latest same-slot item", query: strings.Join([]string{tee.String(), other.String()}, ","), ids: []uuid.UUID{tee, other}, items: []service.Item{oldTee, newTee}, status: http.StatusOK, label: `Gopher wearing Blue &amp; &#34;Grey&#34; Tee`},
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
			}
			h := handlers.NewOutfitHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc)
			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/outfits/new/gopher?items=%s", url.QueryEscape(tt.query)), nil, owner)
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
