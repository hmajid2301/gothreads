package config

import (
	"log/slog"
	"testing"
	"time"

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
		require.Equal(t, "test-ai-key", cfg.AI.APIKey)
		require.Equal(t, "u2net", cfg.Rembg.Model)
	})

	t.Run("loads without an AI provider", func(t *testing.T) {
		setRequiredEnv(t)
		for _, key := range []string{"GOTHREADS_AI_BASE_URL", "GOTHREADS_AI_API_KEY", "GOTHREADS_AI_VISION_MODEL", "GOTHREADS_AI_TEXT_MODEL"} {
			t.Setenv(key, "")
		}

		cfg, err := LoadConfig(t.Context())

		require.NoError(t, err)
		require.False(t, cfg.AI.Enabled())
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

func TestUnitMCPConfig(t *testing.T) {
	tests := []struct {
		name          string
		env           map[string]string
		wantErr       string
		wantAudiences []string
	}{
		{name: "disabled by default", wantAudiences: []string{""}},
		{
			name:    "enabled requires resource url",
			env:     map[string]string{"GOTHREADS_MCP_ENABLED": "true"},
			wantErr: `expected GOTHREADS_MCP_RESOURCE_URL to be an absolute URL but received: ""`,
		},
		{
			name:    "rejects relative resource url",
			env:     map[string]string{"GOTHREADS_MCP_ENABLED": "true", "GOTHREADS_MCP_RESOURCE_URL": "/mcp"},
			wantErr: `expected GOTHREADS_MCP_RESOURCE_URL to be an absolute URL but received: "/mcp"`,
		},
		{
			name:    "rejects identical scopes",
			env:     map[string]string{"GOTHREADS_MCP_ENABLED": "true", "GOTHREADS_MCP_RESOURCE_URL": "https://x/mcp", "GOTHREADS_MCP_WRITE_SCOPE": "gothreads:read"},
			wantErr: "expected distinct non-empty MCP read and write scopes",
		},
		{
			name:          "audience defaults to resource url",
			env:           map[string]string{"GOTHREADS_MCP_ENABLED": "true", "GOTHREADS_MCP_RESOURCE_URL": "https://x/mcp"},
			wantAudiences: []string{"https://x/mcp"},
		},
		{
			name:          "explicit audiences",
			env:           map[string]string{"GOTHREADS_MCP_ENABLED": "true", "GOTHREADS_MCP_RESOURCE_URL": "https://x/mcp", "GOTHREADS_MCP_AUDIENCES": "a,b"},
			wantAudiences: []string{"a", "b"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequiredEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			cfg, err := LoadConfig(t.Context())
			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.wantAudiences, cfg.MCP.AllowedAudiences())
		})
	}
}

func TestUnitPublicBaseURLConfig(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr string
	}{
		{name: "unset", want: ""},
		{name: "absolute url", raw: "https://threads.example", want: "https://threads.example"},
		{name: "trailing slash trimmed", raw: "https://threads.example/", want: "https://threads.example"},
		{name: "relative url", raw: "/threads", wantErr: `expected GOTHREADS_PUBLIC_BASE_URL to be an absolute URL but received: "/threads"`},
		{name: "unsupported scheme", raw: "ftp://threads.example", wantErr: `expected GOTHREADS_PUBLIC_BASE_URL to be an absolute URL but received: "ftp://threads.example"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("GOTHREADS_PUBLIC_BASE_URL", tt.raw)

			cfg, err := LoadConfig(t.Context())

			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, cfg.App.PublicBaseURL)
		})
	}
}

func TestUnitEmbedConfig(t *testing.T) {
	tests := []struct {
		name        string
		baseURL     string
		wantEnabled bool
	}{
		{name: "off without a base url", wantEnabled: false},
		{name: "on with a base url", baseURL: "http://ollama:11434", wantEnabled: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequiredEnv(t)
			t.Setenv("GOTHREADS_EMBED_BASE_URL", tt.baseURL)

			cfg, err := LoadConfig(t.Context())

			require.NoError(t, err)
			require.Equal(t, tt.wantEnabled, cfg.Embed.Enabled())
			require.Equal(t, "embeddinggemma-2:440m", cfg.Embed.Model)
			require.Equal(t, 256, cfg.Embed.Dims)
			require.Equal(t, time.Hour, cfg.Embed.SweepInterval)
		})
	}
}

func TestUnitImportConfig(t *testing.T) {
	tests := []struct {
		name    string
		max     string
		wantMax int64
	}{
		{name: "defaults to one gibibyte", wantMax: 1073741824},
		{name: "overrides the max bytes", max: "1048576", wantMax: 1048576},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequiredEnv(t)
			if tt.max != "" {
				t.Setenv("GOTHREADS_IMPORT_MAX_BYTES", tt.max)
			}

			cfg, err := LoadConfig(t.Context())

			require.NoError(t, err)
			require.Equal(t, tt.wantMax, cfg.Import.MaxBytes)
		})
	}
}

func TestUnitWeatherHistoryConfig(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Weather
		wantErr string
	}{
		{
			name: "defaults keep history off",
			want: Weather{ArchiveURL: "https://archive-api.open-meteo.com", HistoryMinInterval: 5 * time.Second, HistoryDailyLimit: 2000},
		},
		{
			name: "overrides",
			env: map[string]string{
				"GOTHREADS_WEATHER_ARCHIVE_URL": "http://smocker:9024", "GOTHREADS_WEATHER_API_KEY": "key",
				"GOTHREADS_WEATHER_HISTORY_ENABLED": "true", "GOTHREADS_WEATHER_HISTORY_MIN_INTERVAL": "30s",
				"GOTHREADS_WEATHER_HISTORY_DAILY_LIMIT": "100", "GOTHREADS_WEATHER_HISTORY_SECRET": weatherSecret,
			},
			want: Weather{ArchiveURL: "http://smocker:9024", APIKey: "key", HistoryEnabled: true, HistoryMinInterval: 30 * time.Second, HistoryDailyLimit: 100, HistorySecret: weatherSecret},
		},
		{
			name:    "zero daily limit is rejected",
			env:     map[string]string{"GOTHREADS_WEATHER_HISTORY_DAILY_LIMIT": "0"},
			wantErr: "GOTHREADS_WEATHER_HISTORY_DAILY_LIMIT",
		},
		{
			name:    "negative daily limit is rejected",
			env:     map[string]string{"GOTHREADS_WEATHER_HISTORY_DAILY_LIMIT": "-5"},
			wantErr: "GOTHREADS_WEATHER_HISTORY_DAILY_LIMIT",
		},
		{
			name:    "daily limit above the default is rejected",
			env:     map[string]string{"GOTHREADS_WEATHER_HISTORY_DAILY_LIMIT": "2001"},
			wantErr: "GOTHREADS_WEATHER_HISTORY_DAILY_LIMIT",
		},
		{
			name:    "interval below the default is rejected",
			env:     map[string]string{"GOTHREADS_WEATHER_HISTORY_MIN_INTERVAL": "1s"},
			wantErr: "GOTHREADS_WEATHER_HISTORY_MIN_INTERVAL",
		},
		{
			name:    "enabled history needs a secret",
			env:     map[string]string{"GOTHREADS_WEATHER_HISTORY_ENABLED": "true", "GOTHREADS_WEATHER_HISTORY_SECRET": "short"},
			wantErr: "GOTHREADS_WEATHER_HISTORY_SECRET",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setRequiredEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}

			cfg, err := LoadConfig(t.Context())

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			got := cfg.Weather
			got.GeocodingURL, got.ForecastURL, got.CacheTTL = "", "", 0
			require.Equal(t, tt.want, got)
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
	t.Setenv("GOTHREADS_AI_API_KEY", "test-ai-key")
	t.Setenv("GOTHREADS_AI_VISION_MODEL", "vision")
	t.Setenv("GOTHREADS_AI_TEXT_MODEL", "text")

	t.Setenv("GOTHREADS_REMBG_URL", "http://rembg")
}

const weatherSecret = "0123456789abcdef0123456789abcdef"
