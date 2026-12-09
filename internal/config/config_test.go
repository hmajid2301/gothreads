package config

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDatabase_DSN(t *testing.T) {
	t.Parallel()

	t.Run("includes optional fields when set", func(t *testing.T) {
		t.Parallel()

		dsn := Database{
			Host:     "db",
			Port:     5432,
			User:     "app",
			Password: "secret",
			Name:     "gothreads",
			SSLMode:  "disable",
		}.DSN()

		require.Equal(t, "host=db user=app dbname=gothreads sslmode=disable port=5432 password=secret", dsn)
	})

	t.Run("omits empty optional fields", func(t *testing.T) {
		t.Parallel()

		dsn := Database{
			Host:    "db",
			User:    "app",
			Name:    "gothreads",
			SSLMode: "require",
		}.DSN()

		require.Equal(t, "host=db user=app dbname=gothreads sslmode=require", dsn)
	})
}

func TestLoadConfig(t *testing.T) {
	t.Run("loads required env", func(t *testing.T) {
		setRequiredEnv(t)

		cfg, err := LoadConfig(t.Context())
		require.NoError(t, err)
		require.Equal(t, "db", cfg.DB.Host)
		require.Equal(t, 5432, cfg.DB.Port)
		require.Equal(t, "app", cfg.DB.User)
		require.Equal(t, 8080, cfg.Server.Port)
		require.Equal(t, "127.0.0.1", cfg.Server.Host)
		require.Equal(t, "debug", cfg.App.LogLevel)
		require.Equal(t, "http://ai", cfg.AI.BaseURL)
	})

	t.Run("fails validation for invalid port", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("GOTHREADS_SERVER_PORT", "70000")

		_, err := LoadConfig(t.Context())
		require.EqualError(t, err, "expected port to be between 1 and 65535 but received: 70000")
	})

	t.Run("fails validation for invalid host", func(t *testing.T) {
		setRequiredEnv(t)
		t.Setenv("GOTHREADS_SERVER_HOST", "localhost")

		_, err := LoadConfig(t.Context())
		require.EqualError(t, err, "expected valid IPv4 address but received: <nil>")
	})

	tests := []struct {
		name        string
		environment string
		demo        string
		wantDemo    bool
		wantErr     error
	}{
		{name: "demo disabled by default", environment: "production"},
		{name: "demo enabled outside production", environment: "demo", demo: "true", wantDemo: true},
		{name: "demo enabled in production is rejected", environment: "production", demo: "true", wantErr: ErrDemoInProduction},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("GOTHREADS_ENVIRONMENT", tt.environment)
			if tt.demo != "" {
				t.Setenv("GOTHREADS_DEMO_ENABLED", tt.demo)
			}

			cfg, err := LoadConfig(t.Context())
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.wantDemo, cfg.Demo.Enabled)
		})
	}
}

func TestConfig_GetSlogLevel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		level string
		want  slog.Level
	}{
		{name: "debug", level: "debug", want: slog.LevelDebug},
		{name: "info", level: "INFO", want: slog.LevelInfo},
		{name: "warn", level: "warn", want: slog.LevelWarn},
		{name: "error", level: "error", want: slog.LevelError},
		{name: "unknown defaults to info", level: "nope", want: slog.LevelInfo},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := Config{App: App{LogLevel: tt.level}}
			require.Equal(t, tt.want, cfg.GetSlogLevel())
		})
	}
}

func setRequiredEnv(t *testing.T) {
	t.Helper()

	t.Setenv("GOTHREADS_DB_HOST", "db")
	t.Setenv("GOTHREADS_DB_PORT", "5432")
	t.Setenv("GOTHREADS_DB_USER", "app")
	t.Setenv("GOTHREADS_DB_PASSWORD", "secret")
	t.Setenv("GOTHREADS_DB_NAME", "gothreads")
	t.Setenv("GOTHREADS_DB_SSL_MODE", "disable")

	t.Setenv("GOTHREADS_SERVER_HOST", "127.0.0.1")
	t.Setenv("GOTHREADS_SERVER_PORT", "8080")

	t.Setenv("GOTHREADS_ENVIRONMENT", "test")
	t.Setenv("GOTHREADS_LOG_LEVEL", "debug")

	t.Setenv("GOTHREADS_OAUTH_ISSUER_URL", "http://issuer")
	t.Setenv("GOTHREADS_OAUTH_CLIENT_ID", "client")
	t.Setenv("GOTHREADS_OAUTH_CLIENT_SECRET", "secret")
	t.Setenv("GOTHREADS_OAUTH_PROVIDER", "test")

	t.Setenv("GOTHREADS_S3_ENDPOINT", "http://s3")
	t.Setenv("GOTHREADS_S3_ACCESS_KEY", "key")
	t.Setenv("GOTHREADS_S3_SECRET_KEY", "secret")
	t.Setenv("GOTHREADS_S3_BUCKET", "bucket")
	t.Setenv("GOTHREADS_S3_PUBLIC_URL", "http://public")
	t.Setenv("GOTHREADS_S3_REGION", "us-east-1")

	t.Setenv("GOTHREADS_AI_BASE_URL", "http://ai")
	t.Setenv("GOTHREADS_AI_VISION_MODEL", "vision")
	t.Setenv("GOTHREADS_AI_TEXT_MODEL", "text")

	t.Setenv("GOTHREADS_REMBG_URL", "http://rembg")
}
