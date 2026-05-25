package auth

import (
	"context"
	"fmt"

	"github.com/coreos/go-oidc/v3/oidc"
)

func VerifyTokenClaims(ctx context.Context, verifier *oidc.IDTokenVerifier, tokenStr string) (map[string]any, error) {
	if verifier == nil {
		return nil, fmt.Errorf("missing oidc verifier")
	}

	idToken, err := verifier.Verify(ctx, tokenStr)
	if err != nil {
		return nil, fmt.Errorf("verify token: %w", err)
	}

	var claims map[string]any
	if err := idToken.Claims(&claims); err != nil {
		return nil, fmt.Errorf("decode token claims: %w", err)
	}

	return claims, nil
}
