package db

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	pgxuuid "github.com/jackc/pgx-gofrs-uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/identity"
)

type DB struct {
	*Queries
	Pool *pgxpool.Pool
}

func NewPool(ctx context.Context, dsn string, logger *slog.Logger) (*pgxpool.Pool, error) {
	pgxConfig, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse db uri: %w", err)
	}

	pgxConfig.MaxConns = 25
	pgxConfig.MinConns = 5
	pgxConfig.MaxConnLifetime = time.Hour
	pgxConfig.MaxConnIdleTime = 30 * time.Minute
	pgxConfig.HealthCheckPeriod = 5 * time.Minute
	pgxConfig.ConnConfig.ConnectTimeout = 30 * time.Second

	pgxConfig.AfterConnect = func(_ context.Context, conn *pgx.Conn) error {
		pgxuuid.Register(conn.TypeMap())
		return nil
	}

	pgxConfig.PrepareConn = func(ctx context.Context, conn *pgx.Conn) (bool, error) {
		// INFO: always set gothreads_app_user so RLS applies even for unauth requests.
		// The pool connects as gothreads (table owner, non-superuser) and drops to
		// this non-owner role. Unauth requests get an empty user id, which makes
		// app_current_user_id() return NULL, so ownership policies deny every row.
		if _, err := conn.Exec(ctx, "SET ROLE gothreads_app_user"); err != nil {
			return false, fmt.Errorf("set role: %w", err)
		}

		userID, shareToken := RLSContext(ctx)
		if _, err := conn.Exec(ctx, "SELECT set_config('app.current_user_id', $1, false), set_config('app.share_token', $2, false)", userID, shareToken); err != nil {
			return false, fmt.Errorf("failed to set RLS context: %w", err)
		}
		return true, nil
	}

	pgxConfig.AfterRelease = func(conn *pgx.Conn) bool {
		if _, err := conn.Exec(context.Background(), "RESET ROLE"); err != nil {
			logger.Error("failed to reset role", slog.Any("error", err))
			return false
		}
		if _, err := conn.Exec(context.Background(), "SELECT set_config('app.current_user_id', '', false), set_config('app.share_token', '', false)"); err != nil {
			logger.Error("failed to reset RLS user context", slog.Any("error", err))
			return false
		}
		return true
	}

	pool, err := pgxpool.NewWithConfig(ctx, pgxConfig)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	return pool, nil
}

// RLSContext returns the session values for the row-level security policies.
// A share view sets only the token, never a user, so it can read the link
// owner's shared rows but write nothing.
func RLSContext(ctx context.Context) (userID, shareToken string) {
	if share, ok := identity.GetShareFromContext(ctx); ok {
		return "", share.Token
	}
	if user := identity.GetFromContext(ctx); user.IsAuthenticated {
		return user.UserID.String(), ""
	}
	return "", ""
}

func NewDB(pool *pgxpool.Pool) *DB {
	return &DB{Queries: New(pool), Pool: pool}
}
