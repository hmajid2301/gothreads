package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/service/play"
	"gothreads/internal/store/db"
)

type DailyPlayStore struct {
	queries *db.Queries
}

func NewDailyPlayStore(pool *pgxpool.Pool) *DailyPlayStore {
	return &DailyPlayStore{queries: db.New(pool)}
}

func (s *DailyPlayStore) GetDailyPlay(ctx context.Context, game play.Game, day time.Time) (play.Record, error) {
	row, err := s.queries.GetDailyPlay(ctx, db.GetDailyPlayParams{Game: string(game), Day: pgtype.Date{Time: day, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return play.Record{}, service.ErrNotFound
	}
	if err != nil {
		return play.Record{}, fmt.Errorf("failed to get daily play: %w", err)
	}
	return dailyPlayRecord(row), nil
}

func (s *DailyPlayStore) InsertDailyPlay(ctx context.Context, in play.RecordInput) (play.Record, bool, error) {
	row, err := s.queries.InsertDailyPlay(ctx, db.InsertDailyPlayParams{
		Game: string(in.Game), Day: pgtype.Date{Time: in.Day, Valid: true}, State: in.State,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return play.Record{}, false, nil
	}
	if err != nil {
		return play.Record{}, false, fmt.Errorf("failed to insert daily play: %w", err)
	}
	return dailyPlayRecord(row), true, nil
}

func (s *DailyPlayStore) CompleteDailyPlay(ctx context.Context, in play.RecordInput) (play.Record, error) {
	row, err := s.queries.CompleteDailyPlay(ctx, db.CompleteDailyPlayParams{
		Game: string(in.Game), Day: pgtype.Date{Time: in.Day, Valid: true}, State: in.State,
	})
	if err != nil {
		return play.Record{}, fmt.Errorf("failed to complete daily play: %w", err)
	}
	return dailyPlayRecord(row), nil
}

func (s *DailyPlayStore) ListCompletedDays(ctx context.Context, game play.Game) ([]time.Time, error) {
	rows, err := s.queries.ListDailyPlayCompletedDays(ctx, string(game))
	if err != nil {
		return nil, fmt.Errorf("failed to list completed daily plays: %w", err)
	}
	days := make([]time.Time, len(rows))
	for i, r := range rows {
		days[i] = r.Time
	}
	return days, nil
}

func dailyPlayRecord(r db.DailyPlay) play.Record {
	rec := play.Record{
		Game: play.Game(r.Game), Day: r.Day.Time, State: r.State,
		CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}
	if r.CompletedAt.Valid {
		completed := r.CompletedAt.Time
		rec.CompletedAt = &completed
	}
	return rec
}
