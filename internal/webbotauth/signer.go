package webbotauth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Signer signs HTTP requests per Shopify's Web Bot Auth profile of RFC 9421.
type Signer struct {
	priv      ed25519.PrivateKey
	keyID     string
	directory string
	now       func() time.Time
}

// Load reads a PKCS#8 Ed25519 private key and returns a Signer advertising directoryURL.
func Load(keyPath, directoryURL string) (*Signer, error) {
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read web bot auth key %s: %w", keyPath, err)
	}
	priv, err := parsePKCS8Ed25519(data)
	if err != nil {
		return nil, err
	}
	return NewSigner(priv, directoryURL), nil
}

// NewSigner builds a Signer from an in-memory Ed25519 key.
func NewSigner(priv ed25519.PrivateKey, directoryURL string) *Signer {
	return &Signer{
		priv:      priv,
		keyID:     thumbprint(priv.Public().(ed25519.PublicKey)),
		directory: directoryURL,
		now:       time.Now,
	}
}

// KeyID is the RFC 7638 thumbprint that identifies the signing key in the directory.
func (s *Signer) KeyID() string {
	return s.keyID
}

// SignChallenge signs a Shopify verification challenge and returns the base64 signature.
func (s *Signer) SignChallenge(challenge string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(s.priv, []byte(challenge)))
}

// SignRequest adds the Signature-Agent, Signature-Input and Signature headers to req.
func (s *Signer) SignRequest(req *http.Request) error {
	authority := canonicalAuthority(req.URL.Scheme, req.URL.Host)
	agent, input, signature := s.sign(authority, s.now())
	req.Header.Set("Signature-Agent", agent)
	req.Header.Set("Signature-Input", input)
	req.Header.Set("Signature", signature)
	return nil
}

// Directory renders the JWKS published at /.well-known/http-message-signatures-directory.
func (s *Signer) Directory() ([]byte, error) {
	pub := s.priv.Public().(ed25519.PublicKey)
	doc := map[string]any{
		"keys": []map[string]any{{
			"kty": "OKP",
			"crv": "Ed25519",
			"alg": "EdDSA",
			"use": "sig",
			"kid": s.keyID,
			"x":   base64.RawURLEncoding.EncodeToString(pub),
		}},
	}
	return json.Marshal(doc)
}

// SignDirectoryResponse returns the Signature-Input and Signature header values for the directory response.
func (s *Signer) SignDirectoryResponse(host string) (input, signature string) {
	return s.signDirectoryResponse(canonicalAuthority("https", host), s.now())
}

func (s *Signer) signDirectoryResponse(authority string, created time.Time) (input, signature string) {
	expires := created.Add(time.Hour)
	params := fmt.Sprintf(
		`("@authority";req);created=%d;expires=%d;keyid=%q;alg="ed25519";tag="http-message-signatures-directory"`,
		created.Unix(), expires.Unix(), s.keyID,
	)
	base := fmt.Sprintf("%s\n%s",
		`"@authority";req: `+authority,
		`"@signature-params": `+params,
	)
	sig := ed25519.Sign(s.priv, []byte(base))
	return "sig1=" + params, "sig1=:" + base64.StdEncoding.EncodeToString(sig) + ":"
}

func (s *Signer) sign(authority string, created time.Time) (agent, input, signature string) {
	expires := created.Add(time.Hour)
	params := fmt.Sprintf(
		`("@authority" "signature-agent";key="sig1");created=%d;expires=%d;keyid=%q;alg="ed25519";tag="web-bot-auth"`,
		created.Unix(), expires.Unix(), s.keyID,
	)
	agent = fmt.Sprintf(`sig1=%q`, s.directory)
	base := fmt.Sprintf("%s\n%s\n%s",
		`"@authority": `+authority,
		`"signature-agent";key="sig1": `+strconv.Quote(s.directory),
		`"@signature-params": `+params,
	)
	sig := ed25519.Sign(s.priv, []byte(base))
	return agent, "sig1=" + params, "sig1=:" + base64.StdEncoding.EncodeToString(sig) + ":"
}

func canonicalAuthority(scheme, host string) string {
	host = strings.ToLower(host)
	if h, port, err := net.SplitHostPort(host); err == nil {
		if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
			return h
		}
	}
	return host
}

// GenerateKeyPEM returns a new PKCS#8 Ed25519 private key PEM, the form Load reads.
func GenerateKeyPEM() ([]byte, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("failed to generate ed25519 key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal ed25519 key: %w", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

func thumbprint(pub ed25519.PublicKey) string {
	jwk := fmt.Sprintf(`{"crv":"Ed25519","kty":"OKP","x":%q}`, base64.RawURLEncoding.EncodeToString(pub))
	sum := sha256.Sum256([]byte(jwk))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func parsePKCS8Ed25519(data []byte) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("failed to parse web bot auth key: not PEM encoded")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse web bot auth key: %w", err)
	}
	priv, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("failed to parse web bot auth key: key is %T, want ed25519.PrivateKey", key)
	}
	return priv, nil
}
