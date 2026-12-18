package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/auth"

	"gothreads/internal/identity"
	"gothreads/internal/service"
)

type UserLookup interface {
	GetUserByOAuthSub(ctx context.Context, subject string) (service.User, error)
}

type Scopes struct {
	Read  string
	Write string
}

type NewVerifierInput struct {
	Logger    *slog.Logger
	Verifier  *oidc.IDTokenVerifier
	Users     UserLookup
	Audiences []string
	Scopes    Scopes
}

type tokenClaims struct {
	Subject string   `json:"sub"`
	Email   string   `json:"email"`
	Name    string   `json:"name"`
	Scope   string   `json:"scope"`
	Scp     []string `json:"scp"`
}

const userExtraKey = "gothreads_user"

// NewVerifier only accepts tokens minted for this resource: the go-oidc client ID check is
// replaced by an explicit audience allowlist, so tokens issued to the web login client are rejected.
func NewVerifier(input NewVerifierInput) auth.TokenVerifier {
	return func(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		idToken, err := input.Verifier.Verify(ctx, token)
		if err != nil {
			input.Logger.DebugContext(ctx, "mcp token rejected", slog.Any("error", err))
			return nil, fmt.Errorf("failed to verify token: %w", auth.ErrInvalidToken)
		}
		if !slices.ContainsFunc(idToken.Audience, func(aud string) bool { return slices.Contains(input.Audiences, aud) }) {
			input.Logger.DebugContext(ctx, "mcp token audience not allowed", slog.Any("aud", idToken.Audience))
			return nil, fmt.Errorf("failed to match token audience: %w", auth.ErrInvalidToken)
		}

		var claims tokenClaims
		if err := idToken.Claims(&claims); err != nil {
			return nil, fmt.Errorf("failed to decode token claims: %w", auth.ErrInvalidToken)
		}
		if claims.Subject == "" {
			return nil, fmt.Errorf("failed to read token subject: %w", auth.ErrInvalidToken)
		}

		user, err := input.Users.GetUserByOAuthSub(ctx, claims.Subject)
		if err != nil {
			if errors.Is(err, service.ErrNotFound) {
				return nil, fmt.Errorf("failed to find gothreads account for token: %w", auth.ErrInvalidToken)
			}
			input.Logger.ErrorContext(ctx, "failed to look up mcp user", slog.Any("error", err))
			return nil, errors.New("failed to look up user")
		}

		return &auth.TokenInfo{
			Scopes:     tokenScopes(claims),
			Expiration: idToken.Expiry,
			UserID:     claims.Subject,
			Extra: map[string]any{userExtraKey: identity.User{
				UserID:          user.ID,
				Name:            firstNonEmpty(claims.Name, user.Name),
				Email:           firstNonEmpty(claims.Email, user.Email),
				IsAuthenticated: true,
			}},
		}, nil
	}
}

func tokenScopes(claims tokenClaims) []string {
	return slices.Concat(strings.Fields(claims.Scope), claims.Scp)
}

func userFromTokenInfo(info *auth.TokenInfo) (identity.User, bool) {
	if info == nil || info.Expiration.Before(time.Now()) {
		return identity.User{}, false
	}
	user, ok := info.Extra[userExtraKey].(identity.User)
	return user, ok && user.IsAuthenticated && user.UserID != uuid.Nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
