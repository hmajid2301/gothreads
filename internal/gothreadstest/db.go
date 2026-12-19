package gothreadstest

import (
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/goosemigrator"

	"gothreads/internal/config"
	"gothreads/internal/store/db"
)

var templateMu sync.Mutex

func NewDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return newDB(t, nil)
}

func newDB(t *testing.T, tracer pgx.QueryTracer) *pgxpool.Pool {
	t.Helper()

	SetTestEnvDefaults()

	templateMu.Lock()
	defer templateMu.Unlock()

	projectRoot := findProjectRoot(t)
	if projectRoot == "" {
		t.Fatal("could not find project root")
	}

	migrationsPath := "internal/store/db/sqlc/migrations"
	if _, err := os.Stat(filepath.Join(projectRoot, migrationsPath)); os.IsNotExist(err) {
		t.Fatalf("migrations directory not found: %s", migrationsPath)
	}

	SetTestEnvDefaults()

	conf, err := config.LoadConfig(t.Context())
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}

	cfg := pgTestDBConfig(t, conf.DB)

	sqlDB := pgtestdb.New(t, cfg, goosemigrator.New(migrationsPath, goosemigrator.WithFS(os.DirFS(projectRoot))))

	pgxConfig, err := pgxpool.ParseConfig(buildConnectionURL(sqlDB, cfg))
	if err != nil {
		t.Fatalf("failed to parse database URL: %v", err)
	}

	if tracer != nil {
		pgxConfig.ConnConfig.Tracer = tracer
	}

	db.ConfigurePool(pgxConfig, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))

	pool, err := pgxpool.NewWithConfig(t.Context(), pgxConfig)
	if err != nil {
		t.Fatalf("failed to create connection pool: %v", err)
	}

	t.Cleanup(pool.Close)
	return pool
}

func pgTestDBConfig(t *testing.T, db config.Database) pgtestdb.Config {
	t.Helper()
	return pgtestdb.Config{
		DriverName: "pgx",
		User:       db.User,
		Password:   db.Password,
		Host:       db.Host,
		Port:       fmt.Sprintf("%d", db.Port),
		Database:   "postgres",
		Options:    fmt.Sprintf("sslmode=%s", db.SSLMode),
		TestRole: &pgtestdb.Role{
			Username:     "pgtdbuser",
			Password:     pgtestdb.DefaultRolePassword,
			Capabilities: "NOSUPERUSER NOCREATEDB CREATEROLE",
		},
	}
}

func buildConnectionURL(db *sql.DB, cfg pgtestdb.Config) string {
	var dbName string
	if err := db.QueryRow("SELECT current_database()").Scan(&dbName); err != nil {
		panic("failed to get database name: " + err.Error())
	}

	return "postgres://" + cfg.User + ":" + cfg.Password + "@" + cfg.Host + ":" + cfg.Port + "/" + dbName + "?sslmode=disable"
}

func SetTestEnvDefaults() {
	defaults := map[string]string{
		"GOTHREADS_DB_HOST":             "localhost",
		"GOTHREADS_DB_PORT":             "5434",
		"GOTHREADS_DB_USER":             "postgres",
		"GOTHREADS_DB_PASSWORD":         "postgres",
		"GOTHREADS_DB_NAME":             "gothreads",
		"GOTHREADS_DB_SSL_MODE":         "disable",
		"GOTHREADS_OAUTH_ISSUER_URL":    "http://localhost:8090/default",
		"GOTHREADS_OAUTH_CLIENT_ID":     "default",
		"GOTHREADS_OAUTH_CLIENT_SECRET": "secret",
		"GOTHREADS_OAUTH_PROVIDER":      "authentik",
		"GOTHREADS_S3_ENDPOINT":         "http://localhost:9020",
		"GOTHREADS_S3_ACCESS_KEY":       "GKa1b2c3d4e5f6a7b8c9d0e1f2",
		"GOTHREADS_S3_SECRET_KEY":       "7d37d093435a41f2aab8f13c19ba067d9776c90215f56614adad6ece597dbb34",
		"GOTHREADS_S3_PUBLIC_URL":       "http://localhost:9020",
		"GOTHREADS_S3_BUCKET":           "gothreads",
		"GOTHREADS_AI_BASE_URL":         "http://localhost:11434",
		"GOTHREADS_AI_VISION_MODEL":     "test",
		"GOTHREADS_AI_TEXT_MODEL":       "test",
		"GOTHREADS_REMBG_URL":           "http://localhost:5001",
	}
	for k, v := range defaults {
		if os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}

func findProjectRoot(t *testing.T) string {
	t.Helper()

	wd, err := os.Getwd()
	if err != nil {
		return ""
	}

	for dir := wd; ; {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
