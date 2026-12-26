package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitOutfitRarity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      service.RarityInput
		want    service.Rarity
		wantOK  bool
		wantLbl string
	}{
		{name: "never worn is an empty sleeve", in: service.RarityInput{Favourite: true}},
		{name: "one wear", in: service.RarityInput{WornDays: 1}, want: service.RarityCommon, wantOK: true, wantLbl: "Common"},
		{name: "two wears", in: service.RarityInput{WornDays: 2}, want: service.RarityCommon, wantOK: true, wantLbl: "Common"},
		{name: "three wears", in: service.RarityInput{WornDays: 3}, want: service.RarityRare, wantOK: true, wantLbl: "Rare"},
		{name: "six wears", in: service.RarityInput{WornDays: 6}, want: service.RaritySuperRare, wantOK: true, wantLbl: "Super Rare"},
		{name: "ten wears without a star", in: service.RarityInput{WornDays: 10}, want: service.RaritySuperRare, wantOK: true, wantLbl: "Super Rare"},
		{name: "nine wears and a star", in: service.RarityInput{WornDays: 9, Favourite: true}, want: service.RaritySuperRare, wantOK: true, wantLbl: "Super Rare"},
		{name: "ten wears and a star", in: service.RarityInput{WornDays: 10, Favourite: true}, want: service.RarityUltra, wantOK: true, wantLbl: "Ultra"},
		{name: "eleven in a season", in: service.RarityInput{WornDays: 20, BestSeasonWornDays: 11}, want: service.RaritySuperRare, wantOK: true, wantLbl: "Super Rare"},
		{name: "twelve in a season without a star", in: service.RarityInput{WornDays: 12, BestSeasonWornDays: 12}, want: service.RaritySuperRare, wantOK: true, wantLbl: "Super Rare"},
		{name: "twelve in a season and a star", in: service.RarityInput{WornDays: 12, BestSeasonWornDays: 12, Favourite: true}, want: service.RaritySecret, wantOK: true, wantLbl: "Secret ✦"},
		{name: "ultra with eleven in a season", in: service.RarityInput{WornDays: 30, BestSeasonWornDays: 11, Favourite: true}, want: service.RarityUltra, wantOK: true, wantLbl: "Ultra"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := service.OutfitRarity(tt.in)

			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
			if ok {
				assert.Equal(t, tt.wantLbl, got.Label())
			}
		})
	}
}

func TestUnitBestSeasonWornDays(t *testing.T) {
	t.Parallel()

	month := func(y int, m time.Month, days int) service.MonthWornDays {
		return service.MonthWornDays{Month: time.Date(y, m, 1, 0, 0, 0, 0, time.UTC), Days: days}
	}

	tests := []struct {
		name   string
		months []service.MonthWornDays
		want   int
	}{
		{name: "no wears", want: 0},
		{name: "one season", months: []service.MonthWornDays{month(2026, 3, 4), month(2026, 4, 5), month(2026, 5, 3)}, want: 12},
		{name: "best season wins", months: []service.MonthWornDays{month(2026, 5, 3), month(2026, 6, 7), month(2026, 7, 1)}, want: 8},
		{name: "same season in another year is separate", months: []service.MonthWornDays{month(2025, 7, 6), month(2026, 7, 6)}, want: 6},
		{name: "december joins the next winter", months: []service.MonthWornDays{month(2025, 12, 5), month(2026, 1, 4), month(2026, 2, 3)}, want: 12},
		{name: "december does not join the same year's winter", months: []service.MonthWornDays{month(2026, 1, 4), month(2026, 12, 5)}, want: 5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.BestSeasonWornDays(tt.months))
		})
	}
}
