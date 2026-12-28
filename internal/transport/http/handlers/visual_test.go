package handlers_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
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
	"gothreads/internal/service/visual"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitVisualHandler(t *testing.T) {
	t.Parallel()

	itemID, matchID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	groupID := uuid.Must(uuid.NewV7())
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	draft := service.Item{ID: itemID, Name: "New tee", Category: "Tops", IsDraft: true, CreatedAt: now.AddDate(-1, 0, 0)}
	published := service.Item{ID: itemID, Name: "Tee", Category: "Tops", CreatedAt: now.AddDate(0, -2, 0)}
	sixDays := service.Item{ID: itemID, Name: "Tee", Category: "Tops", CreatedAt: now.Add(-6 * 24 * time.Hour)}
	sevenDays := service.Item{ID: itemID, Name: "Tee", Category: "Tops", CreatedAt: now.Add(-7 * 24 * time.Hour)}
	dismissBody := `{"other_item_id":"` + matchID.String() + `"}`
	match := service.Item{ID: matchID, Name: "Navy Crew Tee", Category: "Tops", ImageURL: "/images/items/u/navy.png"}
	markBody := `{"of_item_id":"` + matchID.String() + `"}`

	tests := []struct {
		name       string
		off        bool
		route      func(*handlers.VisualHandler) http.HandlerFunc
		method     string
		target     string
		body       func(t *testing.T) (io.Reader, string)
		setup      func(*mocks.MockVisualSearcher, *mocks.MockVisualItems)
		wantStatus int
		wantBody   []string
		wantEmpty  bool
	}{
		{name: "similar is empty when off", off: true, route: similar, target: "/items/%s/similar", wantStatus: http.StatusOK, wantEmpty: true},
		{name: "duplicates is empty when off", off: true, route: duplicates, target: "/items/%s/duplicates?n=0", wantStatus: http.StatusOK, wantEmpty: true},
		{name: "looks like is empty when off", off: true, route: looksLike, target: "/search/looks-like?q=cosy+knit", wantStatus: http.StatusOK, wantEmpty: true},
		{name: "mark copy 404s when off", off: true, route: markCopy, method: http.MethodPost, target: "/items/%s/mark-copy", body: jsonBody(markBody), wantStatus: http.StatusNotFound},
		{name: "photo search 404s when off", off: true, route: searchPhoto, method: http.MethodPost, target: "/search/photo", body: photoBody(pngBytes(t)), wantStatus: http.StatusNotFound},
		{
			name: "similar renders look-alikes", route: similar, target: "/items/%s/similar", wantStatus: http.StatusOK,
			setup: func(v *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().GetItem(mock.Anything, itemID).Return(published, nil)
				v.EXPECT().Similar(mock.Anything, itemID).Return([]visual.Hit{{Item: match, Score: 0.8}}, nil)
			},
			wantBody: []string{`id="item-similar"`, "Looks similar", "Navy Crew Tee"},
		},
		{
			name: "similar skips drafts", route: similar, target: "/items/%s/similar", wantStatus: http.StatusOK, wantEmpty: true,
			setup: func(_ *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().GetItem(mock.Anything, itemID).Return(draft, nil)
			},
		},
		{name: "duplicates rejects a poll count over 15", route: duplicates, target: "/items/%s/duplicates?n=16", wantStatus: http.StatusBadRequest, wantBody: []string{`role="alert"`}},
		{
			name: "pending duplicates re-poll", route: duplicates, target: "/items/%s/duplicates?n=3", wantStatus: http.StatusOK,
			setup: func(v *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().GetItem(mock.Anything, itemID).Return(draft, nil)
				v.EXPECT().Duplicates(mock.Anything, itemID).Return(visual.DuplicateState{Pending: true}, nil)
			},
			wantBody: []string{"duplicates?n=4", `hx-trigger="load delay:2s"`},
		},
		{
			name: "pending duplicates stop after 15 polls", route: duplicates, target: "/items/%s/duplicates?n=15", wantStatus: http.StatusOK, wantEmpty: true,
			setup: func(v *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().GetItem(mock.Anything, itemID).Return(draft, nil)
				v.EXPECT().Duplicates(mock.Anything, itemID).Return(visual.DuplicateState{Pending: true}, nil)
			},
		},
		{
			name: "duplicates render the banner", route: duplicates, target: "/items/%s/duplicates?n=2", wantStatus: http.StatusOK,
			setup: func(v *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().GetItem(mock.Anything, itemID).Return(draft, nil)
				grouped := published
				grouped.CopyCount = 3
				v.EXPECT().Duplicates(mock.Anything, itemID).Return(visual.DuplicateState{Hits: []visual.Hit{{Item: match}, {Item: grouped}}}, nil)
			},
			wantBody: []string{
				"This looks like 2 things you already own", "bg-highlight text-ink", "bg-card text-foreground", `title="Navy Crew Tee"`,
				"Same item · I own more", "Same item → ×4", "Not the same", "/duplicates/dismiss", matchID.String(),
			},
		},
		{
			name: "duplicates show for an item added six days ago", route: duplicates, target: "/items/%s/duplicates?n=0", wantStatus: http.StatusOK,
			setup: func(v *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().GetItem(mock.Anything, itemID).Return(sixDays, nil)
				v.EXPECT().Duplicates(mock.Anything, itemID).Return(visual.DuplicateState{Hits: []visual.Hit{{Item: match}}}, nil)
			},
			wantBody: []string{"This looks like something you already own"},
		},
		{
			name: "duplicates stay quiet for an item added seven days ago", route: duplicates, target: "/items/%s/duplicates?n=0", wantStatus: http.StatusOK, wantEmpty: true,
			setup: func(_ *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().GetItem(mock.Anything, itemID).Return(sevenDays, nil)
			},
		},
		{
			name: "duplicates stay quiet for an old item", route: duplicates, target: "/items/%s/duplicates?n=0", wantStatus: http.StatusOK, wantEmpty: true,
			setup: func(_ *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().GetItem(mock.Anything, itemID).Return(published, nil)
			},
		},
		{
			name: "different item drops the chip and keeps the rest", route: dismiss, method: http.MethodPost, target: "/items/%s/duplicates/dismiss",
			body: jsonBody(dismissBody), wantStatus: http.StatusOK, wantBody: []string{"Grey Tee"},
			setup: func(v *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				v.EXPECT().DismissDuplicate(mock.Anything, visual.DismissInput{ItemID: itemID, OtherItemID: matchID}).Return(nil)
				v.EXPECT().Duplicates(mock.Anything, itemID).Return(visual.DuplicateState{Hits: []visual.Hit{{Item: service.Item{ID: groupID, Name: "Grey Tee"}}}}, nil)
				items.EXPECT().GetItem(mock.Anything, itemID).Return(draft, nil)
			},
		},
		{
			name: "different item on the last chip clears the banner", route: dismiss, method: http.MethodPost, target: "/items/%s/duplicates/dismiss",
			body: jsonBody(dismissBody), wantStatus: http.StatusOK, wantBody: []string{`id="item-duplicates" hidden`, "Got it, won&#39;t suggest that again"},
			setup: func(v *mocks.MockVisualSearcher, _ *mocks.MockVisualItems) {
				v.EXPECT().DismissDuplicate(mock.Anything, visual.DismissInput{ItemID: itemID, OtherItemID: matchID}).Return(nil)
				v.EXPECT().Duplicates(mock.Anything, itemID).Return(visual.DuplicateState{}, nil)
			},
		},
		{
			name: "different item validates the body", route: dismiss, method: http.MethodPost, target: "/items/%s/duplicates/dismiss",
			body: jsonBody(`{"other_item_id":"nope"}`), wantStatus: http.StatusBadRequest, wantBody: []string{`id="toast-container"`, "look-alike isn&#39;t in your wardrobe"},
		},
		{
			name: "different item 404s for someone else's item", route: dismiss, method: http.MethodPost, target: "/items/%s/duplicates/dismiss",
			body: jsonBody(dismissBody), wantStatus: http.StatusNotFound,
			setup: func(v *mocks.MockVisualSearcher, _ *mocks.MockVisualItems) {
				v.EXPECT().DismissDuplicate(mock.Anything, mock.Anything).Return(service.ErrItemNotFound)
			},
		},
		{
			name: "duplicates skip archived items", route: duplicates, target: "/items/%s/duplicates?n=0", wantStatus: http.StatusOK, wantEmpty: true,
			setup: func(_ *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				archived := published
				archived.Archived = true
				items.EXPECT().GetItem(mock.Anything, itemID).Return(archived, nil)
			},
		},
		{
			name: "mark copy validates the body", route: markCopy, method: http.MethodPost, target: "/items/%s/mark-copy",
			body: jsonBody(`{"of_item_id":"nope"}`), wantStatus: http.StatusBadRequest, wantBody: []string{`id="toast-container"`, "look-alike isn&#39;t in your wardrobe"},
		},
		{
			name: "mark copy 404s for someone else's item", route: markCopy, method: http.MethodPost, target: "/items/%s/mark-copy",
			body: jsonBody(markBody), wantStatus: http.StatusNotFound,
			setup: func(_ *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().MarkAsCopy(mock.Anything, service.MarkAsCopyInput{ItemID: itemID, OfItemID: matchID}).Return(service.Item{}, service.ErrItemNotFound)
			},
		},
		{
			name: "mark copy refuses another category", route: markCopy, method: http.MethodPost, target: "/items/%s/mark-copy",
			body: jsonBody(markBody), wantStatus: http.StatusBadRequest, wantBody: []string{"one category"},
			setup: func(_ *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().MarkAsCopy(mock.Anything, service.MarkAsCopyInput{ItemID: itemID, OfItemID: matchID}).Return(service.Item{}, service.ErrMixedCategories)
			},
		},
		{
			name: "mark copy confirms", route: markCopy, method: http.MethodPost, target: "/items/%s/mark-copy",
			body: jsonBody(markBody), wantStatus: http.StatusOK, wantBody: []string{"Now ×3 · grouped with Navy Crew Tee", "toast"},
			setup: func(_ *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				grouped := match
				grouped.CopyCount = 3
				items.EXPECT().MarkAsCopy(mock.Anything, service.MarkAsCopyInput{ItemID: itemID, OfItemID: matchID}).Return(grouped, nil)
			},
		},
		{
			name: "photo search rejects more than 10 MB", route: searchPhoto, method: http.MethodPost, target: "/search/photo",
			body: photoBody(bytes.Repeat([]byte("a"), 10<<20+1)), wantStatus: http.StatusBadRequest, wantBody: []string{"under 10 MB"},
		},
		{
			name: "photo search rejects non-images", route: searchPhoto, method: http.MethodPost, target: "/search/photo",
			body: photoBody([]byte("not an image")), wantStatus: http.StatusBadRequest, wantBody: []string{"Only JPG, PNG or WebP allowed"},
		},
		{
			name: "photo search groups results", route: searchPhoto, method: http.MethodPost, target: "/search/photo",
			body: photoBody(pngBytes(t)), wantStatus: http.StatusOK, wantBody: []string{"Tops", "Navy Crew Tee"},
			setup: func(v *mocks.MockVisualSearcher, _ *mocks.MockVisualItems) {
				v.EXPECT().SearchPhoto(mock.Anything, mock.Anything).Return([]visual.HitGroup{{Category: "Tops", Hits: []visual.Hit{{Item: match}}}}, nil)
			},
		},
		{
			name: "photo search says when nothing matches", route: searchPhoto, method: http.MethodPost, target: "/search/photo",
			body: photoBody(pngBytes(t)), wantStatus: http.StatusOK, wantBody: []string{"No look-alikes found"},
			setup: func(v *mocks.MockVisualSearcher, _ *mocks.MockVisualItems) {
				v.EXPECT().SearchPhoto(mock.Anything, mock.Anything).Return(nil, nil)
			},
		},
		{name: "looks like ignores short queries", route: looksLike, target: "/search/looks-like?q=ab", wantStatus: http.StatusOK, wantEmpty: true},
		{
			name: "looks like excludes keyword hits", route: looksLike, target: "/search/looks-like?q=navy+tee&offset=2", wantStatus: http.StatusOK,
			setup: func(v *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Query: "navy tee"}).Return([]service.Item{published}, nil)
				v.EXPECT().SearchText(mock.Anything, visual.SearchTextInput{Query: "navy tee", Exclude: map[uuid.UUID]bool{itemID: true}}).Return([]visual.Hit{{Item: match}}, nil)
			},
			wantBody: []string{"Looks like", "Navy Crew Tee", `id="search-result-2"`},
		},
		{
			name: "looks like is silent on embed errors", route: looksLike, target: "/search/looks-like?q=navy+tee", wantStatus: http.StatusOK, wantEmpty: true,
			setup: func(v *mocks.MockVisualSearcher, items *mocks.MockVisualItems) {
				items.EXPECT().SearchItems(mock.Anything, mock.Anything).Return(nil, nil)
				v.EXPECT().SearchText(mock.Anything, mock.Anything).Return(nil, assert.AnError)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			searcher := mocks.NewMockVisualSearcher(t)
			items := mocks.NewMockVisualItems(t)
			if tt.setup != nil {
				tt.setup(searcher, items)
			}
			in := handlers.NewVisualHandlerInput{Logger: slog.New(slog.DiscardHandler), Items: items, Validate: httptransport.NewRequestValidator()}
			if !tt.off {
				in.Visual = searcher
			}
			h := handlers.NewVisualHandler(in)
			target := strings.Replace(tt.target, "%s", itemID.String(), 1)
			var body io.Reader
			contentType := ""
			if tt.body != nil {
				body, contentType = tt.body(t)
			}
			req := httptest.NewRequestWithContext(clock.WithNow(t.Context(), now), cmpMethod(tt.method), target, body)
			if contentType != "" {
				req.Header.Set("Content-Type", contentType)
			}
			req.SetPathValue("id", itemID.String())
			w := httptest.NewRecorder()

			tt.route(h)(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantEmpty {
				assert.Empty(t, strings.TrimSpace(w.Body.String()))
			}
			for _, want := range tt.wantBody {
				assert.Contains(t, w.Body.String(), want)
			}
		})
	}
}

func TestUnitVisualHandlerMiddleware(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		off  bool
	}{
		{name: "on flags the request"},
		{name: "off leaves it unflagged", off: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := handlers.NewVisualHandlerInput{Logger: slog.New(slog.DiscardHandler)}
			if !tt.off {
				in.Visual = mocks.NewMockVisualSearcher(t)
			}
			var on bool
			next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { on = components.VisualSearchOn(r.Context()) })

			handlers.NewVisualHandler(in).Middleware(next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))

			require.Equal(t, !tt.off, on)
		})
	}
}

func similar(h *handlers.VisualHandler) http.HandlerFunc     { return h.Similar }
func duplicates(h *handlers.VisualHandler) http.HandlerFunc  { return h.Duplicates }
func markCopy(h *handlers.VisualHandler) http.HandlerFunc    { return h.MarkCopy }
func dismiss(h *handlers.VisualHandler) http.HandlerFunc     { return h.DismissDuplicate }
func searchPhoto(h *handlers.VisualHandler) http.HandlerFunc { return h.SearchPhoto }
func looksLike(h *handlers.VisualHandler) http.HandlerFunc   { return h.LooksLike }

func cmpMethod(method string) string {
	if method == "" {
		return http.MethodGet
	}
	return method
}

func jsonBody(raw string) func(*testing.T) (io.Reader, string) {
	return func(*testing.T) (io.Reader, string) { return strings.NewReader(raw), "application/json" }
}

func photoBody(data []byte) func(*testing.T) (io.Reader, string) {
	return func(t *testing.T) (io.Reader, string) {
		t.Helper()
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		part, err := w.CreateFormFile("photo", "photo.png")
		require.NoError(t, err)
		_, err = part.Write(data)
		require.NoError(t, err)
		require.NoError(t, w.Close())
		return &buf, w.FormDataContentType()
	}
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := range 4 {
		for y := range 4 {
			img.Set(x, y, color.RGBA{R: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}
