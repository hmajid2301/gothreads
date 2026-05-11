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
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"

	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/views/pages"
)

type AuthUserService interface {
	UpsertUserFromOAuth(ctx context.Context, subject, email, name string) (db.User, error)
}

type AuthUserStore interface {
	GetUserByOAuthSub(ctx context.Context, oauthSubject string) (db.User, error)
}

type AuthHandler struct {
	logger       *slog.Logger
	userSvc      AuthUserService
	userStore    AuthUserStore
	clientID     string
	clientSecret string
	authorizeURL string
	tokenURL     string
	verifier     *oidc.IDTokenVerifier
}

type AuthConfig struct {
	ClientID     string
	ClientSecret string
	AuthorizeURL string
	TokenURL     string
	OIDCVerifier *oidc.IDTokenVerifier
}

func NewAuthHandler(logger *slog.Logger, userSvc AuthUserService, userStore AuthUserStore, config AuthConfig) *AuthHandler {
	return &AuthHandler{
		logger:       logger,
		userSvc:      userSvc,
		userStore:    userStore,
		clientID:     config.ClientID,
		clientSecret: config.ClientSecret,
		authorizeURL: config.AuthorizeURL,
		tokenURL:     config.TokenURL,
		verifier:     config.OIDCVerifier,
	}
}

func (h *AuthHandler) ShowLogin(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.Login()).ServeHTTP(w, r)
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	state := generateState()
	secure := h.isSecureRequest(r)

	http.SetCookie(w, &http.Cookie{
		Name:     "oauth_state",
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   300,
	})

	scheme := "https"
	if r.TLS == nil && (strings.HasPrefix(r.Host, "localhost:") || strings.HasPrefix(r.Host, "127.0.0.1:")) {
		scheme = "http"
	}
	redirectURL := fmt.Sprintf("%s://%s/callback", scheme, r.Host)

	authURL := fmt.Sprintf("%s?client_id=%s&response_type=code&redirect_uri=%s&state=%s&scope=%s",
		h.authorizeURL,
		url.QueryEscape(h.clientID),
		url.QueryEscape(redirectURL),
		url.QueryEscape(state),
		url.QueryEscape("openid email profile"),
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

	code := r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "missing code", http.StatusBadRequest)
		return
	}

	scheme := "https"
	if r.TLS == nil && (strings.HasPrefix(r.Host, "localhost:") || strings.HasPrefix(r.Host, "127.0.0.1:")) {
		scheme = "http"
	}
	redirectURL := fmt.Sprintf("%s://%s/callback", scheme, r.Host)

	tokenResp, err := h.exchangeCode(ctx, code, redirectURL)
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

	http.Redirect(w, r, "/login", http.StatusFound)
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

func (h *AuthHandler) exchangeCode(ctx context.Context, code string, redirectURL string) (tokenResponse, error) {
	data := url.Values{}
	data.Set("grant_type", "authorization_code")
	data.Set("code", code)
	data.Set("redirect_uri", redirectURL)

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

// TODO: Switch to OIDC verifier once mock-oauth2-server is configured to include `aud` claim.
func (h *AuthHandler) parseToken(_ context.Context, tokenStr string) (map[string]any, error) {
	parser := jwt.NewParser(jwt.WithoutClaimsValidation())

	var claims jwt.MapClaims
	_, _, err := parser.ParseUnverified(tokenStr, &claims)
	if err != nil {
		return nil, fmt.Errorf("parse jwt: %w", err)
	}

	return map[string]any(claims), nil
}

func (h *AuthHandler) getOrCreateUser(ctx context.Context, claims map[string]any) (db.User, error) {
	sub, _ := claims["sub"].(string)
	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)

	dbUser, err := h.userStore.GetUserByOAuthSub(ctx, sub)
	if err == nil {
		return dbUser, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, fmt.Errorf("get user: %w", err)
	}

	user, err := h.userSvc.UpsertUserFromOAuth(ctx, sub, email, name)
	if err != nil {
		return db.User{}, fmt.Errorf("create user: %w", err)
	}

	return user, nil
}

func (h *AuthHandler) isSecureRequest(r *http.Request) bool {
	return r.TLS != nil || (!strings.HasPrefix(r.Host, "localhost:") && !strings.HasPrefix(r.Host, "127.0.0.1:"))
}

func generateState() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)
}
