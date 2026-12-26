package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type CleanoutStore struct {
	pool *pgxpool.Pool
}

func NewCleanoutStore(pool *pgxpool.Pool) *CleanoutStore {
	return &CleanoutStore{pool: pool}
}

func (s *CleanoutStore) OpenCleanoutSession(ctx context.Context) (service.CleanoutSession, error) {
	q := db.New(s.pool)
	row, err := q.GetOpenCleanoutSession(ctx)
	if err != nil {
		return service.CleanoutSession{}, fmt.Errorf("failed to get open clean-out session: %w", mapNotFound(err))
	}
	session, err := cleanoutSession(row)
	if err != nil {
		return service.CleanoutSession{}, err
	}
	decisions, err := q.ListCleanoutDecisions(ctx, row.ID)
	if err != nil {
		return service.CleanoutSession{}, fmt.Errorf("failed to list clean-out decisions: %w", err)
	}
	session.Decisions = make([]service.CleanoutDecision, len(decisions))
	for i, d := range decisions {
		session.Decisions[i] = service.CleanoutDecision{ItemID: d.ItemID, Decision: d.Decision, DecidedAt: timeFromTimestamptz(d.DecidedAt)}
	}
	return session, nil
}

func (s *CleanoutStore) CreateCleanoutSession(ctx context.Context, scope service.CleanoutScope) (service.CleanoutSession, error) {
	raw, err := json.Marshal(scope)
	if err != nil {
		return service.CleanoutSession{}, fmt.Errorf("failed to encode clean-out scope: %w", err)
	}
	row, err := db.New(s.pool).CreateCleanoutSession(ctx, raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.OpenCleanoutSession(ctx)
	}
	if err != nil {
		return service.CleanoutSession{}, fmt.Errorf("failed to create clean-out session: %w", mapNotFound(err))
	}
	return cleanoutSession(db.GetOpenCleanoutSessionRow(row))
}

func (s *CleanoutStore) UpsertCleanoutDecision(ctx context.Context, in service.CleanoutDecisionInput) error {
	n, err := db.New(s.pool).UpsertCleanoutDecision(ctx, db.UpsertCleanoutDecisionParams{
		SessionID: in.SessionID, ItemID: in.ItemID, Decision: in.Decision,
	})
	if err != nil {
		return fmt.Errorf("failed to save clean-out decision: %w", mapNotFound(err))
	}
	if n == 0 {
		return fmt.Errorf("failed to save clean-out decision: %w", service.ErrNotFound)
	}
	return nil
}

func (s *CleanoutStore) UndoCleanoutDecision(ctx context.Context, sessionID uuid.UUID) (uuid.UUID, error) {
	itemID, err := db.New(s.pool).DeleteLastCleanoutDecision(ctx, sessionID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to undo clean-out decision: %w", mapNotFound(err))
	}
	return itemID, nil
}

func (s *CleanoutStore) DiscardCleanoutSession(ctx context.Context, sessionID uuid.UUID) error {
	n, err := db.New(s.pool).DeleteOpenCleanoutSession(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("failed to discard clean-out session: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("failed to discard clean-out session: %w", service.ErrNotFound)
	}
	return nil
}

func (s *CleanoutStore) ApplyCleanoutSession(ctx context.Context, sessionID uuid.UUID) error {
	n, err := db.New(s.pool).ApplyCleanoutSession(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("failed to apply clean-out session: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("failed to apply clean-out session: %w", service.ErrNotFound)
	}
	return nil
}

func (s *CleanoutStore) LastCleanoutFollowUp(ctx context.Context) (service.CleanoutFollowUp, error) {
	q := db.New(s.pool)
	session, err := q.GetLastAppliedCleanoutSession(ctx)
	if err != nil {
		return service.CleanoutFollowUp{}, fmt.Errorf("failed to get last applied clean-out session: %w", mapNotFound(err))
	}
	rows, err := q.ListCleanoutFollowUps(ctx, session.ID)
	if err != nil {
		return service.CleanoutFollowUp{}, fmt.Errorf("failed to list clean-out follow-ups: %w", err)
	}
	followUp := service.CleanoutFollowUp{SessionID: session.ID, AppliedAt: timeFromTimestamptz(session.AppliedAt)}
	for _, row := range rows {
		item := service.CleanoutFollowUpItem{Item: service.ItemFromRow(row.Item), RepairLogged: row.RepairLogged}
		if row.Decision == service.CleanoutSell {
			followUp.Sell = append(followUp.Sell, item)
		} else {
			followUp.Repair = append(followUp.Repair, item)
		}
	}
	return followUp, nil
}

func cleanoutSession(row db.GetOpenCleanoutSessionRow) (service.CleanoutSession, error) {
	var scope service.CleanoutScope
	if err := json.Unmarshal(row.Scope, &scope); err != nil {
		return service.CleanoutSession{}, fmt.Errorf("failed to decode clean-out scope: %w", err)
	}
	return service.CleanoutSession{ID: row.ID, Scope: scope, StartedAt: timeFromTimestamptz(row.StartedAt)}, nil
}
