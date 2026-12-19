package gothreadstest

import (
	"context"
	"testing"

	pgxuuid "github.com/jackc/pgx-gofrs-uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func OwnerPool(t *testing.T, app *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()

	cfg, err := pgxpool.ParseConfig(app.Config().ConnString())
	if err != nil {
		t.Fatalf("failed to parse owner database URL: %v", err)
	}
	cfg.MaxConns = 4
	cfg.AfterConnect = func(_ context.Context, conn *pgx.Conn) error {
		pgxuuid.Register(conn.TypeMap())
		return nil
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatalf("failed to create owner pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}
