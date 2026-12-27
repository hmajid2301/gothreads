package mcp

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"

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

const maxRequestBytes = 12 << 20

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
		DisableLocalhostProtection:   true,
	})
	protected := auth.RequireBearerToken(input.Verifier, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: metadataURL,
		Scopes:              []string{input.Scopes.Read},
	})(streamable)

	return Handler{
		MCP: noStore(rebindingGuard(resource.Host, http.NewCrossOriginProtection().Handler(protected))),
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

// rebindingGuard replaces the SDK's localhost check, which rejects every non-loopback Host on a
// loopback listener and so breaks deployments behind a reverse proxy on the same machine.
func rebindingGuard(resourceHost string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		local, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
		if ok && local != nil && isLoopback(local.String()) && !isLoopback(r.Host) && !strings.EqualFold(r.Host, resourceHost) {
			http.Error(w, fmt.Sprintf("Forbidden: invalid Host header %q", r.Host), http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopback(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.Trim(hostport, "[]")
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
