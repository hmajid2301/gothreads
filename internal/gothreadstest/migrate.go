package gothreadstest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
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

// Prod runs goose as a role that owns the tables but is no superuser and has no BYPASSRLS, so FORCE ROW LEVEL SECURITY applies to it.
func MigrateUpToAsOwner(t *testing.T, pool *pgxpool.Pool, version int64) {
	t.Helper()
	owner := OwnerPool(t, pool)
	migrator := migratorRole(t, owner)
	cfg := owner.Config().Copy()
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, fmt.Sprintf("SET ROLE %s", migrator))
		return err
	}
	asOwner, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatalf("failed to create migrator pool: %v", err)
	}
	t.Cleanup(asOwner.Close)
	if _, err := newProvider(t, asOwner).UpTo(t.Context(), version); err != nil {
		t.Fatalf("failed to migrate up to %d as the table owner: %v", version, err)
	}
}

func migratorRole(t *testing.T, owner *pgxpool.Pool) string {
	t.Helper()

	const role = "gothreads_test_migrator"
	_, err := owner.Exec(t.Context(), fmt.Sprintf(`DO $$ BEGIN
		CREATE ROLE %[1]s NOSUPERUSER NOBYPASSRLS NOLOGIN;
	EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL;
	END $$`, role))
	if err != nil {
		t.Fatalf("failed to create migrator role: %v", err)
	}
	_, err = owner.Exec(t.Context(), fmt.Sprintf(`DO $$
	DECLARE r record;
	BEGIN
		EXECUTE format('GRANT CREATE, TEMPORARY ON DATABASE %%I TO %[1]s', current_database());
		GRANT USAGE, CREATE ON SCHEMA public TO %[1]s;
		GRANT gothreads_app_user TO %[1]s;
		FOR r IN SELECT tablename FROM pg_tables WHERE schemaname = 'public' LOOP
			EXECUTE format('ALTER TABLE public.%%I OWNER TO %[1]s', r.tablename);
		END LOOP;
		FOR r IN SELECT sequencename FROM pg_sequences WHERE schemaname = 'public' LOOP
			EXECUTE format('ALTER SEQUENCE public.%%I OWNER TO %[1]s', r.sequencename);
		END LOOP;
		FOR r IN SELECT p.oid::regprocedure AS fn FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'public' AND p.prokind = 'f' LOOP
			EXECUTE format('ALTER FUNCTION %%s OWNER TO %[1]s', r.fn);
		END LOOP;
	END $$`, role))
	if err != nil {
		t.Fatalf("failed to hand the tables to the migrator role: %v", err)
	}
	return role
}

func migrationProvider(t *testing.T, pool *pgxpool.Pool) *goose.Provider {
	t.Helper()
	return newProvider(t, OwnerPool(t, pool))
}

func newProvider(t *testing.T, pool *pgxpool.Pool) *goose.Provider {
	t.Helper()

	root := findProjectRoot(t)
	fsys := os.DirFS(filepath.Join(root, "internal/store/db/sqlc/migrations"))
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fsys)
	if err != nil {
		t.Fatalf("failed to create goose provider: %v", err)
	}
	return provider
}
