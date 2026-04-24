package config

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strings"

	"github.com/sethvargo/go-envconfig"
)

type Config struct {
	DB     Database `env:", prefix=GOTHREADS_DB_"`
	Server Server   `env:", prefix=GOTHREADS_SERVER_"`
	App    App      `env:", prefix=GOTHREADS_"`
	OAuth  OAuth    `env:", prefix=GOTHREADS_OAUTH_"`
	S3     S3       `env:", prefix=GOTHREADS_S3_"`
	Ollama Ollama   `env:", prefix=GOTHREADS_OLLAMA_"`
	Rembg  Rembg    `env:", prefix=GOTHREADS_REMBG_"`
}

type Database struct {
	URI string `env:"DATABASE_URL, default=postgres://postgres:postgres@localhost:5434/gothreads?sslmode=disable"`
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
	IssuerURL    string `env:"ISSUER_URL, default=http://localhost:8090/default"`
	ClientID     string `env:"CLIENT_ID, default=default"`
	ClientSecret string `env:"CLIENT_SECRET, default=secret"`
	Provider     string `env:"PROVIDER, default=authentik"`
}

type S3 struct {
	Endpoint  string `env:"ENDPOINT, default=http://localhost:8333"`
	AccessKey string `env:"ACCESS_KEY, default=admin"`
	SecretKey string `env:"SECRET_KEY, default=admin123"`
	Bucket    string `env:"BUCKET, default=gothreads"`
	PublicURL string `env:"PUBLIC_URL, default=http://localhost:8333"`
	Region    string `env:"REGION, default=us-east-1"`
}

type Ollama struct {
	BaseURL     string `env:"BASE_URL, default=http://localhost:11434"`
	VisionModel string `env:"VISION_MODEL, default=qwen3-vl:8b"`
	TextModel   string `env:"TEXT_MODEL, default=llama3.2"`
}

type Rembg struct {
	URL string `env:"URL, default=http://localhost:5001"`
}

func LoadConfig(ctx context.Context) (*Config, error) {
	var cfg Config
	if err := envconfig.Process(ctx, &cfg); err != nil {
		return nil, fmt.Errorf("process env config: %w", err)
	}

	if err := validateServerConfig(cfg.Server); err != nil {
		return nil, err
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
