package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"

	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/auth"
)

type UserLookup interface {
	GetUserByOAuthSub(ctx context.Context, oauthSubject string) (db.User, error)
}

type UserUpsert interface {
	UpsertUserFromOAuth(ctx context.Context, sub, email, name string) (db.User, error)
}

type TokenRefresher interface {
	RefreshToken(ctx context.Context, refreshToken string) (accessToken, newRefreshToken string, err error)
}

type AuthMiddleware struct {
	logger     *slog.Logger
	verifier   *oidc.IDTokenVerifier
	userLookup UserLookup
	userUpsert UserUpsert
}

type AuthMiddlewareConfig struct {
	Logger       *slog.Logger
	OIDCVerifier *oidc.IDTokenVerifier
	UserLookup   UserLookup
	UserUpsert   UserUpsert
}

func NewAuthMiddleware(config AuthMiddlewareConfig) *AuthMiddleware {
	return &AuthMiddleware{
		logger:     config.Logger,
		verifier:   config.OIDCVerifier,
		userLookup: config.UserLookup,
		userUpsert: config.UserUpsert,
	}
}

func (m *AuthMiddleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenStr := m.extractToken(r)
		if tokenStr == "" {
			authRedirect(w, r)
			return
		}

		claims := make(map[string]any)

		idToken, err := m.verifier.Verify(r.Context(), tokenStr)
		if err != nil {
			authRedirect(w, r)
			return
		}

		if err := idToken.Claims(&claims); err != nil {
			http.Error(w, "invalid token claims", http.StatusUnauthorized)
			return
		}

		user, ok := m.resolveUser(w, r, claims)
		if !ok {
			return
		}

		ctx := auth.SetInContext(r.Context(), user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (m *AuthMiddleware) resolveUser(w http.ResponseWriter, r *http.Request, claims map[string]any) (auth.User, bool) {
	sub, ok := claims["sub"].(string)
	if !ok {
		http.Error(w, "missing sub claim", http.StatusUnauthorized)
		return auth.User{}, false
	}

	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)

	dbUser, err := m.userLookup.GetUserByOAuthSub(r.Context(), sub)
	if err != nil {
		dbUser, err = m.userUpsert.UpsertUserFromOAuth(r.Context(), sub, email, name)
		if err != nil {
			m.logger.ErrorContext(r.Context(), "failed to get or create user",
				slog.String("sub", sub),
				slog.Any("error", err))
			http.Error(w, "user not found", http.StatusUnauthorized)
			return auth.User{}, false
		}
	}

	return auth.User{
		UserID:          dbUser.ID,
		Name:            name,
		Email:           email,
		IsAuthenticated: true,
	}, true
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

func authRedirect(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/login")
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/login", http.StatusFound)
}
