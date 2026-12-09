package config

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/sethvargo/go-envconfig"
)

type Config struct {
	DB     Database `env:", prefix=GOTHREADS_DB_"`
	Server Server   `env:", prefix=GOTHREADS_SERVER_"`
	App    App      `env:", prefix=GOTHREADS_"`
	OAuth  OAuth    `env:", prefix=GOTHREADS_OAUTH_"`
	S3     S3       `env:", prefix=GOTHREADS_S3_"`
	AI     AI       `env:", prefix=GOTHREADS_AI_"`
	Rembg  Rembg    `env:", prefix=GOTHREADS_REMBG_"`
	Weather Weather `env:", prefix=GOTHREADS_WEATHER_"`
	ProductPage ProductPage `env:", prefix=GOTHREADS_PRODUCT_PAGE_"`
	Demo        Demo        `env:", prefix=GOTHREADS_DEMO_"`
}

var ErrDemoInProduction = errors.New("GOTHREADS_DEMO_ENABLED=true is not allowed when GOTHREADS_ENVIRONMENT=production")

type Demo struct {
	Enabled bool `env:"ENABLED, default=false"`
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
	Environment string `env:"ENVIRONMENT, default=development"`
	LogLevel    string `env:"LOG_LEVEL, default=info"`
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
	BaseURL     string `env:"BASE_URL, required"`
	VisionModel string `env:"VISION_MODEL, required"`
	TextModel   string `env:"TEXT_MODEL, required"`
}

type Weather struct {
	GeocodingURL string        `env:"GEOCODING_URL, default=https://geocoding-api.open-meteo.com"`
	ForecastURL  string        `env:"FORECAST_URL, default=https://api.open-meteo.com"`
	CacheTTL     time.Duration `env:"CACHE_TTL, default=30m"`
}

type ProductPage struct {
	Timeout time.Duration `env:"TIMEOUT, default=10s"`
	AllowPrivate bool `env:"ALLOW_PRIVATE, default=false"`
}

type Rembg struct {
	URL string `env:"URL, required"`
}

func LoadConfig(ctx context.Context) (*Config, error) {
	var cfg Config
	if err := envconfig.Process(ctx, &cfg); err != nil {
		return nil, fmt.Errorf("process env config: %w", err)
	}

	if err := validateServerConfig(cfg.Server); err != nil {
		return nil, err
	}

	if cfg.Demo.Enabled && strings.EqualFold(cfg.App.Environment, "production") {
		return nil, ErrDemoInProduction
	}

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
