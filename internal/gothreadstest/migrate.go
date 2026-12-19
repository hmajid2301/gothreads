package gothreadstest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func MigrateDownTo(t *testing.T, pool *pgxpool.Pool, version int64) {
	t.Helper()
	if _, err := migrationProvider(t, pool).DownTo(t.Context(), version); err != nil {
		t.Fatalf("failed to migrate down to %d: %v", version, err)
	}
}

func MigrateUpTo(t *testing.T, pool *pgxpool.Pool, version int64) {
	t.Helper()
	if _, err := migrationProvider(t, pool).UpTo(t.Context(), version); err != nil {
		t.Fatalf("failed to migrate up to %d: %v", version, err)
	}
}

func migrationProvider(t *testing.T, pool *pgxpool.Pool) *goose.Provider {
	t.Helper()

	root := findProjectRoot(t)
	fsys := os.DirFS(filepath.Join(root, "internal/store/db/sqlc/migrations"))
	sqlDB := stdlib.OpenDBFromPool(OwnerPool(t, pool))
	t.Cleanup(func() { _ = sqlDB.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fsys)
	if err != nil {
		t.Fatalf("failed to create goose provider: %v", err)
	}
	return provider
}
