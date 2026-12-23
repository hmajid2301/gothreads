package http

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"gothreads/internal/webbotauth"
)

func TestUnitServeWebBotDirectory(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	pub := priv.Public().(ed25519.PublicKey)

	signer := webbotauth.NewSigner(priv, "https://gothreads.haseebmajid.dev/.well-known/http-message-signatures-directory")
	directory, err := signer.Directory()
	require.NoError(t, err)

	s := &Server{webBotSigner: signer, webBotDirectory: directory}

	req := httptest.NewRequest(http.MethodGet, "/.well-known/http-message-signatures-directory", nil)
	req.Host = "gothreads.haseebmajid.dev"
	w := httptest.NewRecorder()

	s.serveWebBotDirectory(w, req)

	res := w.Result()
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, "application/http-message-signatures-directory+json", res.Header.Get("Content-Type"))
	require.Equal(t, directory, w.Body.Bytes())

	input := res.Header.Get("Signature-Input")
	signature := res.Header.Get("Signature")
	require.Contains(t, input, `("@authority";req)`)
	require.Contains(t, input, `tag="http-message-signatures-directory"`)
	require.Regexp(t, `^sig1=:.*:$`, signature)

	base := `"@authority";req: gothreads.haseebmajid.dev` + "\n" +
		`"@signature-params": ` + strings.TrimPrefix(input, "sig1=")
	raw := strings.TrimSuffix(strings.TrimPrefix(signature, "sig1=:"), ":")
	sig, err := base64.StdEncoding.DecodeString(raw)
	require.NoError(t, err)
	require.True(t, ed25519.Verify(pub, []byte(base), sig))
}
