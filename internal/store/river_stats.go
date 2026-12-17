package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/store/db"
	"gothreads/internal/telemetry"
)

type RiverStats struct {
	queries *db.Queries
}

func NewRiverStats(pool *pgxpool.Pool) *RiverStats {
	return &RiverStats{queries: db.New(pool)}
}

func (s *RiverStats) Backlog(ctx context.Context) ([]telemetry.QueueBacklog, error) {
	rows, err := s.queries.RiverBacklog(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to read river backlog: %w", err)
	}
	out := make([]telemetry.QueueBacklog, len(rows))
	for i, r := range rows {
		out[i] = telemetry.QueueBacklog{Queue: r.Queue, State: r.State, Jobs: r.Jobs, OldestSeconds: r.OldestSeconds}
	}
	return out, nil
}
