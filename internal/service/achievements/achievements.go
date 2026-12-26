package achievements

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

type Kind string

const maxRefKeyLen = 200

type Rule interface {
	Kind() Kind
	Evaluate(ctx context.Context, snap Snapshot) ([]Award, error)
	Progress(ctx context.Context, snap Snapshot) []Progress
}

// RefKeyRemapper lets a rule whose ref keys hold more than one ID rebuild them after an import assigns new IDs.
type RefKeyRemapper interface {
	RemapRefKey(key string, ids map[uuid.UUID]uuid.UUID) string
}

// EarnedOn is the real day of the event, so a backfill is truthful. uuid.Nil means no link.
type Award struct {
	Kind     Kind
	RefKey   string
	ItemID   uuid.UUID
	OutfitID uuid.UUID
	TripID   uuid.UUID
	Payload  map[string]any
	EarnedOn time.Time
}

type Progress struct {
	Kind    Kind
	ItemID  uuid.UUID
	Label   string
	Current int
	Target  int
}

type Achievement struct {
	ID        uuid.UUID
	Kind      Kind
	RefKey    string
	ItemID    uuid.UUID
	OutfitID  uuid.UUID
	TripID    uuid.UUID
	Payload   map[string]any
	EarnedOn  time.Time
	SeenAt    *time.Time
	CreatedAt time.Time
}

func (k Kind) Valid() bool {
	return k != "" && len(k) <= 50
}

func (a Award) validate(rule Kind) error {
	switch {
	case a.Kind != rule:
		return fmt.Errorf("failed to accept award: rule %s returned kind %q", rule, a.Kind)
	case len(a.RefKey) > maxRefKeyLen:
		return fmt.Errorf("failed to accept award %s: ref key longer than %d", rule, maxRefKeyLen)
	case a.EarnedOn.IsZero():
		return fmt.Errorf("failed to accept award %s:%s: earned_on is required", rule, a.RefKey)
	}
	return nil
}

func ValidRefKey(key string) bool {
	return len(key) <= maxRefKeyLen
}

// RemapRefKey swaps any old ID segment of a ref key for its new ID, deferring to the rule when it knows better.
type RemapRefKeyInput struct {
	Kind Kind
	Key  string
	IDs  map[uuid.UUID]uuid.UUID
}

func RemapRefKey(in RemapRefKeyInput) string {
	if remapper, ok := registry[in.Kind].(RefKeyRemapper); ok {
		return remapper.RemapRefKey(in.Key, in.IDs)
	}
	return remapSegments(in.Key, in.IDs)
}

func remapSegments(key string, ids map[uuid.UUID]uuid.UUID) string {
	parts := strings.Split(key, ":")
	for i, part := range parts {
		old, err := uuid.FromString(part)
		if err != nil {
			continue
		}
		if id, ok := ids[old]; ok {
			parts[i] = id.String()
		}
	}
	return strings.Join(parts, ":")
}
