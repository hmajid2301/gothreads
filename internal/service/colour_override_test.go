package service_test

import (
	"errors"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/colours"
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

func TestUnitColourGrid(t *testing.T) {
	t.Parallel()

	type cell struct {
		a, b       string
		level      outfitformula.Level
		def        outfitformula.Level
		overridden bool
	}

	tests := []struct {
		name      string
		overrides []service.ColourOverride
		want      []cell
	}{
		{
			name: "no overrides equals the built-in matrix",
		},
		{
			name:      "fine flips one pair both ways",
			overrides: []service.ColourOverride{{A: "Black", B: "Navy", Verdict: "fine"}},
			want: []cell{
				{a: "Black", b: "Navy", level: outfitformula.LevelGood, def: outfitformula.LevelOK, overridden: true},
				{a: "Navy", b: "Black", level: outfitformula.LevelGood, def: outfitformula.LevelOK, overridden: true},
			},
		},
		{
			name:      "clash flips one pair both ways",
			overrides: []service.ColourOverride{{A: "Light blue", B: "Red", Verdict: "clash"}},
			want: []cell{
				{a: "Light blue", b: "Red", level: outfitformula.LevelClash, def: outfitformula.LevelOK, overridden: true},
				{a: "Red", b: "Light blue", level: outfitformula.LevelClash, def: outfitformula.LevelOK, overridden: true},
			},
		},
		{
			name:      "override matching the built-in level is still marked",
			overrides: []service.ColourOverride{{A: "Beige", B: "White", Verdict: "fine"}},
			want: []cell{
				{a: "Beige", b: "White", level: outfitformula.LevelGood, def: outfitformula.LevelGood, overridden: true},
				{a: "White", b: "Beige", level: outfitformula.LevelGood, def: outfitformula.LevelGood, overridden: true},
			},
		},
		{
			name:      "same swatch override marks the diagonal",
			overrides: []service.ColourOverride{{A: "Green", B: "Green", Verdict: "clash"}},
			want: []cell{
				{a: "Green", b: "Green", level: outfitformula.LevelClash, def: outfitformula.LevelOK, overridden: true},
			},
		},
		{
			name: "pattern pairs and unknown input are ignored",
			overrides: []service.ColourOverride{
				{A: "Pattern", B: "Stripes", Verdict: "fine"},
				{A: "Teal", B: "Red", Verdict: "fine"},
				{A: "Black", B: "Navy", Verdict: "maybe"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			grid := service.ColourGrid(tt.overrides)

			require.Len(t, grid, len(colours.Swatches))
			changed := map[[2]string]cell{}
			for _, c := range tt.want {
				changed[[2]string{c.a, c.b}] = c
			}
			for i, a := range colours.Swatches {
				require.Len(t, grid[i], len(colours.Swatches))
				for j, b := range colours.Swatches {
					got := grid[i][j]
					assert.Equal(t, grid[j][i].Level, got.Level, "%s+%s symmetric", a, b)
					want, ok := changed[[2]string{a, b}]
					if !ok {
						want = cell{a: a, b: b, level: outfitformula.Harmony(a, b), def: outfitformula.Harmony(a, b)}
					}
					assert.Equal(t, service.ColourCell{A: a, B: b, Level: want.level, Default: want.def, Overridden: want.overridden}, got)
				}
			}
		})
	}
}
