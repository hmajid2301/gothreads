package middleware

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	servicemocks "gothreads/internal/service/mocks"
	httpauth "gothreads/internal/transport/http/auth"
)

func TestAuthMiddleware_Middleware_NoTokenRedirects(t *testing.T) {
	t.Parallel()

	mw := NewAuthMiddleware(AuthMiddlewareConfig{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	req := httptest.NewRequest(http.MethodGet, "/wardrobe", nil)
	w := httptest.NewRecorder()
	called := false

	mw.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	})).ServeHTTP(w, req)

	require.False(t, called)
	require.Equal(t, http.StatusFound, w.Code)
	require.Equal(t, "/login", w.Result().Header.Get("Location"))
}

func TestAuthMiddleware_Middleware_ValidJWTBearerTokenSetsUser(t *testing.T) {
	t.Parallel()

	store := servicemocks.NewMockUserStore(t)
	user := service.User{ID: uuid.Must(uuid.NewV7())}
	store.EXPECT().GetUserByOAuthSub(mock.Anything, "oauth-sub").Return(user, nil)

	provider := gothreadstest.NewTestOIDCProvider(t, "default")
	mw := NewAuthMiddleware(AuthMiddlewareConfig{
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		UserLookup:   service.NewAuthService(store),
		UserUpsert:   service.NewAuthService(store),
		OIDCVerifier: provider.Verifier(t),
	})

	req := httptest.NewRequest(http.MethodGet, "/wardrobe", nil)
	req.Header.Set("Authorization", "Bearer "+provider.IssueToken(t, map[string]any{"sub": "oauth-sub", "email": "user@example.com", "name": "User"}))
	w := httptest.NewRecorder()
	called := false

	mw.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		got := httpauth.MustGetFromContext(r.Context())
		require.True(t, got.IsAuthenticated)
		require.Equal(t, user.ID, got.UserID)
		require.Equal(t, "user@example.com", got.Email)
		require.Equal(t, "User", got.Name)
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(w, req)

	require.True(t, called)
	require.Equal(t, http.StatusNoContent, w.Code)
}

func TestAuthMiddleware_ResolveUser_MissingSub(t *testing.T) {
	t.Parallel()

	mw := NewAuthMiddleware(AuthMiddlewareConfig{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	req := httptest.NewRequest(http.MethodGet, "/wardrobe", nil)
	w := httptest.NewRecorder()

	_, ok := mw.resolveUser(w, req, map[string]any{"email": "user@example.com"})

	require.False(t, ok)
	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Contains(t, w.Body.String(), "missing sub claim")
}

func TestAuthMiddleware_ExtractToken(t *testing.T) {
	t.Parallel()

	mw := NewAuthMiddleware(AuthMiddlewareConfig{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})

	t.Run("prefers bearer header", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer token-from-header")
		req.AddCookie(&http.Cookie{Name: "access_token", Value: "token-from-cookie"})
		require.Equal(t, "token-from-header", mw.extractToken(req))
	})

	t.Run("falls back to cookie", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: "access_token", Value: "token-from-cookie"})
		require.Equal(t, "token-from-cookie", mw.extractToken(req))
	})
}

func TestAuthRedirect(t *testing.T) {
	t.Parallel()

	t.Run("htmx uses header", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("HX-Request", "true")
		w := httptest.NewRecorder()

		authRedirect(w, req)

		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "/login", w.Header().Get("HX-Redirect"))
	})

	t.Run("normal request redirects", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()

		authRedirect(w, req)

		require.Equal(t, http.StatusFound, w.Code)
		require.Equal(t, "/login", w.Result().Header.Get("Location"))
	})
}

func TestIsSecureRequest(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "localhost:8080"
	require.False(t, isSecureRequest(req))

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "example.com"
	require.True(t, isSecureRequest(req))
}

func TestAuthMiddleware_Middleware_InvalidNonJWTBearerTokenRefreshes(t *testing.T) {
	t.Parallel()

	store := servicemocks.NewMockUserStore(t)
	user := service.User{ID: uuid.Must(uuid.NewV7())}
	store.EXPECT().GetUserByOAuthSub(mock.Anything, "oauth-sub").Return(user, nil)

	provider := gothreadstest.NewTestOIDCProvider(t, "default")
	mw := NewAuthMiddleware(AuthMiddlewareConfig{
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		UserLookup:   service.NewAuthService(store),
		UserUpsert:   service.NewAuthService(store),
		OIDCVerifier: provider.Verifier(t),
		TokenRefresher: staticTokenRefresher{
			accessToken:  provider.IssueToken(t, map[string]any{"sub": "oauth-sub", "email": "user@example.com", "name": "User"}),
			refreshToken: "refresh-new",
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/wardrobe", nil)
	req.Header.Set("Authorization", "Bearer not-a-jwt")
	req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "refresh-old"})
	w := httptest.NewRecorder()
	called := false

	mw.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		got := httpauth.MustGetFromContext(r.Context())
		require.Equal(t, user.ID, got.UserID)
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(w, req)

	require.True(t, called)
	require.Equal(t, http.StatusNoContent, w.Code)
	cookies := w.Result().Cookies()
	require.Len(t, cookies, 2)
	require.Equal(t, "access_token", cookies[0].Name)
	require.Equal(t, "refresh_token", cookies[1].Name)
}

func TestAuthMiddleware_Middleware_InvalidNonJWTBearerTokenRedirectsWithoutRefresh(t *testing.T) {
	t.Parallel()

	provider := gothreadstest.NewTestOIDCProvider(t, "default")
	mw := NewAuthMiddleware(AuthMiddlewareConfig{
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		OIDCVerifier: provider.Verifier(t),
	})

	req := httptest.NewRequest(http.MethodGet, "/wardrobe", nil)
	req.Header.Set("Authorization", "Bearer not-a-jwt")
	w := httptest.NewRecorder()
	called := false

	mw.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(w, req)

	require.False(t, called)
	require.Equal(t, http.StatusFound, w.Code)
	require.Equal(t, "/login", w.Result().Header.Get("Location"))
}

func TestAuthMiddleware_ResolveUser_UpsertFailure(t *testing.T) {
	t.Parallel()

	lookup := servicemocks.NewMockUserStore(t)
	upsertStore := servicemocks.NewMockUserStore(t)
	lookup.EXPECT().GetUserByOAuthSub(mock.Anything, "oauth-sub").Return(service.User{}, assertiveErr("lookup failed"))
	upsertStore.EXPECT().GetUserByOAuthSub(mock.Anything, "oauth-sub").Return(service.User{}, assertiveErr("lookup failed"))

	mw := NewAuthMiddleware(AuthMiddlewareConfig{
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		UserLookup: service.NewAuthService(lookup),
		UserUpsert: service.NewAuthService(upsertStore),
	})
	req := httptest.NewRequest(http.MethodGet, "/wardrobe", nil)
	w := httptest.NewRecorder()

	_, ok := mw.resolveUser(w, req, map[string]any{"sub": "oauth-sub", "email": "user@example.com", "name": "User"})

	require.False(t, ok)
	require.Equal(t, http.StatusUnauthorized, w.Code)
	require.Contains(t, w.Body.String(), "user not found")
}

func TestAuthMiddleware_TryRefresh(t *testing.T) {
	t.Parallel()

	provider := gothreadstest.NewTestOIDCProvider(t, "default")
	mw := NewAuthMiddleware(AuthMiddlewareConfig{
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		OIDCVerifier: provider.Verifier(t),
		TokenRefresher: staticTokenRefresher{
			accessToken:  provider.IssueToken(t, map[string]any{"sub": "oauth-sub"}),
			refreshToken: "refresh-new",
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "localhost:8080"
	req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "refresh-old"})
	w := httptest.NewRecorder()

	ok, claims := mw.tryRefresh(w, req)

	require.True(t, ok)
	require.Equal(t, "oauth-sub", claims["sub"])
	cookies := w.Result().Cookies()
	require.Len(t, cookies, 2)
	require.Equal(t, "access_token", cookies[0].Name)
	require.Equal(t, "refresh_token", cookies[1].Name)
}

func TestAuthMiddleware_TryRefresh_FailureCases(t *testing.T) {
	t.Parallel()

	t.Run("missing refresh cookie", func(t *testing.T) {
		t.Parallel()
		mw := NewAuthMiddleware(AuthMiddlewareConfig{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		ok, claims := mw.tryRefresh(w, req)
		require.False(t, ok)
		require.Nil(t, claims)
	})

	t.Run("refresher failure", func(t *testing.T) {
		t.Parallel()
		mw := NewAuthMiddleware(AuthMiddlewareConfig{
			Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
			TokenRefresher: staticTokenRefresher{err: assertiveErr("refresh failed")},
		})
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "refresh-old"})
		w := httptest.NewRecorder()
		ok, claims := mw.tryRefresh(w, req)
		require.False(t, ok)
		require.Nil(t, claims)
	})

	t.Run("refreshed non JWT bearer token is rejected", func(t *testing.T) {
		t.Parallel()
		mw := NewAuthMiddleware(AuthMiddlewareConfig{
			Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
			TokenRefresher: staticTokenRefresher{accessToken: "bad-jwt"},
		})
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "refresh-old"})
		w := httptest.NewRecorder()
		ok, claims := mw.tryRefresh(w, req)
		require.False(t, ok)
		require.Nil(t, claims)
	})
}

func TestVerifyTokenClaims(t *testing.T) {
	t.Parallel()

	provider := gothreadstest.NewTestOIDCProvider(t, "default")
	claims, err := httpauth.VerifyTokenClaims(t.Context(), provider.Verifier(t), provider.IssueToken(t, map[string]any{"sub": "oauth-sub"}))
	require.NoError(t, err)
	require.Equal(t, "oauth-sub", claims["sub"])

	_, err = httpauth.VerifyTokenClaims(t.Context(), provider.Verifier(t), "bad-jwt")
	require.Error(t, err)
}

func TestUnitAuthMiddleware_CachesUserLookup(t *testing.T) {
	t.Parallel()

	store := servicemocks.NewMockUserStore(t)
	user := service.User{ID: uuid.Must(uuid.NewV7())}
	store.EXPECT().GetUserByOAuthSub(mock.Anything, "oauth-sub").Return(user, nil).Once()

	provider := gothreadstest.NewTestOIDCProvider(t, "default")
	mw := NewAuthMiddleware(AuthMiddlewareConfig{
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		UserLookup:   service.NewAuthService(store),
		UserUpsert:   service.NewAuthService(store),
		OIDCVerifier: provider.Verifier(t),
	})
	token := provider.IssueToken(t, map[string]any{"sub": "oauth-sub", "email": "user@example.com", "name": "User"})

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/wardrobe", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()

		mw.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got := httpauth.MustGetFromContext(r.Context())
			require.Equal(t, user.ID, got.UserID)
			w.WriteHeader(http.StatusNoContent)
		})).ServeHTTP(w, req)

		require.Equal(t, http.StatusNoContent, w.Code)
	}
}

func TestUnitAuthMiddleware_UserCacheExpires(t *testing.T) {
	t.Parallel()

	store := servicemocks.NewMockUserStore(t)
	user := service.User{ID: uuid.Must(uuid.NewV7())}
	store.EXPECT().GetUserByOAuthSub(mock.Anything, "oauth-sub").Return(user, nil).Twice()

	now := time.Now()
	provider := gothreadstest.NewTestOIDCProvider(t, "default")
	mw := NewAuthMiddleware(AuthMiddlewareConfig{
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		UserLookup:   service.NewAuthService(store),
		UserUpsert:   service.NewAuthService(store),
		OIDCVerifier: provider.Verifier(t),
		UserCacheTTL: time.Minute,
		Now:          func() time.Time { return now },
	})
	token := provider.IssueToken(t, map[string]any{"sub": "oauth-sub", "email": "user@example.com", "name": "User"})

	serve := func() {
		req := httptest.NewRequest(http.MethodGet, "/wardrobe", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		mw.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})).ServeHTTP(w, req)
		require.Equal(t, http.StatusNoContent, w.Code)
	}

	serve()
	now = now.Add(2 * time.Minute)
	serve()
}

type staticTokenRefresher struct {
	accessToken  string
	refreshToken string
	err          error
}

func (r staticTokenRefresher) RefreshToken(_ context.Context, _ string) (string, string, error) {
	return r.accessToken, r.refreshToken, r.err
}

type assertiveErr string

func (e assertiveErr) Error() string {
	return string(e)
}
