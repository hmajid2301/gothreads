package service

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/gofrs/uuid/v5"
)

const (
	TasteSwapOut        = "swap_out"
	TasteSwapIn         = "swap_in"
	TasteSkipSuggestion = "skip_suggestion"
	TastePickSuggestion = "pick_suggestion"
	TasteRating         = "rating"
	TasteDuelWin        = "duel_win"
	TasteDuelLoss       = "duel_loss"
	TasteReroll         = "reroll"

	tasteMaxWeight = 10
)

var tasteKinds = map[string]bool{
	TasteSwapOut: true, TasteSwapIn: true, TasteSkipSuggestion: true, TastePickSuggestion: true,
	TasteRating: true, TasteDuelWin: true, TasteDuelLoss: true, TasteReroll: true,
}

type TasteSignal struct {
	Kind     string
	ItemID   uuid.UUID
	OutfitID uuid.UUID
	Weight   int
	Context  map[string]string
}

type TasteStore interface {
	InsertTasteSignals(ctx context.Context, signals []TasteSignal) error
	PruneTasteSignals(ctx context.Context) (int64, error)
}

type TasteService struct {
	store  TasteStore
	logger *slog.Logger
}

func NewTasteService(store TasteStore, logger *slog.Logger) *TasteService {
	return &TasteService{store: store, logger: logger}
}

func (s *TasteService) Record(ctx context.Context, signals ...TasteSignal) {
	valid := make([]TasteSignal, 0, len(signals))
	for _, sig := range signals {
		if !tasteKinds[sig.Kind] || sig.Weight < -tasteMaxWeight || sig.Weight > tasteMaxWeight {
			s.logger.WarnContext(ctx, "dropped invalid taste signal", slog.String("kind", sig.Kind), slog.Int("weight", sig.Weight))
			continue
		}
		valid = append(valid, sig)
	}
	if len(valid) == 0 {
		return
	}
	if err := s.store.InsertTasteSignals(context.WithoutCancel(ctx), valid); err != nil {
		s.logger.WarnContext(ctx, "failed to record taste signals", slog.Int("count", len(valid)), slog.Any("error", err))
	}
}

func (s *TasteService) Prune(ctx context.Context) (int64, error) {
	n, err := s.store.PruneTasteSignals(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to prune taste signals: %w", err)
	}
	return n, nil
}
