package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/colours"
	"gothreads/internal/service/outfitformula"
)

var (
	ErrInvalidSwatchPair = errors.New("invalid swatch pair")
	ErrInvalidVerdict    = errors.New("invalid colour verdict")
)

type ColourOverride struct {
	A, B      string
	Verdict   string
	Default   outfitformula.Level
	CreatedAt time.Time
}

type ColourOverrideStore interface {
	ListColourOverrides(ctx context.Context) ([]ColourOverride, error)
	UpsertColourOverride(ctx context.Context, userID uuid.UUID, o ColourOverride) error
	DeleteColourOverride(ctx context.Context, a, b string) error
}

type SetColourOverrideInput struct {
	UserID  uuid.UUID
	A, B    string
	Verdict string
}

type ColourOverrideService struct {
	store ColourOverrideStore
}

func NewColourOverrideService(store ColourOverrideStore) *ColourOverrideService {
	return &ColourOverrideService{store: store}
}

func (s *ColourOverrideService) List(ctx context.Context) ([]ColourOverride, error) {
	overrides, err := s.store.ListColourOverrides(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list colour overrides: %w", err)
	}
	for i := range overrides {
		overrides[i].A, overrides[i].B = orderSwatches(overrides[i].A, overrides[i].B)
		overrides[i].Default = outfitformula.Harmony(overrides[i].A, overrides[i].B)
	}
	slices.SortFunc(overrides, func(x, y ColourOverride) int {
		if c := swatchPos(x.A) - swatchPos(y.A); c != 0 {
			return c
		}
		return swatchPos(x.B) - swatchPos(y.B)
	})
	return overrides, nil
}

func (s *ColourOverrideService) Set(ctx context.Context, input SetColourOverrideInput) (ColourOverride, error) {
	a, b, err := checkSwatchPair(input.A, input.B)
	if err != nil {
		return ColourOverride{}, err
	}
	if input.Verdict != outfitformula.VerdictClash && input.Verdict != outfitformula.VerdictFine {
		return ColourOverride{}, ErrInvalidVerdict
	}
	o := ColourOverride{A: a, B: b, Verdict: input.Verdict, Default: outfitformula.Harmony(a, b)}
	if err := s.store.UpsertColourOverride(ctx, input.UserID, o); err != nil {
		return ColourOverride{}, fmt.Errorf("failed to save colour override: %w", err)
	}
	return o, nil
}

func (s *ColourOverrideService) Remove(ctx context.Context, a, b string) error {
	a, b, err := checkSwatchPair(a, b)
	if err != nil {
		return err
	}
	if err := s.store.DeleteColourOverride(ctx, a, b); err != nil {
		return fmt.Errorf("failed to remove colour override: %w", err)
	}
	return nil
}

func FormulaOverrides(overrides []ColourOverride) []outfitformula.Override {
	out := make([]outfitformula.Override, len(overrides))
	for i, o := range overrides {
		out[i] = outfitformula.Override{A: o.A, B: o.B, Verdict: o.Verdict}
	}
	return out
}

type ColourCell struct {
	A, B       string
	Level      outfitformula.Level
	Default    outfitformula.Level
	Overridden bool
}

func ColourGrid(overrides []ColourOverride) [][]ColourCell {
	grid := make([][]ColourCell, len(colours.Swatches))
	for i, a := range colours.Swatches {
		grid[i] = make([]ColourCell, len(colours.Swatches))
		for j, b := range colours.Swatches {
			l := outfitformula.Harmony(a, b)
			grid[i][j] = ColourCell{A: a, B: b, Level: l, Default: l}
		}
	}
	for _, o := range overrides {
		i, j := swatchPos(o.A), swatchPos(o.B)
		if i < 0 || j < 0 || (outfitformula.IsPattern(o.A) && outfitformula.IsPattern(o.B)) {
			continue
		}
		var l outfitformula.Level
		switch o.Verdict {
		case outfitformula.VerdictFine:
			l = outfitformula.LevelGood
		case outfitformula.VerdictClash:
			l = outfitformula.LevelClash
		default:
			continue
		}
		for _, c := range []*ColourCell{&grid[i][j], &grid[j][i]} {
			c.Level, c.Overridden = l, true
		}
	}
	return grid
}

func checkSwatchPair(a, b string) (string, string, error) {
	if !colours.Valid(a) {
		return "", "", fmt.Errorf("%w: unknown swatch %q", ErrInvalidSwatchPair, a)
	}
	if !colours.Valid(b) {
		return "", "", fmt.Errorf("%w: unknown swatch %q", ErrInvalidSwatchPair, b)
	}
	if outfitformula.IsPattern(a) && outfitformula.IsPattern(b) {
		return "", "", fmt.Errorf("%w: two patterns are handled by the pattern rule", ErrInvalidSwatchPair)
	}
	a, b = orderSwatches(a, b)
	return a, b, nil
}

func orderSwatches(a, b string) (string, string) {
	if swatchPos(b) < swatchPos(a) {
		return b, a
	}
	return a, b
}

func swatchPos(s string) int {
	return slices.Index(colours.Swatches, s)
}
