package gothreadstest

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"

	pgxuuid "github.com/jackc/pgx-gofrs-uuid"
	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/goosemigrator"

	"gothreads/internal/config"
)

var templateMu sync.Mutex

func NewDB(t *testing.T) *pgxpool.Pool {
	t.Helper()

	templateMu.Lock()
	defer templateMu.Unlock()

	originalWd, _ := os.Getwd()
	projectRoot := findProjectRoot(t)
	if projectRoot == "" {
		t.Fatal("could not find project root")
	}

	if err := os.Chdir(projectRoot); err != nil {
		t.Fatalf("failed to change to project root: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(originalWd) })

	migrationsPath := "internal/store/db/sqlc/migrations"
	if _, err := os.Stat(migrationsPath); os.IsNotExist(err) {
		t.Fatalf("migrations directory not found: %s", migrationsPath)
	}

	conf, err := config.LoadConfig(t.Context())
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}

	cfg := pgTestDBConfigFromURI(t, conf.DB.URI)

	sqlDB := pgtestdb.New(t, cfg, goosemigrator.New(migrationsPath))

	pgxConfig, err := pgxpool.ParseConfig(buildConnectionURL(sqlDB, cfg))
	if err != nil {
		t.Fatalf("failed to parse database URL: %v", err)
	}

	pgxConfig.AfterConnect = func(_ context.Context, conn *pgx.Conn) error {
		pgxuuid.Register(conn.TypeMap())
		return nil
	}

	pool, err := pgxpool.NewWithConfig(t.Context(), pgxConfig)
	if err != nil {
		t.Fatalf("failed to create connection pool: %v", err)
	}

	t.Cleanup(pool.Close)
	return pool
}

func pgTestDBConfigFromURI(t *testing.T, dbURI string) pgtestdb.Config {
	t.Helper()

	u, err := url.Parse(dbURI)
	if err != nil {
		t.Fatalf("failed to parse database URI: %v", err)
	}

	host := u.Hostname()
	if host == "" {
		host = "localhost"
	}

	port := u.Port()
	if port == "" {
		port = "5432"
	}

	user := "postgres"
	if u.User != nil {
		user = u.User.Username()
	}

	password, _ := u.User.Password()

	return pgtestdb.Config{
		DriverName: "pgx",
		User:       user,
		Password:   password,
		Host:       host,
		Port:       port,
		Database:   "postgres",
		Options:    "sslmode=disable",
	}
}

func buildConnectionURL(db *sql.DB, cfg pgtestdb.Config) string {
	var dbName string
	if err := db.QueryRow("SELECT current_database()").Scan(&dbName); err != nil {
		panic("failed to get database name: " + err.Error())
	}

	return "postgres://" + cfg.User + ":" + cfg.Password + "@" + cfg.Host + ":" + cfg.Port + "/" + dbName + "?sslmode=disable"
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
