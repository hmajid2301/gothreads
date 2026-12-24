package service

import (
	"context"
	"fmt"

	"gothreads/internal/service/colours"
	"gothreads/internal/service/outfitformula"
)

func FormulaPieces(items []Item, minFit FitLevel) []outfitformula.Piece {
	out := make([]outfitformula.Piece, 0, len(items))
	for _, item := range items {
		if item.Archived || item.IsDraft || ItemBelowMinFit(item, minFit) {
			continue
		}
		slot, ok := formulaSlot(item)
		if !ok {
			continue
		}
		out = append(out, formulaPiece(item, slot))
	}
	return out
}

func formulaPiece(item Item, slot outfitformula.Slot) outfitformula.Piece {
	swatch := item.ColorSwatch
	if swatch == "" {
		swatch = colours.Match(item.Color)
	}
	return outfitformula.Piece{ID: item.ID, Slot: slot, Swatch: swatch, Formality: item.Formality, Seasons: item.Seasons}
}

func formulaSlot(item Item) (outfitformula.Slot, bool) {
	switch {
	case IsSuit(item):
		return outfitformula.SlotBottom, true
	case item.Category == "Tops":
		return outfitformula.SlotTop, true
	case item.Category == "Bottoms":
		return outfitformula.SlotBottom, true
	case item.Category == "Dresses":
		return outfitformula.SlotDress, true
	case item.Category == "Shoes":
		return outfitformula.SlotShoes, true
	case item.Category == "Outerwear":
		return outfitformula.SlotLayer, true
	}
	return 0, false
}

var previewRanks = map[outfitformula.Slot]int{
	outfitformula.SlotLayer:  0,
	outfitformula.SlotTop:    1,
	outfitformula.SlotDress:  2,
	outfitformula.SlotBottom: 3,
	outfitformula.SlotShoes:  4,
}

func PreviewSlot(item Item) (rank int, core bool) {
	slot, ok := formulaSlot(item)
	if !ok {
		return 0, false
	}
	return previewRanks[slot], true
}

type OutfitFormulaService struct {
	settings  SettingsStore
	overrides ColourOverrideStore
}

func NewOutfitFormulaService(settings SettingsStore, overrides ColourOverrideStore) *OutfitFormulaService {
	return &OutfitFormulaService{settings: settings, overrides: overrides}
}

func (s *OutfitFormulaService) Count(ctx context.Context, items []Item) (outfitformula.Result, error) {
	in, err := s.Prepare(ctx, items)
	if err != nil {
		return outfitformula.Result{}, err
	}
	return outfitformula.Count(in), nil
}

func (s *OutfitFormulaService) NewCores(ctx context.Context, items []Item, candidate outfitformula.Piece) (int, error) {
	in, err := s.Prepare(ctx, items)
	if err != nil {
		return 0, err
	}
	return outfitformula.NewCores(in, candidate), nil
}

func (s *OutfitFormulaService) Prepare(ctx context.Context, items []Item) (outfitformula.Input, error) {
	settings, err := s.settings.GetSettings(ctx)
	if err != nil {
		return outfitformula.Input{}, fmt.Errorf("failed to get settings: %w", err)
	}
	overrides, err := s.overrides.ListColourOverrides(ctx)
	if err != nil {
		return outfitformula.Input{}, fmt.Errorf("failed to list colour overrides: %w", err)
	}
	return outfitformula.Input{Pieces: FormulaPieces(items, settings.MinFit), Overrides: FormulaOverrides(overrides)}, nil
}
