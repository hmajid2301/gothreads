package achievements

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
)

// Awards earned within this many days (today included) stay unseen on a kind's first sweep.
const backfillFreshDays = 7

type Store interface {
	LoadSnapshot(ctx context.Context) (Snapshot, error)
	Record(ctx context.Context, in RecordInput) (int, error)
	List(ctx context.Context, in ListInput) ([]Achievement, error)
	ListUnseen(ctx context.Context, kinds []Kind) ([]Achievement, error)
	MarkSeen(ctx context.Context, ids []uuid.UUID) (int, error)
	CountByKind(ctx context.Context) (map[Kind]int, error)
}

type RecordInput struct {
	Awards     []Award
	Kinds      []Kind
	SeenBefore time.Time
}

type ListInput struct {
	Since time.Time
	Kind  Kind
}

type Service struct {
	store Store
	rules []Rule
	now   func() time.Time
}

type NewServiceInput struct {
	Store Store
	Rules []Rule
}

func NewService(in NewServiceInput) *Service {
	rules := in.Rules
	if rules == nil {
		rules = Rules()
	}
	return &Service{store: in.Store, rules: rules, now: time.Now}
}

func (s *Service) WithNow(now func() time.Time) *Service {
	s.now = now
	return s
}

func (s *Service) Sweep(ctx context.Context) (int, error) {
	snap, err := s.snapshot(ctx)
	if err != nil {
		return 0, err
	}
	var awards []Award
	kinds := make([]Kind, len(s.rules))
	for i, r := range s.rules {
		kinds[i] = r.Kind()
		got, err := r.Evaluate(ctx, snap)
		if err != nil {
			return 0, fmt.Errorf("failed to evaluate achievement rule %s: %w", r.Kind(), err)
		}
		for _, a := range got {
			if err := a.validate(r.Kind()); err != nil {
				return 0, err
			}
		}
		awards = append(awards, got...)
	}
	n, err := s.store.Record(ctx, RecordInput{Awards: awards, Kinds: kinds, SeenBefore: snap.Today.AddDate(0, 0, 1-backfillFreshDays)})
	if err != nil {
		return 0, fmt.Errorf("failed to record achievements: %w", err)
	}
	return n, nil
}

func (s *Service) Progress(ctx context.Context) ([]Progress, error) {
	snap, err := s.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	var out []Progress
	for _, r := range s.rules {
		out = append(out, r.Progress(ctx, snap)...)
	}
	return out, nil
}

func (s *Service) List(ctx context.Context, in ListInput) ([]Achievement, error) {
	list, err := s.store.List(ctx, in)
	if err != nil {
		return nil, fmt.Errorf("failed to list achievements: %w", err)
	}
	return list, nil
}

func (s *Service) ListUnseen(ctx context.Context, kinds []Kind) ([]Achievement, error) {
	list, err := s.store.ListUnseen(ctx, kinds)
	if err != nil {
		return nil, fmt.Errorf("failed to list unseen achievements: %w", err)
	}
	return list, nil
}

func (s *Service) MarkSeen(ctx context.Context, ids []uuid.UUID) (int, error) {
	n, err := s.store.MarkSeen(ctx, ids)
	if err != nil {
		return 0, fmt.Errorf("failed to mark achievements seen: %w", err)
	}
	return n, nil
}

func (s *Service) CountByKind(ctx context.Context) (map[Kind]int, error) {
	counts, err := s.store.CountByKind(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to count achievements: %w", err)
	}
	return counts, nil
}

func (s *Service) snapshot(ctx context.Context) (Snapshot, error) {
	snap, err := s.store.LoadSnapshot(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("failed to load achievements snapshot: %w", err)
	}
	snap.Zone = clock.Location(ctx)
	snap.Today = clock.TodayAt(s.now(), snap.Zone)
	return snap, nil
}
