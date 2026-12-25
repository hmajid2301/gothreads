package handlers

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	mrand "math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"gothreads/internal/service"
	httpauth "gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type AuthUserService interface {
	GetUserByOAuthSub(ctx context.Context, subject string) (service.User, error)
	UpsertUserFromOAuth(ctx context.Context, subject, email, name string) (service.User, error)
}

type AuthHandler struct {
	logger       *slog.Logger
	userSvc      AuthUserService
	clientID     string
	clientSecret string
	authorizeURL string
	tokenURL     string
	endSession   string
	provider     string
	verifier     *oidc.IDTokenVerifier
}

type AuthConfig struct {
	ClientID      string
	ClientSecret  string
	AuthorizeURL  string
	TokenURL      string
	EndSessionURL string
	Provider      string
	OIDCVerifier  *oidc.IDTokenVerifier
}

func NewAuthHandler(logger *slog.Logger, userSvc AuthUserService, config AuthConfig) *AuthHandler {
	return &AuthHandler{
		logger:       logger,
		userSvc:      userSvc,
		clientID:     config.ClientID,
		clientSecret: config.ClientSecret,
		authorizeURL: config.AuthorizeURL,
		tokenURL:     config.TokenURL,
		endSession:   config.EndSessionURL,
		provider:     config.Provider,
		verifier:     config.OIDCVerifier,
	}
}

func (h *AuthHandler) ShowLogin(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.Login(pages.LoginInput{
		GopherIndex: mrand.IntN(len(components.LoginGophers())),
		Provider:    providerName(h.provider),
		Host:        r.Host,
	})).ServeHTTP(w, r)
}

func providerName(provider string) string {
	r, size := utf8.DecodeRuneInString(provider)
	if size == 0 {
		return ""
	}
	return fmt.Sprintf("%c%s", unicode.ToUpper(r), provider[size:])
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	state := generateState()
	verifier := oauth2.GenerateVerifier()
	secure := h.isSecureRequest(r)

	for name, value := range map[string]string{"oauth_state": state, "oauth_verifier": verifier} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    value,
			Path:     "/",
			HttpOnly: true,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   300,
		})
	}

	redirectURL := fmt.Sprintf("%s/callback", requestOrigin(r))

	authURL := fmt.Sprintf("%s?client_id=%s&response_type=code&redirect_uri=%s&state=%s&scope=%s&code_challenge=%s&code_challenge_method=S256",
		h.authorizeURL,
		url.QueryEscape(h.clientID),
		url.QueryEscape(redirectURL),
		url.QueryEscape(state),
		url.QueryEscape("openid email profile"),
		url.QueryEscape(oauth2.S256ChallengeFromVerifier(verifier)),
	)

	http.Redirect(w, r, authURL, http.StatusFound)
}

func (h *AuthHandler) Callback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	stateCookie, err := r.Cookie("oauth_state")
	if err != nil {
		h.logger.ErrorContext(ctx, "missing state cookie", slog.Any("error", err))
		http.Error(w, "missing state cookie", http.StatusBadRequest)
		return
	}

	state := r.URL.Query().Get("state")
	if state != stateCookie.Value {
		h.logger.ErrorContext(ctx, "state mismatch")
		http.Error(w, "state mismatch", http.StatusBadRequest)
		return
	}

	verifierCookie, err := r.Cookie("oauth_verifier")
	if err != nil || verifierCookie.Value == "" {
		h.logger.ErrorContext(ctx, "missing verifier cookie", slog.Any("error", err))
		http.Error(w, "missing verifier cookie", http.StatusBadRequest)
		return
	}

	code := r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "missing code", http.StatusBadRequest)
		return
	}

	redirectURL := fmt.Sprintf("%s/callback", requestOrigin(r))

	tokenResp, err := h.exchangeCode(ctx, exchangeCodeInput{Code: code, RedirectURL: redirectURL, Verifier: verifierCookie.Value})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to exchange code", slog.Any("error", err))
		http.Error(w, "failed to exchange code", http.StatusInternalServerError)
		return
	}

	claims, err := h.parseToken(r.Context(), tokenResp.AccessToken)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to parse token", slog.Any("error", err))
		http.Error(w, "failed to parse token", http.StatusInternalServerError)
		return
	}

	h.clearCookies(w, r, "oauth_state", "oauth_verifier")

	user, err := h.getOrCreateUser(ctx, claims)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get or create user", slog.Any("error", err))
		http.Error(w, "failed to get or create user", http.StatusInternalServerError)
		return
	}

	secureCookie := h.isSecureRequest(r)
	http.SetCookie(w, &http.Cookie{
		Name:     "access_token",
		Value:    tokenResp.AccessToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   secureCookie,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   604800,
	})

	if tokenResp.RefreshToken != "" {
		http.SetCookie(w, &http.Cookie{
			Name:     "refresh_token",
			Value:    tokenResp.RefreshToken,
			Path:     "/",
			HttpOnly: true,
			Secure:   secureCookie,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   2592000,
		})
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "user_id",
		Value:    user.ID.String(),
		Path:     "/",
		HttpOnly: false,
		Secure:   secureCookie,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   604800,
	})

	http.Redirect(w, r, "/", http.StatusFound)
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, h.EndSession(w, r), http.StatusFound)
}

func (h *AuthHandler) EndSession(w http.ResponseWriter, r *http.Request) string {
	secureCookie := h.isSecureRequest(r)

	for _, name := range []string{"access_token", "refresh_token", "user_id"} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			HttpOnly: name != "user_id",
			Secure:   secureCookie,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
	}

	if h.endSession == "" {
		return "/login"
	}
	return fmt.Sprintf("%s?client_id=%s&post_logout_redirect_uri=%s",
		h.endSession,
		url.QueryEscape(h.clientID),
		url.QueryEscape(fmt.Sprintf("%s/login", requestOrigin(r))),
	)
}

func (h *AuthHandler) RefreshToken(ctx context.Context, refreshToken string) (string, string, error) {
	data := url.Values{}
	data.Set("grant_type", "refresh_token")
	data.Set("refresh_token", refreshToken)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.tokenURL, strings.NewReader(data.Encode()))
	if err != nil {
		return "", "", fmt.Errorf("create refresh request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(h.clientID, h.clientSecret)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("refresh token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("token endpoint returned status %d", resp.StatusCode)
	}

	var tokenResp tokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return "", "", fmt.Errorf("decode token response: %w", err)
	}

	return tokenResp.AccessToken, tokenResp.RefreshToken, nil
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
}

type exchangeCodeInput struct {
	Code        string
	RedirectURL string
	Verifier    string
}

func (h *AuthHandler) exchangeCode(ctx context.Context, input exchangeCodeInput) (tokenResponse, error) {
	data := url.Values{}
	data.Set("grant_type", "authorization_code")
	data.Set("code", input.Code)
	data.Set("redirect_uri", input.RedirectURL)
	data.Set("code_verifier", input.Verifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.tokenURL, strings.NewReader(data.Encode()))
	if err != nil {
		return tokenResponse{}, fmt.Errorf("create token request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(h.clientID, h.clientSecret)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("exchange token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		h.logger.ErrorContext(ctx, "token exchange failed",
			slog.Int("status", resp.StatusCode),
			slog.String("body", string(body)))
		return tokenResponse{}, fmt.Errorf("token endpoint returned status %d", resp.StatusCode)
	}

	var tokenResp tokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return tokenResponse{}, fmt.Errorf("decode token response: %w", err)
	}

	return tokenResp, nil
}

func (h *AuthHandler) parseToken(ctx context.Context, tokenStr string) (map[string]any, error) {
	claims, err := httpauth.VerifyTokenClaims(ctx, h.verifier, tokenStr)
	if err != nil {
		return nil, fmt.Errorf("failed to verify token: %w", err)
	}

	return claims, nil
}

func (h *AuthHandler) getOrCreateUser(ctx context.Context, claims map[string]any) (service.User, error) {
	sub, _ := claims["sub"].(string)
	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)

	user, err := h.userSvc.GetUserByOAuthSub(ctx, sub)
	if err == nil {
		return user, nil
	}

	if !errors.Is(err, service.ErrNotFound) {
		return service.User{}, fmt.Errorf("get user: %w", err)
	}

	user, err = h.userSvc.UpsertUserFromOAuth(ctx, sub, email, name)
	if err != nil {
		return service.User{}, fmt.Errorf("create user: %w", err)
	}

	return user, nil
}

func (h *AuthHandler) clearCookies(w http.ResponseWriter, r *http.Request, names ...string) {
	for _, name := range names {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			Secure:   h.isSecureRequest(r),
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
	}
}

func (h *AuthHandler) isSecureRequest(r *http.Request) bool {
	return r.TLS != nil || (!strings.HasPrefix(r.Host, "localhost:") && !strings.HasPrefix(r.Host, "127.0.0.1:"))
}

func requestOrigin(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil && (strings.HasPrefix(r.Host, "localhost:") || strings.HasPrefix(r.Host, "127.0.0.1:")) {
		scheme = "http"
	}
	return fmt.Sprintf("%s://%s", scheme, r.Host)
}

func generateState() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}
