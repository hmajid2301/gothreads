package handlers_test

import (
	"context"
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
	"golang.org/x/crypto/bcrypt"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/ogcard"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitSharedHandler_Middleware(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		owner      service.ShareOwner
		wantShare  identity.Share
		resolveErr error
		wantStatus int
		wantNext   bool
		wantInBody string
	}{
		{name: "live link reaches handler with owner", owner: service.ShareOwner{Name: "Sam", OutfitID: &outfitID}, wantStatus: http.StatusOK, wantNext: true, wantShare: identity.Share{Token: "tok", OwnerName: "Sam", OutfitID: &outfitID}},
		{name: "owner showing sizes reaches context", owner: service.ShareOwner{Name: "Sam", OutfitID: &outfitID, ShowSizes: true}, wantStatus: http.StatusOK, wantNext: true, wantShare: identity.Share{Token: "tok", OwnerName: "Sam", OutfitID: &outfitID, ShowSizes: true}},
		{name: "old wardrobe link is not found", owner: service.ShareOwner{Name: "Sam"}, wantStatus: http.StatusNotFound, wantInBody: "isn't available"},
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
			})).Return(tt.owner, tt.resolveErr)

			var gotShare identity.Share
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotShare, _ = identity.GetShareFromContext(r.Context())
			})

			req := httptest.NewRequest(http.MethodGet, "/s/tok/outfits/"+outfitID.String(), nil)
			req.SetPathValue("token", "tok")
			req.SetPathValue("id", outfitID.String())
			w := httptest.NewRecorder()
			handler.Middleware(next).ServeHTTP(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
			if tt.wantNext {
				assert.Equal(t, tt.wantShare, gotShare)
				assert.Equal(t, "no-referrer", w.Header().Get("Referrer-Policy"))
			} else {
				assert.Zero(t, gotShare)
			}
		})
	}
}

func TestUnitSharedHandler_MiddlewareOutfitScope(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	otherID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		method       string
		path         string
		pathID       string
		wantStatus   int
		wantNext     bool
		wantLocation string
	}{
		{name: "root redirects to the outfit", method: http.MethodGet, path: "/s/tok", wantStatus: http.StatusFound, wantLocation: "/s/tok/outfits/" + outfitID.String()},
		{name: "the shared outfit is allowed", method: http.MethodGet, path: "/s/tok/outfits/" + outfitID.String(), pathID: outfitID.String(), wantStatus: http.StatusOK, wantNext: true},
		{name: "another outfit is hidden", method: http.MethodGet, path: "/s/tok/outfits/" + otherID.String(), pathID: otherID.String(), wantStatus: http.StatusNotFound},
		{name: "wardrobe is hidden", method: http.MethodGet, path: "/s/tok/wardrobe", wantStatus: http.StatusNotFound},
		{name: "outfit list is hidden", method: http.MethodGet, path: "/s/tok/outfits", wantStatus: http.StatusNotFound},
		{name: "item detail is hidden", method: http.MethodGet, path: "/s/tok/items/" + otherID.String(), pathID: otherID.String(), wantStatus: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, resolver, _ := setupSharedTest(t)
			resolver.EXPECT().ResolveShare(mock.Anything).Return(service.ShareOwner{Name: "Sam", OutfitID: &outfitID}, nil)

			var gotShare identity.Share
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotShare, _ = identity.GetShareFromContext(r.Context())
			})

			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.SetPathValue("token", "tok")
			if tt.pathID != "" {
				req.SetPathValue("id", tt.pathID)
			}
			w := httptest.NewRecorder()
			handler.Middleware(next).ServeHTTP(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantLocation, w.Header().Get("Location"))
			if tt.wantNext {
				assert.Equal(t, &outfitID, gotShare.OutfitID)
			} else {
				assert.Zero(t, gotShare)
			}
		})
	}
}

func TestUnitSharedHandler_MiddlewarePassword(t *testing.T) {
	t.Parallel()

	hash, err := bcrypt.GenerateFromPassword([]byte("hunter2"), bcrypt.MinCost)
	require.NoError(t, err)
	outfitID := uuid.Must(uuid.NewV7())
	outfitPath := "/s/tok/outfits/" + outfitID.String()
	owner := service.ShareOwner{Name: "Sam", PasswordHash: hash, OutfitID: &outfitID}
	validCookie := &http.Cookie{Name: "share_unlock", Value: owner.UnlockProof("tok")}

	tests := []struct {
		name         string
		method       string
		path         string
		form         url.Values
		cookie       *http.Cookie
		wantStatus   int
		wantNext     bool
		wantInBody   string
		wantLocation string
		wantCookie   bool
	}{
		{name: "locked link shows unlock form", method: http.MethodGet, path: outfitPath, wantStatus: http.StatusUnauthorized, wantInBody: "Sam shared this with a password"},
		{name: "valid cookie passes", method: http.MethodGet, path: outfitPath, cookie: validCookie, wantStatus: http.StatusOK, wantNext: true},
		{name: "forged cookie is rejected", method: http.MethodGet, path: outfitPath, cookie: &http.Cookie{Name: "share_unlock", Value: "forged"}, wantStatus: http.StatusUnauthorized},
		{name: "wrong password", method: http.MethodPost, path: "/s/tok/unlock", form: url.Values{"password": {"nope"}, "next": {outfitPath}}, wantStatus: http.StatusUnauthorized, wantInBody: "isn&#39;t right"},
		{
			name: "right password sets cookie and returns to the page", method: http.MethodPost, path: "/s/tok/unlock",
			form: url.Values{"password": {"hunter2"}, "next": {outfitPath}}, wantStatus: http.StatusSeeOther, wantLocation: outfitPath, wantCookie: true,
		},
		{
			name: "next outside the share is ignored", method: http.MethodPost, path: "/s/tok/unlock",
			form: url.Values{"password": {"hunter2"}, "next": {"https://evil.example"}}, wantStatus: http.StatusSeeOther, wantLocation: "/s/tok", wantCookie: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, resolver, _ := setupSharedTest(t)
			resolver.EXPECT().ResolveShare(mock.Anything).Return(owner, nil)

			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { nextCalled = true })

			var body *strings.Reader
			if tt.form != nil {
				body = strings.NewReader(tt.form.Encode())
			} else {
				body = strings.NewReader("")
			}
			req := httptest.NewRequest(tt.method, tt.path, body)
			if tt.form != nil {
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
			if tt.cookie != nil {
				req.AddCookie(tt.cookie)
			}
			req.SetPathValue("token", "tok")
			if tt.path == outfitPath {
				req.SetPathValue("id", outfitID.String())
			}
			w := httptest.NewRecorder()
			handler.Middleware(next).ServeHTTP(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantNext, nextCalled)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
			assert.Equal(t, tt.wantLocation, w.Header().Get("Location"))
			cookies := w.Result().Cookies()
			if tt.wantCookie {
				require.Len(t, cookies, 1)
				assert.Equal(t, owner.UnlockProof("tok"), cookies[0].Value)
				assert.Equal(t, "/s/tok", cookies[0].Path)
				assert.True(t, cookies[0].HttpOnly)
			} else {
				assert.Empty(t, cookies)
			}
		})
	}
}

func TestUnitSharedHandler_LockedLinkOGTags(t *testing.T) {
	t.Parallel()

	hash, err := bcrypt.GenerateFromPassword([]byte("hunter2"), bcrypt.MinCost)
	require.NoError(t, err)
	outfitID := uuid.Must(uuid.NewV7())
	collectionID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		owner     service.ShareOwner
		path      string
		pathID    string
		want      []string
		wantNotIn []string
	}{
		{
			name:  "outfit share gets a generic title only",
			owner: service.ShareOwner{Name: "Sam", PasswordHash: hash, OutfitID: &outfitID},
			path:  "/s/tok/outfits/" + outfitID.String(), pathID: outfitID.String(),
			want: []string{
				`<meta property="og:title" content="A shared outfit on go threads">`,
				`<meta property="og:url" content="https://threads.example/s/tok">`,
				`<meta name="twitter:card" content="summary">`,
			},
			wantNotIn: []string{"og:image", "og:description", "Sam"},
		},
		{
			name:  "share root is locked the same way",
			owner: service.ShareOwner{Name: "Sam", PasswordHash: hash, OutfitID: &outfitID},
			path:  "/s/tok",
			want:  []string{`<meta property="og:title" content="A shared outfit on go threads">`},
		},
		{
			name:      "collection share gets no tags",
			owner:     service.ShareOwner{Name: "Sam", PasswordHash: hash, CollectionID: &collectionID},
			path:      "/s/tok/collections/" + collectionID.String(),
			pathID:    collectionID.String(),
			wantNotIn: []string{`property="og:`, "twitter:card"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resolver := mocks.NewMockShareResolver(t)
			handler := handlers.NewSharedHandler(handlers.NewSharedHandlerInput{
				Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
				Resolver:      resolver,
				PublicBaseURL: "https://threads.example",
			})
			resolver.EXPECT().ResolveShare(mock.Anything).Return(tt.owner, nil)

			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.SetPathValue("token", "tok")
			if tt.pathID != "" {
				req.SetPathValue("id", tt.pathID)
			}
			w := httptest.NewRecorder()
			handler.Middleware(http.NotFoundHandler()).ServeHTTP(w, req)

			require.Equal(t, http.StatusUnauthorized, w.Code)
			head := w.Body.String()[:strings.Index(w.Body.String(), "</head>")]
			for _, s := range tt.want {
				assert.Contains(t, head, s)
			}
			for _, s := range tt.wantNotIn {
				assert.NotContains(t, head, s)
			}
		})
	}
}

func TestUnitSharedHandler_MiddlewarePasswordRateLimit(t *testing.T) {
	t.Parallel()

	handler, resolver, _ := setupSharedTest(t)
	resolver.EXPECT().ResolveShare(mock.Anything).Return(service.ShareOwner{Name: "Sam", PasswordHash: []byte("$2a$04$invalidinvalidinvalidinvalidinvalidinvalidinvalidinv")}, nil)

	codes := make([]int, 0, 11)
	for range 11 {
		req := httptest.NewRequest(http.MethodPost, "/s/tok/unlock", strings.NewReader("password=nope"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetPathValue("token", "tok")
		w := httptest.NewRecorder()
		handler.Middleware(http.NotFoundHandler()).ServeHTTP(w, req)
		codes = append(codes, w.Code)
	}

	assert.Equal(t, http.StatusUnauthorized, codes[9])
	assert.Equal(t, http.StatusTooManyRequests, codes[10])
}

func TestUnitSharedHandler_ShowOutfit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	outfit := service.Outfit{ID: outfitID, Name: "Weekend", Favourite: true, Items: []service.Item{{ID: itemID, Name: "Blue Shirt", Category: "Tops", Favourite: true}}}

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
			name: "items are not links and there are no actions", pathID: outfitID.String(), callSvc: true,
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"Weekend", "Blue Shirt", "Sam", "outfit", `id="shared-receipt"`, `aria-label="QR code to the shared outfit"`},
			wantNotInBody: []string{`href="/items/`, "/s/tok/items/", `href="/s/tok/outfits"`, "/wardrobe", "Wear Today", "Delete", "hx-delete", `aria-label="Favourite"`, "/favourite"},
		},
		{name: "not visible", pathID: outfitID.String(), callSvc: true, err: service.ErrOutfitNotFound, wantStatus: http.StatusNotFound},
		{name: "error", pathID: outfitID.String(), callSvc: true, err: assert.AnError, wantStatus: http.StatusInternalServerError},
		{name: "invalid id", pathID: "nope", wantStatus: http.StatusNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, _, outfits := setupSharedTest(t)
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

func TestUnitSharedHandler_ShowSizesPropagation(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	outfit := service.Outfit{ID: outfitID, Name: "Weekend", Items: []service.Item{{
		ID: uuid.Must(uuid.NewV7()), Name: "Coat", Category: "Outerwear",
		Size: service.ItemSize{Main: &service.Size{System: service.SizeUKTailored, Value: "38R"}},
	}}}

	tests := []struct {
		name      string
		showSizes bool
	}{
		{name: "owner shows sizes", showSizes: true},
		{name: "owner hides sizes"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, resolver, outfits := setupSharedTest(t)
			resolver.EXPECT().ResolveShare(mock.Anything).Return(service.ShareOwner{Name: "Sam", OutfitID: &outfitID, ShowSizes: tt.showSizes}, nil)
			outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(outfit, nil)

			mux := http.NewServeMux()
			mux.Handle("GET /s/{token}/outfits/{id}", handler.Middleware(http.HandlerFunc(handler.ShowOutfit)))
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/s/tok/outfits/"+outfitID.String(), nil))

			require.Equal(t, http.StatusOK, w.Code)
			if tt.showSizes {
				assert.Contains(t, w.Body.String(), "UK 38R")
			} else {
				assert.NotContains(t, w.Body.String(), "UK 38R")
			}
		})
	}
}

func TestUnitSharedHandler_ShowOutfitOGURLs(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())
	outfit := service.Outfit{ID: outfitID, Name: "Weekend", Cover: "/images/outfits/u/cover.jpg"}

	tests := []struct {
		name          string
		publicBaseURL string
		host          string
		wantBase      string
	}{
		{name: "configured public base url", publicBaseURL: "https://threads.example", host: "internal:9090", wantBase: "https://threads.example"},
		{name: "falls back to the request host", host: "threads.example", wantBase: "https://threads.example"},
		{name: "plain http on localhost", host: "localhost:9072", wantBase: "http://localhost:9072"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resolver := mocks.NewMockShareResolver(t)
			outfits := mocks.NewMockOutfitService(t)
			handler := handlers.NewSharedHandler(handlers.NewSharedHandlerInput{
				Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
				Resolver:      resolver,
				Outfits:       outfits,
				PublicBaseURL: tt.publicBaseURL,
			})
			resolver.EXPECT().ResolveShare(mock.Anything).Return(service.ShareOwner{Name: "Sam", OutfitID: &outfitID}, nil)
			outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(outfit, nil)

			mux := http.NewServeMux()
			mux.Handle("GET /s/{token}/outfits/{id}", handler.Middleware(http.HandlerFunc(handler.ShowOutfit)))
			req := httptest.NewRequest(http.MethodGet, "/s/tok/outfits/"+outfitID.String(), nil)
			req.Host = tt.host
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)

			require.Equal(t, http.StatusOK, w.Code)
			assert.Contains(t, w.Body.String(), fmt.Sprintf(`<meta property="og:url" content="%s/s/tok">`, tt.wantBase))
			assert.Contains(t, w.Body.String(), fmt.Sprintf(`<meta property="og:image" content="%s/images/outfits/u/cover.jpg">`, tt.wantBase))
		})
	}
}

func TestUnitSharedHandler_OGImage(t *testing.T) {
	t.Parallel()

	ownerID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	collectionID := uuid.Must(uuid.NewV7())
	hash, err := bcrypt.GenerateFromPassword([]byte("hunter2"), bcrypt.MinCost)
	require.NoError(t, err)
	locked := service.ShareOwner{ID: ownerID, Name: "Sam", OutfitID: &outfitID, PasswordHash: hash}
	open := service.ShareOwner{ID: ownerID, Name: "Sam", OutfitID: &outfitID}
	outfit := service.Outfit{ID: outfitID, Name: "Office Friday", Cover: "/images/outfits/u/cover.jpg"}
	card := ogcard.PNG{Data: []byte("\x89PNG fake")}
	etag := fmt.Sprintf(`W/"%s"`, components.OutfitOGCard(components.OutfitOGCardInput{Outfit: outfit, Owner: "Sam"}).Version())
	forOutfit := mock.MatchedBy(func(in ogcard.PNGInput) bool {
		return in.OwnerID == ownerID && in.OutfitID == outfitID && in.Card.Name == "Office Friday" && in.Card.Owner == "by Sam" && in.Card.HeroKey == "outfits/u/cover.jpg"
	})
	renders := func(img ogcard.PNG) func(*mocks.MockOutfitService, *mocks.MockSharedOGCards) {
		return func(outfits *mocks.MockOutfitService, cards *mocks.MockSharedOGCards) {
			outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(outfit, nil)
			cards.EXPECT().PNG(mock.Anything, forOutfit).Return(img, nil)
		}
	}

	tests := []struct {
		name        string
		method      string
		owner       service.ShareOwner
		unlocked    bool
		ifNoneMatch string
		setup       func(outfits *mocks.MockOutfitService, cards *mocks.MockSharedOGCards)
		wantStatus  int
		wantPNG     bool
		wantCache   string
		wantETag    string
	}{
		{
			name:       "serves the token's outfit card",
			method:     http.MethodGet,
			owner:      open,
			setup:      renders(card),
			wantStatus: http.StatusOK,
			wantPNG:    true,
			wantCache:  "public, max-age=86400",
			wantETag:   etag,
		},
		{
			name:       "HEAD from a link unfurler",
			method:     http.MethodHead,
			owner:      open,
			setup:      renders(card),
			wantStatus: http.StatusOK,
			wantPNG:    true,
			wantCache:  "public, max-age=86400",
			wantETag:   etag,
		},
		{
			name:        "a matching ETag is not modified",
			method:      http.MethodGet,
			owner:       open,
			ifNoneMatch: etag,
			setup: func(outfits *mocks.MockOutfitService, _ *mocks.MockSharedOGCards) {
				outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(outfit, nil)
			},
			wantStatus: http.StatusNotModified,
			wantETag:   etag,
		},
		{
			name:        "a stale ETag gets the new card",
			method:      http.MethodGet,
			owner:       open,
			ifNoneMatch: `W/"0000000000000000"`,
			setup:       renders(card),
			wantStatus:  http.StatusOK,
			wantPNG:     true,
			wantCache:   "public, max-age=86400",
			wantETag:    etag,
		},
		{
			name:       "a card missing a photo after a storage error is not cached",
			method:     http.MethodGet,
			owner:      open,
			setup:      renders(ogcard.PNG{Data: card.Data, Degraded: true}),
			wantStatus: http.StatusOK,
			wantPNG:    true,
			wantCache:  "no-store",
		},
		{
			name:        "unlocked password links are never stored by shared caches",
			method:      http.MethodGet,
			owner:       locked,
			unlocked:    true,
			ifNoneMatch: etag,
			setup:       renders(card),
			wantStatus:  http.StatusOK,
			wantPNG:     true,
			wantCache:   "private, no-store",
		},
		{
			name:   "deleted outfit is not found",
			method: http.MethodGet,
			owner:  open,
			setup: func(outfits *mocks.MockOutfitService, _ *mocks.MockSharedOGCards) {
				outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{}, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:   "render failure is a server error",
			method: http.MethodGet,
			owner:  open,
			setup: func(outfits *mocks.MockOutfitService, cards *mocks.MockSharedOGCards) {
				outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(outfit, nil)
				cards.EXPECT().PNG(mock.Anything, forOutfit).Return(ogcard.PNG{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
		{
			name:       "collection links have no card",
			method:     http.MethodGet,
			owner:      service.ShareOwner{ID: ownerID, Name: "Sam", CollectionID: &collectionID},
			setup:      func(*mocks.MockOutfitService, *mocks.MockSharedOGCards) {},
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "password links stay locked",
			method:     http.MethodGet,
			owner:      locked,
			setup:      func(*mocks.MockOutfitService, *mocks.MockSharedOGCards) {},
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			resolver := mocks.NewMockShareResolver(t)
			outfits := mocks.NewMockOutfitService(t)
			cards := mocks.NewMockSharedOGCards(t)
			handler := handlers.NewSharedHandler(handlers.NewSharedHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Resolver: resolver, Outfits: outfits, OGCards: cards,
			})
			resolver.EXPECT().ResolveShare(mock.Anything).Return(tt.owner, nil)
			tt.setup(outfits, cards)
			mux := http.NewServeMux()
			mux.Handle("GET /s/{token}/og.png", handler.Middleware(http.HandlerFunc(handler.OGImage)))
			req := httptest.NewRequest(tt.method, "/s/tok/og.png?v=abc", nil)
			if tt.unlocked {
				req.AddCookie(&http.Cookie{Name: "share_unlock", Value: tt.owner.UnlockProof("tok")})
			}
			if tt.ifNoneMatch != "" {
				req.Header.Set("If-None-Match", tt.ifNoneMatch)
			}

			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantETag, w.Header().Get("ETag"))
			if !tt.wantPNG {
				assert.NotEqual(t, "image/png", w.Header().Get("Content-Type"))
				return
			}
			assert.Equal(t, "image/png", w.Header().Get("Content-Type"))
			assert.Equal(t, tt.wantCache, w.Header().Get("Cache-Control"))
			assert.Equal(t, fmt.Sprintf("%d", len(card.Data)), w.Header().Get("Content-Length"))
			if tt.method == http.MethodGet {
				assert.Equal(t, card.Data, w.Body.Bytes())
			}
		})
	}
}

func TestUnitSharedHandler_NotFound(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		path string
	}{
		{name: "share root", path: "/s/tok"},
		{name: "old wardrobe page", path: "/s/tok/wardrobe"},
		{name: "old item page", path: "/s/tok/items/1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, _, _ := setupSharedTest(t)
			w := httptest.NewRecorder()
			handler.NotFound(w, sharedRequest(t, tt.path))

			assert.Equal(t, http.StatusNotFound, w.Code)
			assert.Contains(t, w.Body.String(), "This link isn")
			assert.NotContains(t, w.Body.String(), "/items/uploads")
		})
	}
}

func setupSharedTest(t *testing.T) (*handlers.SharedHandler, *mocks.MockShareResolver, *mocks.MockOutfitService) {
	t.Helper()

	resolver := mocks.NewMockShareResolver(t)
	outfits := mocks.NewMockOutfitService(t)
	h := handlers.NewSharedHandler(handlers.NewSharedHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Resolver: resolver,
		Outfits:  outfits,
	})
	return h, resolver, outfits
}

func sharedRequest(t *testing.T, target string) *http.Request {
	t.Helper()

	req := httptest.NewRequest(http.MethodGet, target, nil)
	return req.WithContext(identity.SetShareInContext(t.Context(), identity.Share{Token: "tok", OwnerName: "Sam"}))
}
