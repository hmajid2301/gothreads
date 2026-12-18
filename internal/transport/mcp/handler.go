package mcp

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

type NewHandlerInput struct {
	Logger      *slog.Logger
	Server      *mcp.Server
	Verifier    auth.TokenVerifier
	ResourceURL string
	IssuerURL   string
	Scopes      Scopes
}

type Handler struct {
	MCP      http.Handler
	Metadata http.Handler
	// MetadataPath is the RFC 9728 well-known path for ResourceURL.
	MetadataPath string
}

const maxRequestBytes = 1 << 20

func NewHandler(input NewHandlerInput) (Handler, error) {
	resource, err := url.Parse(input.ResourceURL)
	if err != nil {
		return Handler{}, fmt.Errorf("failed to parse mcp resource url: %w", err)
	}
	metadataPath := fmt.Sprintf("/.well-known/oauth-protected-resource%s", resource.EscapedPath())
	metadataURL := fmt.Sprintf("%s://%s%s", resource.Scheme, resource.Host, metadataPath)

	streamable := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return input.Server }, &mcp.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		Logger:                       input.Logger,
		MaxRequestBodyBytes:          maxRequestBytes,
		PropagateRequestCancellation: true,
	})
	protected := auth.RequireBearerToken(input.Verifier, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: metadataURL,
		Scopes:              []string{input.Scopes.Read},
	})(streamable)

	return Handler{
		MCP: noStore(http.NewCrossOriginProtection().Handler(protected)),
		Metadata: auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
			Resource:               input.ResourceURL,
			AuthorizationServers:   []string{input.IssuerURL},
			ScopesSupported:        []string{"openid", "profile", "email", input.Scopes.Read, input.Scopes.Write},
			BearerMethodsSupported: []string{"header"},
			ResourceName:           "Gothreads",
		}),
		MetadataPath: metadataPath,
	}, nil
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
