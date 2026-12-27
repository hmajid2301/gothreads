package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *TasteStore) GetTasteProfile(ctx context.Context) (service.TasteProfile, error) {
	row, err := db.New(s.pool).GetTasteProfile(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return service.TasteProfile{}, nil
	}
	if err != nil {
		return service.TasteProfile{}, fmt.Errorf("failed to get taste profile: %w", err)
	}
	return tasteProfile(row)
}

func (s *TasteStore) GetTastePrompt(ctx context.Context) (service.TastePrompt, error) {
	row, err := db.New(s.pool).GetTastePrompt(ctx)
	if err != nil {
		return service.TastePrompt{}, fmt.Errorf("failed to get taste prompt: %w", err)
	}
	return service.TastePrompt{Summary: row.Summary, Enabled: row.Enabled}, nil
}

func (s *TasteStore) GetTasteSignalStats(ctx context.Context) (service.TasteSignalStats, error) {
	row, err := db.New(s.pool).GetTasteSignalStats(ctx)
	if err != nil {
		return service.TasteSignalStats{}, fmt.Errorf("failed to get taste signal stats: %w", err)
	}
	return service.TasteSignalStats{Count: int(row.SignalCount), LatestAt: timePtr(row.LatestAt)}, nil
}

func (s *TasteStore) ListTasteSignalData(ctx context.Context) (service.TasteSignalData, error) {
	var data service.TasteSignalData
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		q := db.New(tx)
		signals, err := q.ListTasteSignalRows(ctx)
		if err != nil {
			return fmt.Errorf("failed to list taste signals: %w", err)
		}
		items, err := q.ListTasteSignalItems(ctx)
		if err != nil {
			return fmt.Errorf("failed to list taste signal items: %w", err)
		}
		outfits, err := q.ListTasteSignalOutfits(ctx)
		if err != nil {
			return fmt.Errorf("failed to list taste signal outfits: %w", err)
		}
		data = tasteSignalData(signals, items, outfits)
		return nil
	})
	if err != nil {
		return service.TasteSignalData{}, err
	}
	return data, nil
}

func (s *TasteStore) SaveGeneratedTasteProfile(ctx context.Context, in service.SaveGeneratedTasteInput) (service.TasteProfile, error) {
	facts, err := json.Marshal(in.Facts)
	if err != nil {
		return service.TasteProfile{}, fmt.Errorf("failed to encode taste facts: %w", err)
	}
	row, err := db.New(s.pool).SaveGeneratedTasteProfile(ctx, db.SaveGeneratedTasteProfileParams{
		Summary: in.Summary, Facts: facts, SignalCount: int32(in.SignalCount), //nolint:gosec // signals are pruned after a year
		LatestAt: pgtype.Timestamptz{Time: in.LatestAt, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return service.TasteProfile{}, fmt.Errorf("failed to save generated taste profile: %w", service.ErrTasteSignalsForgotten)
	}
	if err != nil {
		return service.TasteProfile{}, fmt.Errorf("failed to save generated taste profile: %w", err)
	}
	return tasteProfile(row)
}

func (s *TasteStore) SaveTasteSummary(ctx context.Context, summary string) (service.TasteProfile, error) {
	row, err := db.New(s.pool).SaveTasteSummary(ctx, summary)
	if err != nil {
		return service.TasteProfile{}, fmt.Errorf("failed to save taste summary: %w", err)
	}
	return tasteProfile(row)
}

func (s *TasteStore) AcceptPendingTasteSummary(ctx context.Context) (bool, error) {
	n, err := db.New(s.pool).AcceptPendingTasteSummary(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to accept pending taste summary: %w", err)
	}
	return n > 0, nil
}

func (s *TasteStore) DismissPendingTasteSummary(ctx context.Context) (bool, error) {
	n, err := db.New(s.pool).DismissPendingTasteSummary(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to dismiss pending taste summary: %w", err)
	}
	return n > 0, nil
}

func (s *TasteStore) ForgetTaste(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.DeleteTasteSignals(ctx); err != nil {
			return fmt.Errorf("failed to delete taste signals: %w", err)
		}
		if err := q.DeleteTasteProfile(ctx); err != nil {
			return fmt.Errorf("failed to delete taste profile: %w", err)
		}
		if err := q.DismissTasteRefreshJobs(ctx, service.TasteProfileRefreshJobKind); err != nil {
			return fmt.Errorf("failed to dismiss taste refresh jobs: %w", err)
		}
		return nil
	})
}

func tasteProfile(row db.TasteProfile) (service.TasteProfile, error) {
	var facts service.TasteFacts
	if err := json.Unmarshal(row.Facts, &facts); err != nil {
		return service.TasteProfile{}, fmt.Errorf("failed to decode taste facts: %w", err)
	}
	return service.TasteProfile{
		Summary:        row.Summary,
		PendingSummary: ptrToString(row.PendingSummary),
		Facts:          facts,
		SignalCount:    int(row.SignalCount),
		GeneratedAt:    timePtr(row.GeneratedAt),
		EditedAt:       timePtr(row.EditedAt),
	}, nil
}

func tasteSignalData(signals []db.ListTasteSignalRowsRow, items []db.ListTasteSignalItemsRow, outfits []db.ListTasteSignalOutfitsRow) service.TasteSignalData {
	data := service.TasteSignalData{
		Signals: make([]service.TasteSignalRow, len(signals)),
		Items:   make(map[uuid.UUID]service.TasteItem, len(items)),
		Outfits: make(map[uuid.UUID]service.TasteOutfit, len(outfits)),
	}
	for i, s := range signals {
		data.Signals[i] = service.TasteSignalRow{
			Kind: s.Kind, ItemID: s.ItemID.UUID, OutfitID: s.OutfitID.UUID, Weight: int(s.Weight), CreatedAt: s.CreatedAt.Time,
		}
	}
	for _, it := range items {
		data.Items[it.ID] = service.TasteItem{ID: it.ID, Name: it.Name, Colour: it.Colour, Formality: it.Formality}
	}
	for _, o := range outfits {
		data.Outfits[o.ID] = service.TasteOutfit{ID: o.ID, Name: o.Name, ItemIDs: o.ItemIds}
	}
	return data
}
