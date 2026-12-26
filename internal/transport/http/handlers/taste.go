package handlers

import (
	"context"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
)

const (
	tasteSourceSurprise    = "surprise"
	tasteSourceDayEditor   = "day_editor"
	tasteSourceAlternative = "alternative"
	tasteSourceAsk         = "ask"
	tasteSourceManual      = "manual"
	tasteSourceSwap        = "swap"
)

type TasteRecorder interface {
	Record(ctx context.Context, signals ...service.TasteSignal)
}

func recordTaste(ctx context.Context, taste TasteRecorder, signals ...service.TasteSignal) {
	if taste == nil || len(signals) == 0 {
		return
	}
	taste.Record(ctx, signals...)
}

func tasteContext(day time.Time, source string) map[string]string {
	c := map[string]string{"source": source}
	if !day.IsZero() {
		c["day"] = day.Format(time.DateOnly)
	}
	return c
}

type skipSuggestionInput struct {
	Previous    *service.OutfitDay
	Replacement uuid.UUID
	Day         time.Time
	Source      string
}

func skipSuggestionSignals(in skipSuggestionInput) []service.TasteSignal {
	prev := in.Previous
	if prev == nil || prev.Status != service.OutfitDayPlanned || prev.OutfitID == uuid.Nil || prev.OutfitID == in.Replacement {
		return nil
	}
	return []service.TasteSignal{{
		Kind: service.TasteSkipSuggestion, OutfitID: prev.OutfitID, Weight: 1, Context: tasteContext(in.Day, in.Source),
	}}
}

type swapSignalsInput struct {
	Before service.OutfitDay
	After  []uuid.UUID
	Day    time.Time
}

func swapSignals(in swapSignalsInput) []service.TasteSignal {
	kept := make(map[uuid.UUID]bool, len(in.After))
	for _, id := range in.After {
		kept[id] = true
	}
	had := make(map[uuid.UUID]bool, len(in.Before.Items))
	var signals []service.TasteSignal
	swap := func(kind string, itemID uuid.UUID) {
		signals = append(signals, service.TasteSignal{
			Kind: kind, ItemID: itemID, OutfitID: in.Before.OutfitID, Weight: 1, Context: tasteContext(in.Day, tasteSourceSwap),
		})
	}
	for _, item := range in.Before.Items {
		had[item.ID] = true
		if !kept[item.ID] {
			swap(service.TasteSwapOut, item.ID)
		}
	}
	for _, id := range in.After {
		if !had[id] {
			had[id] = true
			swap(service.TasteSwapIn, id)
		}
	}
	return signals
}
