package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gothreads/internal/clock"
)

const (
	InsightCleared   = "cleared"
	InsightDismissed = "dismissed"
	InsightSnoozed   = "snoozed"

	insightKeyMaxLen = 200
	insightSnoozeFor = 7
)

var InsightRules = []string{RuleColdSnap, RuleStuckWash, RuleRepairDue, RuleHighCPW, RuleNeverWorn, RuleSpendSpike}

var (
	ErrInvalidInsightKey   = errors.New("invalid insight key")
	ErrInvalidInsightState = errors.New("invalid insight state")
)

type InsightState struct {
	Key         string
	Rule        string
	State       string
	Action      string
	SnoozeUntil *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type InsightStateStore interface {
	ListInsightStates(ctx context.Context, today time.Time) ([]InsightState, error)
	UpsertInsightState(ctx context.Context, s InsightState) (InsightState, error)
	DeleteInsightState(ctx context.Context, key string) error
	ListInsightStatesSince(ctx context.Context, since time.Time) ([]InsightState, error)
}

type SetInsightStateInput struct {
	Key    string
	State  string
	Action string
}

type InsightStateService struct {
	store InsightStateStore
	now   func() time.Time
}

func NewInsightStateService(store InsightStateStore) *InsightStateService {
	return &InsightStateService{store: store, now: time.Now}
}

func (s *InsightStateService) WithNow(now func() time.Time) *InsightStateService {
	s.now = now
	return s
}

func InsightRule(key string) (string, error) {
	rule, subject, ok := strings.Cut(key, ":")
	if !ok || subject == "" || len(key) > insightKeyMaxLen || !slices.Contains(InsightRules, rule) {
		return "", fmt.Errorf("%w: %q", ErrInvalidInsightKey, key)
	}
	return rule, nil
}

func ValidInsightState(state string) bool {
	return state == InsightCleared || state == InsightDismissed || state == InsightSnoozed
}

func (s *InsightStateService) Set(ctx context.Context, in SetInsightStateInput) (InsightState, error) {
	rule, err := InsightRule(in.Key)
	if err != nil {
		return InsightState{}, err
	}
	if !ValidInsightState(in.State) {
		return InsightState{}, fmt.Errorf("%w: %q", ErrInvalidInsightState, in.State)
	}
	state := InsightState{Key: in.Key, Rule: rule, State: in.State, Action: in.Action}
	if in.State == InsightSnoozed {
		until := clock.TodayAt(s.now(), clock.Location(ctx)).AddDate(0, 0, insightSnoozeFor)
		state.SnoozeUntil = &until
	}
	saved, err := s.store.UpsertInsightState(ctx, state)
	if err != nil {
		return InsightState{}, fmt.Errorf("failed to save insight state: %w", err)
	}
	return saved, nil
}

func (s *InsightStateService) Undo(ctx context.Context, key string) error {
	if _, err := InsightRule(key); err != nil {
		return err
	}
	if err := s.store.DeleteInsightState(ctx, key); err != nil {
		return fmt.Errorf("failed to undo insight state: %w", err)
	}
	return nil
}

func (s *InsightStateService) Suppressed(ctx context.Context, today time.Time) (map[string]bool, error) {
	states, err := s.store.ListInsightStates(ctx, today)
	if err != nil {
		return nil, fmt.Errorf("failed to list insight states: %w", err)
	}
	keys := make(map[string]bool, len(states))
	for _, st := range states {
		keys[st.Key] = true
	}
	return keys, nil
}

// ClearedSince takes from as a calendar day (midnight UTC, as clock.Today returns) and starts at midnight in the user's zone.
func (s *InsightStateService) ClearedSince(ctx context.Context, from time.Time) ([]InsightState, error) {
	y, m, d := from.Date()
	states, err := s.store.ListInsightStatesSince(ctx, time.Date(y, m, d, 0, 0, 0, 0, clock.Location(ctx)))
	if err != nil {
		return nil, fmt.Errorf("failed to list cleared insights: %w", err)
	}
	cleared := make([]InsightState, 0, len(states))
	for _, st := range states {
		if st.State == InsightCleared {
			cleared = append(cleared, st)
		}
	}
	return cleared, nil
}
