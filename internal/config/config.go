package config

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/sethvargo/go-envconfig"
)

type Config struct {
	DB          Database    `env:", prefix=GOTHREADS_DB_"`
	Server      Server      `env:", prefix=GOTHREADS_SERVER_"`
	App         App         `env:", prefix=GOTHREADS_"`
	OAuth       OAuth       `env:", prefix=GOTHREADS_OAUTH_"`
	S3          S3          `env:", prefix=GOTHREADS_S3_"`
	AI          AI          `env:", prefix=GOTHREADS_AI_"`
	Rembg       Rembg       `env:", prefix=GOTHREADS_REMBG_"`
	Embed       Embed       `env:", prefix=GOTHREADS_EMBED_"`
	Import      Import      `env:", prefix=GOTHREADS_IMPORT_"`
	Weather     Weather     `env:", prefix=GOTHREADS_WEATHER_"`
	ProductPage ProductPage `env:", prefix=GOTHREADS_PRODUCT_PAGE_"`
	Otel        Otel        `env:", prefix=GOTHREADS_OTEL_"`
	MCP         MCP         `env:", prefix=GOTHREADS_MCP_"`
}

type Database struct {
	Host     string `env:"HOST, required"`
	Port     int    `env:"PORT"`
	User     string `env:"USER, required"`
	Password string `env:"PASSWORD"`
	Name     string `env:"NAME, default=gothreads"`
	SSLMode  string `env:"SSL_MODE, default=true"`
}

func (d Database) DSN() string {
	parts := []string{
		fmt.Sprintf("host=%s", d.Host),
		fmt.Sprintf("user=%s", d.User),
		fmt.Sprintf("dbname=%s", d.Name),
		fmt.Sprintf("sslmode=%s", d.SSLMode),
	}
	if d.Port != 0 {
		parts = append(parts, fmt.Sprintf("port=%d", d.Port))
	}
	if d.Password != "" {
		parts = append(parts, fmt.Sprintf("password=%s", d.Password))
	}
	return strings.Join(parts, " ")
}

type Server struct {
	Host string `env:"HOST, default=0.0.0.0"`
	Port int    `env:"PORT, default=9090"`
}

type App struct {
	Environment   string `env:"ENVIRONMENT, default=development"`
	LogLevel      string `env:"LOG_LEVEL, default=info"`
	PublicBaseURL string `env:"PUBLIC_BASE_URL"`

	OrphanSweepDelete bool `env:"ORPHAN_SWEEP_DELETE, default=false"`
}

type OAuth struct {
	IssuerURL    string `env:"ISSUER_URL, required"`
	ClientID     string `env:"CLIENT_ID, required"`
	ClientSecret string `env:"CLIENT_SECRET, required"`
	Provider     string `env:"PROVIDER, required"`
}

type S3 struct {
	Endpoint  string `env:"ENDPOINT, required"`
	AccessKey string `env:"ACCESS_KEY, required"`
	SecretKey string `env:"SECRET_KEY, required"`
	Bucket    string `env:"BUCKET, default=gothreads"`
	PublicURL string `env:"PUBLIC_URL, required"`
	Region    string `env:"REGION, default=us-east-1"`
}

type AI struct {
	BaseURL     string `env:"BASE_URL"`
	APIKey      string `env:"API_KEY"`
	VisionModel string `env:"VISION_MODEL"`
	TextModel   string `env:"TEXT_MODEL"`
}

func (a AI) Enabled() bool { return strings.TrimSpace(a.BaseURL) != "" }

type aiOffKey struct{}

func WithoutAI(ctx context.Context) context.Context {
	return context.WithValue(ctx, aiOffKey{}, true)
}

func AIOff(ctx context.Context) bool {
	off, _ := ctx.Value(aiOffKey{}).(bool)
	return off
}

type Embed struct {
	BaseURL       string        `env:"BASE_URL"`
	Model         string        `env:"MODEL, default=embeddinggemma-2:440m"`
	Dims          int           `env:"DIMS, default=256"`
	SweepInterval time.Duration `env:"SWEEP_INTERVAL, default=1h"`
}

func (e Embed) Enabled() bool {
	return e.BaseURL != ""
}

type Import struct {
	MaxBytes int64 `env:"MAX_BYTES, default=1073741824"`
}

type Weather struct {
	GeocodingURL string        `env:"GEOCODING_URL, default=https://geocoding-api.open-meteo.com"`
	ForecastURL  string        `env:"FORECAST_URL, default=https://api.open-meteo.com"`
	CacheTTL     time.Duration `env:"CACHE_TTL, default=30m"`
	ArchiveURL   string        `env:"ARCHIVE_URL, default=https://archive-api.open-meteo.com"`
	APIKey       string        `env:"API_KEY"`

	HistoryEnabled     bool          `env:"HISTORY_ENABLED, default=false"`
	HistoryMinInterval time.Duration `env:"HISTORY_MIN_INTERVAL, default=5s"`
	HistoryDailyLimit  int           `env:"HISTORY_DAILY_LIMIT, default=2000"`
	HistorySecret      string        `env:"HISTORY_SECRET"`
}

const (
	weatherHistoryMinInterval = 5 * time.Second
	weatherHistoryDailyLimit  = 2000
	weatherHistorySecretBytes = 32
)

func validateWeatherConfig(cfg Weather) error {
	if cfg.HistoryMinInterval < weatherHistoryMinInterval {
		return fmt.Errorf("expected GOTHREADS_WEATHER_HISTORY_MIN_INTERVAL to be at least %s but received: %s", weatherHistoryMinInterval, cfg.HistoryMinInterval)
	}
	if cfg.HistoryDailyLimit <= 0 || cfg.HistoryDailyLimit > weatherHistoryDailyLimit {
		return fmt.Errorf("expected GOTHREADS_WEATHER_HISTORY_DAILY_LIMIT to be between 1 and %d but received: %d", weatherHistoryDailyLimit, cfg.HistoryDailyLimit)
	}
	if cfg.HistoryEnabled && len(cfg.HistorySecret) < weatherHistorySecretBytes {
		return fmt.Errorf("expected GOTHREADS_WEATHER_HISTORY_SECRET to be at least %d bytes when history is enabled", weatherHistorySecretBytes)
	}
	return nil
}

type ProductPage struct {
	Timeout            time.Duration `env:"TIMEOUT, default=10s"`
	AllowPrivate       bool          `env:"ALLOW_PRIVATE, default=false"`
	CareChromium       string        `env:"CARE_CHROMIUM"`
	CareBwrap          string        `env:"CARE_BWRAP"`
	WebBotKeyPath      string        `env:"WEB_BOT_KEY_PATH"`
	WebBotDirectoryURL string        `env:"WEB_BOT_DIRECTORY_URL"`
}

type Otel struct {
	Endpoint     string        `env:"ENDPOINT"`
	LogsEndpoint string        `env:"LOGS_ENDPOINT"`
	Interval     time.Duration `env:"INTERVAL, default=30s"`
}

type MCP struct {
	Enabled     bool     `env:"ENABLED, default=false"`
	ResourceURL string   `env:"RESOURCE_URL"`
	Audiences   []string `env:"AUDIENCES"`
	ReadScope   string   `env:"READ_SCOPE, default=gothreads:read"`
	WriteScope  string   `env:"WRITE_SCOPE, default=gothreads:write"`
}

func (m MCP) AllowedAudiences() []string {
	if len(m.Audiences) > 0 {
		return m.Audiences
	}
	return []string{m.ResourceURL}
}

func validateMCPConfig(cfg MCP) error {
	if !cfg.Enabled {
		return nil
	}
	u, err := url.Parse(cfg.ResourceURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("expected GOTHREADS_MCP_RESOURCE_URL to be an absolute URL but received: %q", cfg.ResourceURL)
	}
	if cfg.ReadScope == "" || cfg.WriteScope == "" || cfg.ReadScope == cfg.WriteScope {
		return fmt.Errorf("expected distinct non-empty MCP read and write scopes")
	}
	return nil
}

func normalizePublicBaseURL(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", fmt.Errorf("expected GOTHREADS_PUBLIC_BASE_URL to be an absolute URL but received: %q", raw)
	}
	return strings.TrimRight(raw, "/"), nil
}

type Rembg struct {
	URL   string `env:"URL, required"`
	Model string `env:"MODEL, default=u2net"`
}

func LoadConfig(ctx context.Context) (*Config, error) {
	var cfg Config
	if err := envconfig.Process(ctx, &cfg); err != nil {
		return nil, fmt.Errorf("process env config: %w", err)
	}

	if err := validateServerConfig(cfg.Server); err != nil {
		return nil, err
	}

	if err := validateMCPConfig(cfg.MCP); err != nil {
		return nil, err
	}

	if err := validateWeatherConfig(cfg.Weather); err != nil {
		return nil, err
	}

	publicBaseURL, err := normalizePublicBaseURL(cfg.App.PublicBaseURL)
	if err != nil {
		return nil, err
	}
	cfg.App.PublicBaseURL = publicBaseURL

	return &cfg, nil
}

func validateServerConfig(cfg Server) error {
	if cfg.Port < 1 || cfg.Port > 65535 {
		return fmt.Errorf("expected port to be between 1 and 65535 but received: %d", cfg.Port)
	}

	hostIP := net.ParseIP(cfg.Host)
	if hostIP == nil {
		return fmt.Errorf("expected valid IPv4 address but received: %v", hostIP)
	}

	return nil
}

func (c Config) GetSlogLevel() slog.Level {
	switch strings.ToLower(c.App.LogLevel) {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
