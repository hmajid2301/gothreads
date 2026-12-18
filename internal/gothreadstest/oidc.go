package gothreadstest

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	jose "github.com/go-jose/go-jose/v3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

type TestOIDCProvider struct {
	issuer   string
	clientID string
	server   *httptest.Server
	key      *rsa.PrivateKey
	kid      string
}

func NewTestOIDCProvider(t *testing.T, clientID string) *TestOIDCProvider {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	provider := &TestOIDCProvider{
		clientID: clientID,
		key:      key,
		kid:      "test-key",
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"issuer":%q,"jwks_uri":%q}`, provider.issuer, provider.issuer+"/keys")
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		jwk := jose.JSONWebKey{Key: &provider.key.PublicKey, KeyID: provider.kid, Algorithm: string(jose.RS256), Use: "sig"}
		_, _ = w.Write([]byte(`{"keys":[` + mustMarshalJWK(t, jwk) + `]}`))
	})

	server := httptest.NewServer(mux)
	provider.server = server
	provider.issuer = server.URL
	t.Cleanup(server.Close)

	return provider
}

func (p *TestOIDCProvider) Issuer() string {
	return p.issuer
}

func (p *TestOIDCProvider) Verifier(t *testing.T) *oidc.IDTokenVerifier {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	provider, err := oidc.NewProvider(ctx, p.issuer)
	require.NoError(t, err)

	return provider.Verifier(&oidc.Config{ClientID: p.clientID})
}

func (p *TestOIDCProvider) IssueToken(t *testing.T, claims map[string]any) string {
	t.Helper()

	now := time.Now()
	mapClaims := jwt.MapClaims{
		"iss": p.issuer,
		"aud": p.clientID,
		"iat": now.Unix(),
		"exp": now.Add(time.Hour).Unix(),
	}
	maps.Copy(mapClaims, claims)

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, mapClaims)
	token.Header["kid"] = p.kid
	signed, err := token.SignedString(p.key)
	require.NoError(t, err)
	return signed
}

func mustMarshalJWK(t *testing.T, jwk jose.JSONWebKey) string {
	t.Helper()

	data, err := jwk.MarshalJSON()
	require.NoError(t, err)
	return string(data)
}
