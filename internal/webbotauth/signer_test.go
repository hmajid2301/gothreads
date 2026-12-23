package webbotauth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const testDirectory = "https://gothreads.haseebmajid.dev/.well-known/http-message-signatures-directory"

func TestUnitSignerSign(t *testing.T) {
	seed := bytes.Repeat([]byte{0x42}, ed25519.SeedSize)
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)

	s := NewSigner(priv, testDirectory)
	created := time.Unix(1793715600, 0)

	agent, input, signature := s.sign("yesfriends.co", created)

	require.Equal(t, `sig1="`+testDirectory+`"`, agent)
	require.Equal(t,
		`sig1=("@authority" "signature-agent";key="sig1");created=1793715600;expires=1793719200;keyid="`+s.KeyID()+`";alg="ed25519";tag="web-bot-auth"`,
		input,
	)

	base := `"@authority": yesfriends.co` + "\n" +
		`"signature-agent";key="sig1": "` + testDirectory + `"` + "\n" +
		`"@signature-params": ` + strings.TrimPrefix(input, "sig1=")
	require.True(t, ed25519.Verify(pub, []byte(base), decodeSignature(t, signature)), "signature must verify over the expected base")
}

func TestUnitSignerKeyID(t *testing.T) {
	seed := bytes.Repeat([]byte{0x01}, ed25519.SeedSize)
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)

	s := NewSigner(priv, testDirectory)

	jwk := fmt.Sprintf(`{"crv":"Ed25519","kty":"OKP","x":%q}`, base64.RawURLEncoding.EncodeToString(pub))
	sum := sha256.Sum256([]byte(jwk))
	require.Equal(t, base64.RawURLEncoding.EncodeToString(sum[:]), s.KeyID())
}

func TestUnitSignerDirectory(t *testing.T) {
	seed := bytes.Repeat([]byte{0x02}, ed25519.SeedSize)
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)

	s := NewSigner(priv, testDirectory)

	data, err := s.Directory()
	require.NoError(t, err)

	var doc struct {
		Keys []map[string]any `json:"keys"`
	}
	require.NoError(t, json.Unmarshal(data, &doc))
	require.Len(t, doc.Keys, 1)
	require.Equal(t, "OKP", doc.Keys[0]["kty"])
	require.Equal(t, "Ed25519", doc.Keys[0]["crv"])
	require.Equal(t, "EdDSA", doc.Keys[0]["alg"])
	require.Equal(t, "sig", doc.Keys[0]["use"])
	require.Equal(t, s.KeyID(), doc.Keys[0]["kid"])
	require.Equal(t, base64.RawURLEncoding.EncodeToString(pub), doc.Keys[0]["x"])
}

func TestUnitSignerSignDirectoryResponse(t *testing.T) {
	seed := bytes.Repeat([]byte{0x42}, ed25519.SeedSize)
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)

	s := NewSigner(priv, testDirectory)
	s.now = func() time.Time { return time.Unix(1793715600, 0) }

	input, signature := s.SignDirectoryResponse("Gothreads.HaseebMajid.dev:443")

	require.Equal(t,
		`sig1=("@authority";req);created=1793715600;expires=1793719200;keyid="`+s.KeyID()+`";alg="ed25519";tag="http-message-signatures-directory"`,
		input,
	)

	base := `"@authority";req: gothreads.haseebmajid.dev` + "\n" +
		`"@signature-params": ` + strings.TrimPrefix(input, "sig1=")
	require.True(t, ed25519.Verify(pub, []byte(base), decodeSignature(t, signature)), "signature must verify over the expected base")
}

func TestUnitSignerSignRequest(t *testing.T) {
	seed := bytes.Repeat([]byte{0x03}, ed25519.SeedSize)
	s := NewSigner(ed25519.NewKeyFromSeed(seed), testDirectory)
	s.now = func() time.Time { return time.Unix(1793715600, 0) }

	req, err := http.NewRequest(http.MethodGet, "https://YesFriends.co:443/products/tee", nil)
	require.NoError(t, err)

	require.NoError(t, s.SignRequest(req))

	require.Equal(t, `sig1="`+testDirectory+`"`, req.Header.Get("Signature-Agent"))
	require.Contains(t, req.Header.Get("Signature-Input"), `"@authority" "signature-agent";key="sig1"`)
	require.Regexp(t, `^sig1=:.*:$`, req.Header.Get("Signature"))

	pub := s.priv.Public().(ed25519.PublicKey)
	base := `"@authority": yesfriends.co` + "\n" +
		`"signature-agent";key="sig1": "` + testDirectory + `"` + "\n" +
		`"@signature-params": ` + strings.TrimPrefix(req.Header.Get("Signature-Input"), "sig1=")
	require.True(t, ed25519.Verify(pub, []byte(base), decodeSignature(t, req.Header.Get("Signature"))))
}

func TestUnitSignerLoad(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)

	der, err := x509.MarshalPKCS8PrivateKey(priv)
	require.NoError(t, err)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	keyPath := filepath.Join(t.TempDir(), "key.pem")
	require.NoError(t, os.WriteFile(keyPath, keyPEM, 0o600))

	loaded, err := Load(keyPath, testDirectory)
	require.NoError(t, err)
	require.Equal(t, NewSigner(priv, testDirectory).KeyID(), loaded.KeyID())
}

func TestUnitGenerateKeyPEMRoundTrip(t *testing.T) {
	keyPEM, err := GenerateKeyPEM()
	require.NoError(t, err)

	keyPath := filepath.Join(t.TempDir(), "key.pem")
	require.NoError(t, os.WriteFile(keyPath, keyPEM, 0o600))

	signer, err := Load(keyPath, testDirectory)
	require.NoError(t, err)
	require.NotEmpty(t, signer.KeyID())

	challenge := "shopify-web-bot-verify-v1|abc"
	sig, err := base64.StdEncoding.DecodeString(signer.SignChallenge(challenge))
	require.NoError(t, err)
	require.True(t, ed25519.Verify(signer.priv.Public().(ed25519.PublicKey), []byte(challenge), sig))
}

func TestUnitCanonicalAuthority(t *testing.T) {
	tests := []struct {
		name   string
		scheme string
		host   string
		want   string
	}{
		{name: "https default port stripped", scheme: "https", host: "YesFriends.co:443", want: "yesfriends.co"},
		{name: "http default port stripped", scheme: "http", host: "example.com:80", want: "example.com"},
		{name: "non-default port kept", scheme: "https", host: "example.com:8443", want: "example.com:8443"},
		{name: "no port", scheme: "https", host: "Example.COM", want: "example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, canonicalAuthority(tt.scheme, tt.host))
		})
	}
}

func decodeSignature(t *testing.T, header string) []byte {
	t.Helper()
	require.True(t, strings.HasPrefix(header, "sig1=:") && strings.HasSuffix(header, ":"), "signature header must be sig1=:<base64>:")
	raw := strings.TrimSuffix(strings.TrimPrefix(header, "sig1=:"), ":")
	sig, err := base64.StdEncoding.DecodeString(raw)
	require.NoError(t, err)
	return sig
}
