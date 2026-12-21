package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofrs/uuid/v5"
)

var (
	ErrOccasionNotFound    = errors.New("occasion not found")
	ErrOccasionExists      = errors.New("occasion already exists")
	ErrInvalidOccasionName = errors.New("invalid occasion name")
)

const maxOccasionNameLen = 32

type Occasion struct {
	ID       uuid.UUID
	Name     string
	Archived bool
}

type OccasionCount struct {
	Occasion Occasion
	Count    int
}

type OccasionStore interface {
	ListOccasions(ctx context.Context) ([]Occasion, error)
	EnsureOccasion(ctx context.Context, name string) (Occasion, error)
	RenameOccasion(ctx context.Context, id uuid.UUID, name string) (Occasion, error)
	ArchiveOccasion(ctx context.Context, id uuid.UUID) (Occasion, error)
	ListOccasionWearCounts(ctx context.Context, from time.Time) ([]OccasionCount, error)
}

type OccasionService struct {
	store OccasionStore
}

func NewOccasionService(store OccasionStore) *OccasionService {
	return &OccasionService{store: store}
}

func (s *OccasionService) List(ctx context.Context) ([]Occasion, error) {
	occasions, err := s.store.ListOccasions(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list occasions: %w", err)
	}
	return occasions, nil
}

func (s *OccasionService) Active(ctx context.Context) ([]Occasion, error) {
	occasions, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	active := make([]Occasion, 0, len(occasions))
	for _, o := range occasions {
		if !o.Archived {
			active = append(active, o)
		}
	}
	return active, nil
}

func (s *OccasionService) Ensure(ctx context.Context, name string) (Occasion, error) {
	name, err := cleanOccasionName(name)
	if err != nil {
		return Occasion{}, err
	}
	occasion, err := s.store.EnsureOccasion(ctx, name)
	if err != nil {
		return Occasion{}, fmt.Errorf("failed to ensure occasion: %w", err)
	}
	return occasion, nil
}

func (s *OccasionService) Rename(ctx context.Context, id uuid.UUID, name string) (Occasion, error) {
	name, err := cleanOccasionName(name)
	if err != nil {
		return Occasion{}, err
	}
	occasion, err := s.store.RenameOccasion(ctx, id, name)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Occasion{}, ErrOccasionNotFound
		}
		return Occasion{}, fmt.Errorf("failed to rename occasion: %w", err)
	}
	return occasion, nil
}

func (s *OccasionService) Archive(ctx context.Context, id uuid.UUID) (Occasion, error) {
	occasion, err := s.store.ArchiveOccasion(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Occasion{}, ErrOccasionNotFound
		}
		return Occasion{}, fmt.Errorf("failed to archive occasion: %w", err)
	}
	return occasion, nil
}

func (s *OccasionService) WearCounts(ctx context.Context, from time.Time) ([]OccasionCount, error) {
	counts, err := s.store.ListOccasionWearCounts(ctx, from)
	if err != nil {
		return nil, fmt.Errorf("failed to list occasion wear counts: %w", err)
	}
	return counts, nil
}

func cleanOccasionName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxOccasionNameLen {
		return "", ErrInvalidOccasionName
	}
	return name, nil
}

func TallyOccasions(events []WearEvent) []OccasionCount {
	counts := map[string]int{}
	for _, e := range events {
		for _, name := range e.Occasions {
			counts[name]++
		}
	}
	out := make([]OccasionCount, 0, len(counts))
	for name, n := range counts {
		out = append(out, OccasionCount{Occasion: Occasion{Name: name}, Count: n})
	}
	slices.SortFunc(out, func(a, b OccasionCount) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(strings.ToLower(a.Occasion.Name), strings.ToLower(b.Occasion.Name))
	})
	return out
}
