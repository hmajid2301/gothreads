package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitSizeHints(t *testing.T) {
	t.Parallel()

	uk9 := service.Size{System: service.SizeUK, Value: "9"}
	uk85 := service.Size{System: service.SizeUK, Value: "8.5"}

	tests := []struct {
		name      string
		owned     []service.OwnedSize
		mine      []service.MySize
		wantTexts []string
	}{
		{
			name:      "brand and general hints",
			owned:     []service.OwnedSize{{Category: "Shoes", Brand: "Nike", Size: uk9, Count: 2}},
			wantTexts: []string{"You own 2 pairs of shoes in UK 9", "You own 2 Nike pairs of shoes in UK 9"},
		},
		{
			name:      "saved brand entry suppresses its hint",
			owned:     []service.OwnedSize{{Category: "Shoes", Brand: "Nike", Size: uk9, Count: 2}},
			mine:      []service.MySize{{Category: "Shoes", Brand: "nike", Size: uk9}},
			wantTexts: []string{"You own 2 pairs of shoes in UK 9"},
		},
		{
			name:      "fit counts",
			owned:     []service.OwnedSize{{Category: "Shoes", Brand: "Red Wing", Size: uk85, Count: 1, RunsLarge: 1}},
			mine:      []service.MySize{{Category: "Shoes", Size: uk85}},
			wantTexts: []string{"You own 1 Red Wing pair of shoes in UK 8.5 (1 runs large)"},
		},
		{
			name:      "accessory singular",
			owned:     []service.OwnedSize{{Category: "Accessories", Size: service.Size{System: service.SizeLetter, Value: "M"}, Count: 1}},
			wantTexts: []string{"You own 1 accessory in M"},
		},
		{
			name: "sorted by count then category then brand",
			owned: []service.OwnedSize{
				{Category: "Tops", Brand: "Zed", Size: service.Size{System: service.SizeLetter, Value: "M"}, Count: 1},
				{Category: "Shoes", Brand: "Acme", Size: uk9, Count: 1},
				{Category: "Shoes", Brand: "Nike", Size: uk9, Count: 3},
			},
			mine: []service.MySize{
				{Category: "Shoes", Size: uk9},
				{Category: "Tops", Size: service.Size{System: service.SizeLetter, Value: "M"}},
			},
			wantTexts: []string{"You own 3 Nike pairs of shoes in UK 9", "You own 1 Acme pair of shoes in UK 9", "You own 1 Zed top in M"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, h := range service.SizeHints(tt.owned, tt.mine) {
				got = append(got, h.Text)
			}
			assert.Equal(t, tt.wantTexts, got)
		})
	}
}

func TestUnitSizesService_Page(t *testing.T) {
	t.Parallel()

	m := service.Size{System: service.SizeLetter, Value: "M"}
	eu43 := service.Size{System: service.SizeEU, Value: "43"}
	settings := mocks.NewMockSettingsStore(t)
	settings.EXPECT().GetSettings(t.Context()).Return(service.Settings{Units: service.UnitsImperial}, nil)
	store := mocks.NewMockSizesStore(t)
	store.EXPECT().ListMeasurements(t.Context()).Return([]service.Measurement{{Kind: service.MeasureNeck, Value: 390}}, nil)
	store.EXPECT().ListMySizes(t.Context()).Return([]service.MySize{{Category: "Shoes", Size: eu43}}, nil)
	store.EXPECT().ListOwnedSizes(t.Context()).Return([]service.OwnedSize{{Category: "Tops", Size: m, Count: 3}}, nil)
	svc := service.NewSizesService(service.NewSizesServiceInput{Store: store, Settings: settings})

	page, err := svc.Page(t.Context())
	require.NoError(t, err)

	assert.Equal(t, service.UnitsImperial, page.Units)
	require.Len(t, page.Rows, 5)
	assert.Equal(t, &service.SizeSuggestion{Size: m, Count: 3, Total: 3, Confident: true}, page.Rows[0].Suggestion)
	assert.Equal(t, []service.MySize{{Category: "Shoes", Size: eu43}}, page.Other)
	assert.NotEmpty(t, page.Hints)
	assert.Equal(t, map[service.MeasurementKind]service.MeasurementEstimate{
		service.MeasureChest: {Kind: service.MeasureChest, Min: 965, Max: 1041, Basis: "from 3 tops in M"},
	}, page.Estimates)
}

func TestUnitSizesService_SaveMySize(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	t.Run("system not allowed skips the store", func(t *testing.T) {
		t.Parallel()
		svc := service.NewSizesService(service.NewSizesServiceInput{Store: mocks.NewMockSizesStore(t), Settings: mocks.NewMockSettingsStore(t)})
		_, err := svc.SaveMySize(t.Context(), userID, service.MySize{Category: "Shoes", Size: service.Size{System: service.SizeLetter, Value: "M"}})
		require.ErrorIs(t, err, service.ErrSizeSystemNotAllowed)
	})

	t.Run("trims brand", func(t *testing.T) {
		t.Parallel()
		store := mocks.NewMockSizesStore(t)
		want := service.MySize{Category: "Shoes", Brand: "Nike", Size: service.Size{System: service.SizeUK, Value: "9"}}
		store.EXPECT().UpsertMySize(t.Context(), userID, want).Return(want, nil)
		svc := service.NewSizesService(service.NewSizesServiceInput{Store: store, Settings: mocks.NewMockSettingsStore(t)})

		got, err := svc.SaveMySize(t.Context(), userID, service.MySize{Category: "Shoes", Brand: "  Nike ", Size: service.Size{System: service.SizeUK, Value: "9.0"}})
		require.NoError(t, err)
		assert.Equal(t, want, got)
	})
}

func TestUnitSizesService_SetMeasurements(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	t.Run("invalid input saves nothing and names the field", func(t *testing.T) {
		t.Parallel()
		settings := mocks.NewMockSettingsStore(t)
		settings.EXPECT().GetSettings(t.Context()).Return(service.Settings{Units: service.UnitsMetric}, nil)
		svc := service.NewSizesService(service.NewSizesServiceInput{Store: mocks.NewMockSizesStore(t), Settings: settings})

		err := svc.SetMeasurements(t.Context(), service.SetMeasurementsInput{UserID: userID, Values: map[service.MeasurementKind]string{service.MeasureHeight: "180", service.MeasureWaist: "abc"}})
		var me service.MeasurementError
		require.ErrorAs(t, err, &me)
		assert.Equal(t, service.MeasureWaist, me.Kind)
	})

	t.Run("names the first invalid field in kind order", func(t *testing.T) {
		t.Parallel()
		settings := mocks.NewMockSettingsStore(t)
		settings.EXPECT().GetSettings(t.Context()).Return(service.Settings{Units: service.UnitsMetric}, nil)
		svc := service.NewSizesService(service.NewSizesServiceInput{Store: mocks.NewMockSizesStore(t), Settings: settings})

		for range 20 {
			err := svc.SetMeasurements(t.Context(), service.SetMeasurementsInput{UserID: userID, Values: map[service.MeasurementKind]string{service.MeasureWeight: "x", service.MeasureChest: "abc", service.MeasureHips: "-1"}})
			var me service.MeasurementError
			require.ErrorAs(t, err, &me)
			assert.Equal(t, service.MeasureChest, me.Kind)
		}
	})

	t.Run("parses with current units", func(t *testing.T) {
		t.Parallel()
		settings := mocks.NewMockSettingsStore(t)
		settings.EXPECT().GetSettings(t.Context()).Return(service.Settings{Units: service.UnitsImperial}, nil)
		store := mocks.NewMockSizesStore(t)
		store.EXPECT().SetMeasurements(t.Context(), userID, map[service.MeasurementKind]int{service.MeasureHeight: 1778, service.MeasureWaist: 0}).Return(nil)
		svc := service.NewSizesService(service.NewSizesServiceInput{Store: store, Settings: settings})

		require.NoError(t, svc.SetMeasurements(t.Context(), service.SetMeasurementsInput{UserID: userID, Values: map[service.MeasurementKind]string{service.MeasureHeight: "70", service.MeasureWaist: ""}}))
	})

	t.Run("parses with the units the form was rendered in", func(t *testing.T) {
		t.Parallel()
		store := mocks.NewMockSizesStore(t)
		store.EXPECT().SetMeasurements(t.Context(), userID, map[service.MeasurementKind]int{service.MeasureChest: 1016}).Return(nil)
		svc := service.NewSizesService(service.NewSizesServiceInput{Store: store, Settings: mocks.NewMockSettingsStore(t)})

		require.NoError(t, svc.SetMeasurements(t.Context(), service.SetMeasurementsInput{UserID: userID, Units: service.UnitsImperial, Values: map[service.MeasurementKind]string{service.MeasureChest: "40"}}))
	})
}
