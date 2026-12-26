package play

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gothreads/internal/clock"
	"gothreads/internal/service"
)

type Record struct {
	Game        Game
	Day         time.Time
	State       []byte
	CompletedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type RecordInput struct {
	Game  Game
	Day   time.Time
	State []byte
}

type Store interface {
	GetDailyPlay(ctx context.Context, game Game, day time.Time) (Record, error)
	InsertDailyPlay(ctx context.Context, in RecordInput) (Record, bool, error)
	CompleteDailyPlay(ctx context.Context, in RecordInput) (Record, error)
	ListCompletedDays(ctx context.Context, game Game) ([]time.Time, error)
}

type Daily[S any] struct {
	Game        Game
	Day         time.Time
	State       S
	CompletedAt *time.Time
}

func (d Daily[S]) Completed() bool {
	return d.CompletedAt != nil
}

type DailyInput[S any] struct {
	Game  Game
	Day   time.Time
	Build func() S
}

type CompleteInput[S any] struct {
	Game  Game
	Day   time.Time
	State S
}

type Service struct {
	store Store
	now   func() time.Time
}

func NewService(store Store) *Service {
	return &Service{store: store, now: time.Now}
}

func (s *Service) WithNow(now func() time.Time) *Service {
	s.now = now
	return s
}

// GetOrCreateDaily calls Build only when the day has no row yet, so a game's pick stays fixed once made.
func GetOrCreateDaily[S any](ctx context.Context, s *Service, in DailyInput[S]) (Daily[S], error) {
	rec, err := s.store.GetDailyPlay(ctx, in.Game, in.Day)
	if err == nil {
		return decodeDaily[S](rec)
	}
	if !errors.Is(err, service.ErrNotFound) {
		return Daily[S]{}, fmt.Errorf("failed to get %s daily play: %w", in.Game, err)
	}

	state, err := json.Marshal(in.Build())
	if err != nil {
		return Daily[S]{}, fmt.Errorf("failed to encode %s daily state: %w", in.Game, err)
	}
	rec, inserted, err := s.store.InsertDailyPlay(ctx, RecordInput{Game: in.Game, Day: in.Day, State: state})
	if err != nil {
		return Daily[S]{}, fmt.Errorf("failed to create %s daily play: %w", in.Game, err)
	}
	if !inserted {
		if rec, err = s.store.GetDailyPlay(ctx, in.Game, in.Day); err != nil {
			return Daily[S]{}, fmt.Errorf("failed to get %s daily play: %w", in.Game, err)
		}
	}
	return decodeDaily[S](rec)
}

func CompleteDaily[S any](ctx context.Context, s *Service, in CompleteInput[S]) (Daily[S], error) {
	state, err := json.Marshal(in.State)
	if err != nil {
		return Daily[S]{}, fmt.Errorf("failed to encode %s daily state: %w", in.Game, err)
	}
	rec, err := s.store.CompleteDailyPlay(ctx, RecordInput{Game: in.Game, Day: in.Day, State: state})
	if err != nil {
		return Daily[S]{}, fmt.Errorf("failed to complete %s daily play: %w", in.Game, err)
	}
	return decodeDaily[S](rec)
}

func (s *Service) Streak(ctx context.Context, game Game) (Streak, error) {
	days, err := s.store.ListCompletedDays(ctx, game)
	if err != nil {
		return Streak{}, fmt.Errorf("failed to list %s completed days: %w", game, err)
	}
	return StreakFrom(days, clock.TodayAt(s.now(), clock.Location(ctx))), nil
}

func decodeDaily[S any](rec Record) (Daily[S], error) {
	d := Daily[S]{Game: rec.Game, Day: rec.Day, CompletedAt: rec.CompletedAt}
	if err := json.Unmarshal(rec.State, &d.State); err != nil {
		return Daily[S]{}, fmt.Errorf("failed to decode %s daily state: %w", rec.Game, err)
	}
	return d, nil
}
