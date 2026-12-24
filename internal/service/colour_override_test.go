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

func TestUnitColourOverrideService_Set(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	boom := errors.New("boom")

	tests := []struct {
		name     string
		input    service.SetColourOverrideInput
		stored   *service.ColourOverride
		storeErr error
		wantErr  error
	}{
		{
			name:   "keeps matrix order",
			input:  service.SetColourOverrideInput{A: "Black", B: "Navy", Verdict: "fine"},
			stored: &service.ColourOverride{A: "Black", B: "Navy", Verdict: "fine", Default: outfitformula.LevelOK},
		},
		{
			name:   "normalises pair order",
			input:  service.SetColourOverrideInput{A: "Red", B: "Green", Verdict: "fine"},
			stored: &service.ColourOverride{A: "Green", B: "Red", Verdict: "fine", Default: outfitformula.LevelClash},
		},
		{
			name:   "same swatch allowed",
			input:  service.SetColourOverrideInput{A: "Green", B: "Green", Verdict: "clash"},
			stored: &service.ColourOverride{A: "Green", B: "Green", Verdict: "clash", Default: outfitformula.LevelOK},
		},
		{
			name:   "verdict equal to default kept",
			input:  service.SetColourOverrideInput{A: "White", B: "Navy", Verdict: "fine"},
			stored: &service.ColourOverride{A: "Navy", B: "White", Verdict: "fine", Default: outfitformula.LevelGood},
		},
		{
			name:   "one pattern allowed",
			input:  service.SetColourOverrideInput{A: "Pattern", B: "Red", Verdict: "clash"},
			stored: &service.ColourOverride{A: "Pattern", B: "Red", Verdict: "clash", Default: outfitformula.LevelOK},
		},
		{name: "unknown swatch", input: service.SetColourOverrideInput{A: "Teal", B: "Navy", Verdict: "fine"}, wantErr: service.ErrInvalidSwatchPair},
		{name: "two patterns", input: service.SetColourOverrideInput{A: "Stripes", B: "Pattern", Verdict: "fine"}, wantErr: service.ErrInvalidSwatchPair},
		{name: "bad verdict", input: service.SetColourOverrideInput{A: "Navy", B: "Black", Verdict: "meh"}, wantErr: service.ErrInvalidVerdict},
		{
			name:     "store error wrapped",
			input:    service.SetColourOverrideInput{A: "Navy", B: "Black", Verdict: "fine"},
			stored:   &service.ColourOverride{A: "Black", B: "Navy", Verdict: "fine", Default: outfitformula.LevelOK},
			storeErr: boom,
			wantErr:  boom,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockColourOverrideStore(t)
			if tt.stored != nil {
				store.EXPECT().UpsertColourOverride(mock.Anything, userID, *tt.stored).Return(tt.storeErr)
			}
			tt.input.UserID = userID

			got, err := service.NewColourOverrideService(store).Set(t.Context(), tt.input)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, *tt.stored, got)
		})
	}
}

func TestUnitColourOverrideService_Remove(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		a, b    string
		wantA   string
		wantB   string
		wantErr error
	}{
		{name: "normalises order", a: "Red", b: "Green", wantA: "Green", wantB: "Red"},
		{name: "unknown swatch", a: "Teal", b: "Red", wantErr: service.ErrInvalidSwatchPair},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockColourOverrideStore(t)
			if tt.wantErr == nil {
				store.EXPECT().DeleteColourOverride(mock.Anything, tt.wantA, tt.wantB).Return(nil)
			}

			err := service.NewColourOverrideService(store).Remove(t.Context(), tt.a, tt.b)

			require.ErrorIs(t, err, tt.wantErr)
		})
	}
}

func TestUnitColourOverrideService_List(t *testing.T) {
	t.Parallel()

	store := mocks.NewMockColourOverrideStore(t)
	store.EXPECT().ListColourOverrides(mock.Anything).Return([]service.ColourOverride{
		{A: "Green", B: "Red", Verdict: "fine"},
		{A: "Black", B: "Navy", Verdict: "clash"},
	}, nil)

	got, err := service.NewColourOverrideService(store).List(t.Context())

	require.NoError(t, err)
	assert.Equal(t, []service.ColourOverride{
		{A: "Black", B: "Navy", Verdict: "clash", Default: outfitformula.LevelOK},
		{A: "Green", B: "Red", Verdict: "fine", Default: outfitformula.LevelClash},
	}, got)
}
