package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	httpauth "gothreads/internal/transport/http/auth"
)

type UserLookup interface {
	GetUserByOAuthSub(ctx context.Context, subject string) (service.User, error)
}

type UserUpsert interface {
	UpsertUserFromOAuth(ctx context.Context, sub, email, name string) (service.User, error)
}

type TokenRefresher interface {
	RefreshToken(ctx context.Context, refreshToken string) (accessToken, newRefreshToken string, err error)
}

type AuthMiddleware struct {
	logger         *slog.Logger
	verifier       *oidc.IDTokenVerifier
	userLookup     UserLookup
	userUpsert     UserUpsert
	tokenRefresher TokenRefresher

	now          func() time.Time
	userCacheTTL time.Duration
	mu           sync.Mutex
	users        map[string]cachedUser
}

type cachedUser struct {
	userID    uuid.UUID
	fetchedAt time.Time
}

const defaultUserCacheTTL = 5 * time.Minute

type AuthMiddlewareConfig struct {
	Logger         *slog.Logger
	OIDCVerifier   *oidc.IDTokenVerifier
	UserLookup     UserLookup
	UserUpsert     UserUpsert
	TokenRefresher TokenRefresher
	UserCacheTTL   time.Duration
	Now            func() time.Time
}

func NewAuthMiddleware(config AuthMiddlewareConfig) *AuthMiddleware {
	now := config.Now
	if now == nil {
		now = time.Now
	}
	ttl := config.UserCacheTTL
	if ttl <= 0 {
		ttl = defaultUserCacheTTL
	}
	return &AuthMiddleware{
		logger:         config.Logger,
		verifier:       config.OIDCVerifier,
		userLookup:     config.UserLookup,
		userUpsert:     config.UserUpsert,
		tokenRefresher: config.TokenRefresher,
		now:            now,
		userCacheTTL:   ttl,
		users:          make(map[string]cachedUser),
	}
}

func (m *AuthMiddleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenStr := m.extractToken(r)
		if tokenStr == "" {
			authRedirect(w, r)
			return
		}

		claims, err := httpauth.VerifyTokenClaims(r.Context(), m.verifier, tokenStr)
		if err != nil {
			m.logger.DebugContext(r.Context(), "token parse failed", slog.Any("error", err))
			refreshed, refreshClaims := m.tryRefresh(w, r)
			if !refreshed {
				authRedirect(w, r)
				return
			}
			claims = refreshClaims
		}

		user, ok := m.resolveUser(w, r, claims)
		if !ok {
			return
		}

		ctx := identity.SetInContext(r.Context(), user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (m *AuthMiddleware) resolveUser(w http.ResponseWriter, r *http.Request, claims map[string]any) (identity.User, bool) {
	sub, ok := claims["sub"].(string)
	if !ok {
		http.Error(w, "missing sub claim", http.StatusUnauthorized)
		return identity.User{}, false
	}

	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)

	if userID, ok := m.cachedUserID(sub); ok {
		return identity.User{UserID: userID, Name: name, Email: email, IsAuthenticated: true}, true
	}

	user, err := m.userLookup.GetUserByOAuthSub(r.Context(), sub)
	if err != nil {
		user, err = m.userUpsert.UpsertUserFromOAuth(r.Context(), sub, email, name)
		if err != nil {
			m.logger.ErrorContext(r.Context(), "failed to get or create user",
				slog.String("sub", sub),
				slog.Any("error", err))
			http.Error(w, "user not found", http.StatusUnauthorized)
			return identity.User{}, false
		}
	}

	m.cacheUserID(sub, user.ID)
	return identity.User{
		UserID:          user.ID,
		Name:            name,
		Email:           email,
		IsAuthenticated: true,
	}, true
}

func (m *AuthMiddleware) cachedUserID(sub string) (uuid.UUID, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.users[sub]
	if !ok || m.now().Sub(entry.fetchedAt) >= m.userCacheTTL {
		return uuid.Nil, false
	}
	return entry.userID, true
}

func (m *AuthMiddleware) cacheUserID(sub string, id uuid.UUID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.users[sub] = cachedUser{userID: id, fetchedAt: m.now()}
}

func (m *AuthMiddleware) extractToken(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	if parts := strings.SplitN(authHeader, " ", 2); len(parts) == 2 && parts[0] == "Bearer" {
		return parts[1]
	}

	if cookie, err := r.Cookie("access_token"); err == nil {
		return cookie.Value
	}

	return ""
}

func (m *AuthMiddleware) tryRefresh(w http.ResponseWriter, r *http.Request) (bool, map[string]any) {
	if m.tokenRefresher == nil {
		return false, nil
	}

	refreshCookie, err := r.Cookie("refresh_token")
	if err != nil || refreshCookie.Value == "" {
		return false, nil
	}

	newAccess, newRefresh, err := m.tokenRefresher.RefreshToken(r.Context(), refreshCookie.Value)
	if err != nil {
		m.logger.DebugContext(r.Context(), "token refresh failed", slog.Any("error", err))
		return false, nil
	}

	secure := isSecureRequest(r)
	http.SetCookie(w, &http.Cookie{
		Name: "access_token", Value: newAccess, Path: "/",
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: 604800,
	})
	if newRefresh != "" {
		http.SetCookie(w, &http.Cookie{
			Name: "refresh_token", Value: newRefresh, Path: "/",
			HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: 2592000,
		})
	}

	claims, err := httpauth.VerifyTokenClaims(r.Context(), m.verifier, newAccess)
	if err != nil {
		m.logger.DebugContext(r.Context(), "refreshed token parse failed", slog.Any("error", err))
		return false, nil
	}

	m.logger.DebugContext(r.Context(), "token refreshed successfully")
	return true, claims
}

func authRedirect(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/login")
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/login", http.StatusFound)
}

func isSecureRequest(r *http.Request) bool {
	return r.TLS != nil || (!strings.HasPrefix(r.Host, "localhost:") && !strings.HasPrefix(r.Host, "127.0.0.1:"))
}
