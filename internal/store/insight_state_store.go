package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type InsightStateStore struct {
	queries *db.Queries
}

func NewInsightStateStore(pool *pgxpool.Pool) *InsightStateStore {
	return &InsightStateStore{queries: db.New(pool)}
}

func (s *InsightStateStore) ListInsightStates(ctx context.Context, today time.Time) ([]service.InsightState, error) {
	rows, err := s.queries.ListInsightStates(ctx, pgtype.Date{Time: today, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("failed to list insight states: %w", err)
	}
	return insightStates(rows), nil
}

func (s *InsightStateStore) UpsertInsightState(ctx context.Context, st service.InsightState) (service.InsightState, error) {
	row, err := s.queries.UpsertInsightState(ctx, db.UpsertInsightStateParams{
		InsightKey: st.Key, Rule: st.Rule, State: st.State, Action: optionalString(st.Action), SnoozeUntil: pgDate(st.SnoozeUntil),
	})
	if err != nil {
		return service.InsightState{}, fmt.Errorf("failed to upsert insight state: %w", err)
	}
	return insightState(row), nil
}

func (s *InsightStateStore) DeleteInsightState(ctx context.Context, key string) error {
	if err := s.queries.DeleteInsightState(ctx, key); err != nil {
		return fmt.Errorf("failed to delete insight state: %w", err)
	}
	return nil
}

func (s *InsightStateStore) ListInsightStatesSince(ctx context.Context, since time.Time) ([]service.InsightState, error) {
	rows, err := s.queries.ListInsightStatesSince(ctx, pgtype.Timestamptz{Time: since, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("failed to list insight states since %s: %w", since.Format(time.RFC3339), err)
	}
	return insightStates(rows), nil
}

func insightStates(rows []db.InsightState) []service.InsightState {
	out := make([]service.InsightState, len(rows))
	for i, r := range rows {
		out[i] = insightState(r)
	}
	return out
}

func insightState(r db.InsightState) service.InsightState {
	return service.InsightState{
		Key: r.InsightKey, Rule: r.Rule, State: r.State, Action: ptrToString(r.Action),
		SnoozeUntil: datePtrFromPg(r.SnoozeUntil), CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
}
