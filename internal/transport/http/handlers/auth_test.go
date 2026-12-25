package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	servicemocks "gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/views/components"
)

func TestAuthHandler_Login(t *testing.T) {
	t.Parallel()

	handler := NewAuthHandler(
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		nil,
		AuthConfig{ClientID: "client-id", AuthorizeURL: "https://issuer.example.com/auth"},
	)

	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.Host = "localhost:8080"
	w := httptest.NewRecorder()

	handler.Login(w, req)

	res := w.Result()
	require.Equal(t, http.StatusFound, res.StatusCode)
	require.Contains(t, res.Header.Get("Location"), "https://issuer.example.com/auth?")
	require.Contains(t, res.Header.Get("Location"), "client_id=client-id")
	require.Contains(t, res.Header.Get("Location"), "redirect_uri=http%3A%2F%2Flocalhost%3A8080%2Fcallback")
	require.Contains(t, res.Header.Get("Location"), "scope=openid+email+profile")

	location, err := url.Parse(res.Header.Get("Location"))
	require.NoError(t, err)
	require.Equal(t, "S256", location.Query().Get("code_challenge_method"))

	cookies := map[string]*http.Cookie{}
	for _, c := range res.Cookies() {
		cookies[c.Name] = c
	}
	require.Len(t, cookies, 2)
	for _, name := range []string{"oauth_state", "oauth_verifier"} {
		require.Contains(t, cookies, name)
		require.NotEmpty(t, cookies[name].Value)
		require.True(t, cookies[name].HttpOnly)
		require.False(t, cookies[name].Secure)
	}
	require.Equal(t, oauth2.S256ChallengeFromVerifier(cookies["oauth_verifier"].Value), location.Query().Get("code_challenge"))
}

func TestAuthHandler_Logout(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		endSession   string
		host         string
		wantLocation string
	}{
		{name: "no end session endpoint", host: "example.com", wantLocation: "/login"},
		{
			name:         "ends the provider session",
			endSession:   "https://issuer.example.com/end",
			host:         "example.com",
			wantLocation: "https://issuer.example.com/end?client_id=client-id&post_logout_redirect_uri=https%3A%2F%2Fexample.com%2Flogin",
		},
		{
			name:         "local http origin",
			endSession:   "http://localhost:8090/default/endsession",
			host:         "localhost:8080",
			wantLocation: "http://localhost:8090/default/endsession?client_id=client-id&post_logout_redirect_uri=http%3A%2F%2Flocalhost%3A8080%2Flogin",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler := NewAuthHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, AuthConfig{ClientID: "client-id", EndSessionURL: tt.endSession})
			req := httptest.NewRequest(http.MethodGet, "/logout", nil)
			req.Host = tt.host
			w := httptest.NewRecorder()

			handler.Logout(w, req)

			res := w.Result()
			require.Equal(t, http.StatusFound, res.StatusCode)
			require.Equal(t, tt.wantLocation, res.Header.Get("Location"))

			cookies := res.Cookies()
			require.Len(t, cookies, 3)
			for _, cookie := range cookies {
				require.Equal(t, -1, cookie.MaxAge)
				require.Equal(t, cookie.Name != "user_id", cookie.HttpOnly)
			}
		})
	}
}

func TestAuthHandler_ParseToken(t *testing.T) {
	t.Parallel()

	provider := gothreadstest.NewTestOIDCProvider(t, "default")
	handler := NewAuthHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, AuthConfig{OIDCVerifier: provider.Verifier(t)})
	token := provider.IssueToken(t, map[string]any{"sub": "oauth-sub", "email": "user@example.com", "name": "User"})

	claims, err := handler.parseToken(t.Context(), token)
	require.NoError(t, err)
	require.Equal(t, "oauth-sub", claims["sub"])
	require.Equal(t, "user@example.com", claims["email"])
}

func TestAuthHandler_GetOrCreateUser(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	claims := map[string]any{"sub": "oauth-sub", "email": "user@example.com", "name": "User"}
	user := service.User{ID: uuid.Must(uuid.NewV7()), Email: "user@example.com", Name: "User"}

	t.Run("returns existing user", func(t *testing.T) {
		t.Parallel()

		store := servicemocks.NewMockUserStore(t)
		store.EXPECT().GetUserByOAuthSub(t.Context(), "oauth-sub").Return(user, nil)

		handler := NewAuthHandler(logger, service.NewAuthService(store), AuthConfig{})
		got, err := handler.getOrCreateUser(t.Context(), claims)
		require.NoError(t, err)
		require.Equal(t, user.ID, got.ID)
		require.Equal(t, user.Email, got.Email)
		require.Equal(t, user.Name, got.Name)
	})

	t.Run("creates user when missing", func(t *testing.T) {
		t.Parallel()

		serviceStore := servicemocks.NewMockUserStore(t)
		serviceStore.EXPECT().GetUserByOAuthSub(t.Context(), "oauth-sub").Return(service.User{}, service.ErrNotFound)
		serviceStore.EXPECT().GetUserByEmail(t.Context(), "user@example.com").Return(service.User{}, service.ErrNotFound)
		serviceStore.EXPECT().UpsertUser(t.Context(), "user@example.com", "User", "oauth-sub").Return(user, nil)

		handler := NewAuthHandler(logger, service.NewAuthService(serviceStore), AuthConfig{})
		got, err := handler.getOrCreateUser(t.Context(), claims)
		require.NoError(t, err)
		require.Equal(t, user.ID, got.ID)
		require.Equal(t, user.Email, got.Email)
		require.Equal(t, user.Name, got.Name)
	})
}

func TestAuthHandler_IsSecureRequest(t *testing.T) {
	t.Parallel()

	handler := NewAuthHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, AuthConfig{})

	tests := []struct {
		name string
		host string
		want bool
	}{
		{name: "localhost over http is insecure", host: "localhost:8080", want: false},
		{name: "loopback over http is insecure", host: "127.0.0.1:8080", want: false},
		{name: "non-local host is secure", host: "example.com", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Host = tt.host
			require.Equal(t, tt.want, handler.isSecureRequest(req))
		})
	}
}

func TestUnitProviderName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want string
	}{
		{in: "authentik", want: "Authentik"},
		{in: "keycloak", want: "Keycloak"},
		{in: "Authentik", want: "Authentik"},
		{in: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, providerName(tt.in))
		})
	}
}

func TestAuthHandler_ShowLogin(t *testing.T) {
	t.Parallel()

	handler := NewAuthHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, AuthConfig{Provider: "authentik"})
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.Host = "wardrobe.ahmed.home"
	w := httptest.NewRecorder()

	handler.ShowLogin(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	body := w.Body.String()
	require.Contains(t, body, "Login")
	require.Contains(t, body, "Continue with Authentik")
	require.Contains(t, body, "wardrobe.ahmed.home")

	var found bool
	for _, v := range components.LoginGophers() {
		if strings.Contains(body, fmt.Sprintf("/static/img/gopher/%s.svg", v)) {
			found = true
		}
	}
	require.True(t, found, "login page should show one of the login gophers")
}

func TestAuthHandler_Callback(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	provider := gothreadstest.NewTestOIDCProvider(t, "client-id")
	user := service.User{ID: uuid.Must(uuid.NewV7())}

	t.Run("missing state cookie", func(t *testing.T) {
		t.Parallel()

		handler := NewAuthHandler(logger, nil, AuthConfig{})
		req := httptest.NewRequest(http.MethodGet, "/callback?state=ok&code=abc", nil)
		w := httptest.NewRecorder()

		handler.Callback(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Contains(t, w.Body.String(), "missing state cookie")
	})

	t.Run("state mismatch", func(t *testing.T) {
		t.Parallel()

		handler := NewAuthHandler(logger, nil, AuthConfig{})
		req := httptest.NewRequest(http.MethodGet, "/callback?state=bad&code=abc", nil)
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "ok"})
		w := httptest.NewRecorder()

		handler.Callback(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Contains(t, w.Body.String(), "state mismatch")
	})

	t.Run("missing verifier cookie", func(t *testing.T) {
		t.Parallel()

		handler := NewAuthHandler(logger, nil, AuthConfig{})
		req := httptest.NewRequest(http.MethodGet, "/callback?state=ok&code=abc", nil)
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "ok"})
		w := httptest.NewRecorder()

		handler.Callback(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Contains(t, w.Body.String(), "missing verifier cookie")
	})

	t.Run("missing code", func(t *testing.T) {
		t.Parallel()

		handler := NewAuthHandler(logger, nil, AuthConfig{})
		req := httptest.NewRequest(http.MethodGet, "/callback?state=ok", nil)
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "ok"})
		req.AddCookie(&http.Cookie{Name: "oauth_verifier", Value: "v"})
		w := httptest.NewRecorder()

		handler.Callback(w, req)

		require.Equal(t, http.StatusBadRequest, w.Code)
		require.Contains(t, w.Body.String(), "missing code")
	})

	t.Run("exchange code failure", func(t *testing.T) {
		t.Parallel()

		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}))
		defer tokenServer.Close()

		handler := NewAuthHandler(logger, nil, AuthConfig{
			ClientID:     "client-id",
			ClientSecret: "client-secret",
			TokenURL:     tokenServer.URL,
			OIDCVerifier: provider.Verifier(t),
		})
		req := httptest.NewRequest(http.MethodGet, "/callback?state=ok&code=abc", nil)
		req.Host = "localhost:8080"
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "ok"})
		req.AddCookie(&http.Cookie{Name: "oauth_verifier", Value: "v"})
		w := httptest.NewRecorder()

		handler.Callback(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
		require.Contains(t, w.Body.String(), "failed to exchange code")
	})

	t.Run("rejects non JWT bearer access token", func(t *testing.T) {
		t.Parallel()

		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewEncoder(w).Encode(tokenResponse{AccessToken: "bad-jwt"}))
		}))
		defer tokenServer.Close()

		handler := NewAuthHandler(logger, nil, AuthConfig{
			ClientID:     "client-id",
			ClientSecret: "client-secret",
			TokenURL:     tokenServer.URL,
			OIDCVerifier: provider.Verifier(t),
		})
		req := httptest.NewRequest(http.MethodGet, "/callback?state=ok&code=abc", nil)
		req.Host = "localhost:8080"
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "ok"})
		req.AddCookie(&http.Cookie{Name: "oauth_verifier", Value: "v"})
		w := httptest.NewRecorder()

		handler.Callback(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
		require.Contains(t, w.Body.String(), "failed to parse token")
	})

	t.Run("get or create user failure", func(t *testing.T) {
		t.Parallel()

		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewEncoder(w).Encode(tokenResponse{
				AccessToken: provider.IssueToken(t, map[string]any{"sub": "oauth-sub", "email": "user@example.com", "name": "User"}),
			}))
		}))
		defer tokenServer.Close()

		store := servicemocks.NewMockUserStore(t)
		store.EXPECT().GetUserByOAuthSub(mock.Anything, "oauth-sub").Return(service.User{}, assertiveHandlerErr("boom"))

		handler := NewAuthHandler(logger, service.NewAuthService(store), AuthConfig{
			ClientID:     "client-id",
			ClientSecret: "client-secret",
			TokenURL:     tokenServer.URL,
			OIDCVerifier: provider.Verifier(t),
		})
		req := httptest.NewRequest(http.MethodGet, "/callback?state=ok&code=abc", nil)
		req.Host = "localhost:8080"
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "ok"})
		req.AddCookie(&http.Cookie{Name: "oauth_verifier", Value: "v"})
		w := httptest.NewRecorder()

		handler.Callback(w, req)

		require.Equal(t, http.StatusInternalServerError, w.Code)
		require.Contains(t, w.Body.String(), "failed to get or create user")
	})

	t.Run("success sets cookies and redirects", func(t *testing.T) {
		t.Parallel()

		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, http.MethodPost, r.Method)
			require.NoError(t, r.ParseForm())
			require.Equal(t, "authorization_code", r.Form.Get("grant_type"))
			require.Equal(t, "abc", r.Form.Get("code"))
			require.Equal(t, "http://localhost:8080/callback", r.Form.Get("redirect_uri"))
			require.Equal(t, "v", r.Form.Get("code_verifier"))
			clientID, clientSecret, ok := r.BasicAuth()
			require.True(t, ok)
			require.Equal(t, "client-id", clientID)
			require.Equal(t, "client-secret", clientSecret)
			require.NoError(t, json.NewEncoder(w).Encode(tokenResponse{
				AccessToken:  provider.IssueToken(t, map[string]any{"sub": "oauth-sub", "email": "user@example.com", "name": "User"}),
				TokenType:    "Bearer",
				RefreshToken: "refresh-123",
			}))
		}))
		defer tokenServer.Close()

		store := servicemocks.NewMockUserStore(t)
		store.EXPECT().GetUserByOAuthSub(mock.Anything, "oauth-sub").Return(user, nil)

		handler := NewAuthHandler(logger, service.NewAuthService(store), AuthConfig{
			ClientID:     "client-id",
			ClientSecret: "client-secret",
			TokenURL:     tokenServer.URL,
			OIDCVerifier: provider.Verifier(t),
		})
		req := httptest.NewRequest(http.MethodGet, "/callback?state=ok&code=abc", nil)
		req.Host = "localhost:8080"
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "ok"})
		req.AddCookie(&http.Cookie{Name: "oauth_verifier", Value: "v"})
		w := httptest.NewRecorder()

		handler.Callback(w, req)

		res := w.Result()
		require.Equal(t, http.StatusFound, res.StatusCode)
		require.Equal(t, "/", res.Header.Get("Location"))
		cookies := res.Cookies()
		require.Len(t, cookies, 5)
		require.Equal(t, "oauth_state", cookies[0].Name)
		require.Equal(t, -1, cookies[0].MaxAge)
		require.Equal(t, "oauth_verifier", cookies[1].Name)
		require.Equal(t, -1, cookies[1].MaxAge)
		require.Equal(t, "access_token", cookies[2].Name)
		require.Equal(t, "refresh_token", cookies[3].Name)
		require.Equal(t, "user_id", cookies[4].Name)
	})
}

func TestAuthHandler_RefreshToken(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("returns bearer JWT access token", func(t *testing.T) {
		t.Parallel()

		provider := gothreadstest.NewTestOIDCProvider(t, "client-id")
		jwtAccessToken := provider.IssueToken(t, map[string]any{"sub": "oauth-sub", "email": "user@example.com", "name": "User"})

		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, r.ParseForm())
			require.Equal(t, "refresh_token", r.Form.Get("grant_type"))
			require.Equal(t, "refresh-123", r.Form.Get("refresh_token"))
			require.NoError(t, json.NewEncoder(w).Encode(tokenResponse{AccessToken: jwtAccessToken, TokenType: "Bearer", RefreshToken: "new-refresh"}))
		}))
		defer tokenServer.Close()

		handler := NewAuthHandler(logger, nil, AuthConfig{ClientID: "client-id", ClientSecret: "client-secret", TokenURL: tokenServer.URL, OIDCVerifier: provider.Verifier(t)})
		access, refresh, err := handler.RefreshToken(t.Context(), "refresh-123")
		require.NoError(t, err)
		require.Equal(t, jwtAccessToken, access)
		require.Equal(t, "new-refresh", refresh)

		claims, err := handler.parseToken(t.Context(), access)
		require.NoError(t, err)
		require.Equal(t, "oauth-sub", claims["sub"])
	})

	t.Run("non-200 response", func(t *testing.T) {
		t.Parallel()

		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}))
		defer tokenServer.Close()

		handler := NewAuthHandler(logger, nil, AuthConfig{ClientID: "client-id", ClientSecret: "client-secret", TokenURL: tokenServer.URL})
		_, _, err := handler.RefreshToken(t.Context(), "refresh-123")
		require.EqualError(t, err, "token endpoint returned status 502")
	})

	t.Run("invalid json", func(t *testing.T) {
		t.Parallel()

		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("not-json"))
		}))
		defer tokenServer.Close()

		handler := NewAuthHandler(logger, nil, AuthConfig{ClientID: "client-id", ClientSecret: "client-secret", TokenURL: tokenServer.URL})
		_, _, err := handler.RefreshToken(t.Context(), "refresh-123")
		require.ErrorContains(t, err, "decode token response")
	})
}

func TestAuthHandler_ExchangeCode(t *testing.T) {
	t.Parallel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("sends the PKCE verifier", func(t *testing.T) {
		t.Parallel()

		var form url.Values
		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = r.ParseForm()
			form = r.PostForm
			_, _ = w.Write([]byte(`{"access_token":"at"}`))
		}))
		defer tokenServer.Close()

		handler := NewAuthHandler(logger, nil, AuthConfig{ClientID: "client-id", ClientSecret: "client-secret", TokenURL: tokenServer.URL})
		_, err := handler.exchangeCode(t.Context(), exchangeCodeInput{Code: "abc", RedirectURL: "http://localhost/callback", Verifier: "the-verifier"})
		require.NoError(t, err)
		require.Equal(t, "the-verifier", form.Get("code_verifier"))
		require.Equal(t, "abc", form.Get("code"))
	})

	t.Run("non-200 response", func(t *testing.T) {
		t.Parallel()

		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("denied"))
		}))
		defer tokenServer.Close()

		handler := NewAuthHandler(logger, nil, AuthConfig{ClientID: "client-id", ClientSecret: "client-secret", TokenURL: tokenServer.URL})
		_, err := handler.exchangeCode(t.Context(), exchangeCodeInput{Code: "abc", RedirectURL: "http://localhost/callback", Verifier: "v"})
		require.EqualError(t, err, "token endpoint returned status 401")
	})

	t.Run("invalid json", func(t *testing.T) {
		t.Parallel()

		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("not-json"))
		}))
		defer tokenServer.Close()

		handler := NewAuthHandler(logger, nil, AuthConfig{ClientID: "client-id", ClientSecret: "client-secret", TokenURL: tokenServer.URL})
		_, err := handler.exchangeCode(t.Context(), exchangeCodeInput{Code: "abc", RedirectURL: "http://localhost/callback", Verifier: "v"})
		require.ErrorContains(t, err, "decode token response")
	})
}

type assertiveHandlerErr string

func (e assertiveHandlerErr) Error() string {
	return string(e)
}
