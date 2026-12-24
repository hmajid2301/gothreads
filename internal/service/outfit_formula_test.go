package service_test

import (
	"errors"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/service/outfitformula"
)

func TestUnitFormulaPieces(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	tests := []struct {
		name   string
		item   service.Item
		minFit service.FitLevel
		want   []outfitformula.Piece
	}{
		{name: "top", item: service.Item{ID: id, Category: "Tops", ColorSwatch: "Navy"}, want: []outfitformula.Piece{{ID: id, Slot: outfitformula.SlotTop, Swatch: "Navy"}}},
		{name: "bottom", item: service.Item{ID: id, Category: "Bottoms"}, want: []outfitformula.Piece{{ID: id, Slot: outfitformula.SlotBottom}}},
		{name: "suit is a bottom", item: service.Item{ID: id, Category: "Outerwear", OuterwearType: "Suit"}, want: []outfitformula.Piece{{ID: id, Slot: outfitformula.SlotBottom}}},
		{name: "other outerwear is a layer", item: service.Item{ID: id, Category: "Outerwear", OuterwearType: "Coat"}, want: []outfitformula.Piece{{ID: id, Slot: outfitformula.SlotLayer}}},
		{name: "dress", item: service.Item{ID: id, Category: "Dresses"}, want: []outfitformula.Piece{{ID: id, Slot: outfitformula.SlotDress}}},
		{name: "shoes", item: service.Item{ID: id, Category: "Shoes"}, want: []outfitformula.Piece{{ID: id, Slot: outfitformula.SlotShoes}}},
		{name: "accessories ignored", item: service.Item{ID: id, Category: "Accessories"}, want: []outfitformula.Piece{}},
		{name: "archived dropped", item: service.Item{ID: id, Category: "Tops", Archived: true}, want: []outfitformula.Piece{}},
		{name: "draft dropped", item: service.Item{ID: id, Category: "Tops", IsDraft: true}, want: []outfitformula.Piece{}},
		{
			name:   "below min fit dropped",
			item:   service.Item{ID: id, Category: "Tops", Fit: service.ItemFit{Level: service.FitBadly}},
			minFit: service.FitWearable,
			want:   []outfitformula.Piece{},
		},
		{name: "in wash kept", item: service.Item{ID: id, Category: "Tops", InWash: true}, want: []outfitformula.Piece{{ID: id, Slot: outfitformula.SlotTop}}},
		{name: "at repair kept", item: service.Item{ID: id, Category: "Tops", AtRepair: true}, want: []outfitformula.Piece{{ID: id, Slot: outfitformula.SlotTop}}},
		{name: "swatch falls back to colour text", item: service.Item{ID: id, Category: "Tops", Color: "Olive"}, want: []outfitformula.Piece{{ID: id, Slot: outfitformula.SlotTop, Swatch: "Green"}}},
		{name: "unknown colour is neutral", item: service.Item{ID: id, Category: "Tops", Color: "Mystery"}, want: []outfitformula.Piece{{ID: id, Slot: outfitformula.SlotTop}}},
		{
			name: "formality and seasons copied",
			item: service.Item{ID: id, Category: "Shoes", Formality: "smart", Seasons: []string{"winter"}},
			want: []outfitformula.Piece{{ID: id, Slot: outfitformula.SlotShoes, Formality: "smart", Seasons: []string{"winter"}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.FormulaPieces([]service.Item{tt.item}, tt.minFit))
		})
	}
}

func TestUnitPreviewSlot(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		item     service.Item
		wantRank int
		wantCore bool
	}{
		{name: "layer first", item: service.Item{Category: "Outerwear", OuterwearType: "Coat"}, wantRank: 0, wantCore: true},
		{name: "top", item: service.Item{Category: "Tops"}, wantRank: 1, wantCore: true},
		{name: "dress", item: service.Item{Category: "Dresses"}, wantRank: 2, wantCore: true},
		{name: "bottom", item: service.Item{Category: "Bottoms"}, wantRank: 3, wantCore: true},
		{name: "suit is a bottom", item: service.Item{Category: "Outerwear", OuterwearType: "Suit"}, wantRank: 3, wantCore: true},
		{name: "shoes last", item: service.Item{Category: "Shoes"}, wantRank: 4, wantCore: true},
		{name: "accessory is not core", item: service.Item{Category: "Accessories"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rank, core := service.PreviewSlot(tt.item)

			assert.Equal(t, tt.wantRank, rank)
			assert.Equal(t, tt.wantCore, core)
		})
	}
}

func TestUnitOutfitFormulaService(t *testing.T) {
	t.Parallel()

	items := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Category: "Tops", ColorSwatch: "Red", Fit: service.ItemFit{Level: service.FitWell}},
		{ID: uuid.Must(uuid.NewV7()), Category: "Tops", ColorSwatch: "Navy", Fit: service.ItemFit{Level: service.FitBadly}},
		{ID: uuid.Must(uuid.NewV7()), Category: "Bottoms", ColorSwatch: "Pink"},
		{ID: uuid.Must(uuid.NewV7()), Category: "Shoes"},
	}
	boom := errors.New("boom")

	tests := []struct {
		name         string
		overrides    []service.ColourOverride
		settingsErr  error
		overridesErr error
		want         outfitformula.Result
		wantNew      int
		wantErr      error
	}{
		{
			name: "matrix clash and min fit applied",
			want: outfitformula.Result{Rejected: outfitformula.Rejections{Colour: 1}},
		},
		{
			name:      "override applied",
			overrides: []service.ColourOverride{{A: "Pink", B: "Red", Verdict: "fine"}},
			want:      outfitformula.Result{Valid: 1, Good: 1},
			wantNew:   1,
		},
		{name: "settings error", settingsErr: boom, wantErr: boom},
		{name: "overrides error", overridesErr: boom, wantErr: boom},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			settings := mocks.NewMockSettingsStore(t)
			overrides := mocks.NewMockColourOverrideStore(t)
			settings.EXPECT().GetSettings(mock.Anything).Return(service.Settings{MinFit: service.FitWearable}, tt.settingsErr).Times(2)
			if tt.settingsErr == nil {
				overrides.EXPECT().ListColourOverrides(mock.Anything).Return(tt.overrides, tt.overridesErr).Times(2)
			}
			svc := service.NewOutfitFormulaService(settings, overrides)

			got, err := svc.Count(t.Context(), items)
			n, newErr := svc.NewCores(t.Context(), items, outfitformula.Piece{ID: items[0].ID, Slot: outfitformula.SlotTop, Swatch: "Red"})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				require.ErrorIs(t, newErr, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.NoError(t, newErr)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantNew, n)
		})
	}
}
