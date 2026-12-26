package service

import (
	"time"
)

type Rarity int

const (
	RarityCommon Rarity = iota + 1
	RarityRare
	RaritySuperRare
	RarityUltra
	RaritySecret
)

const (
	rarityRareDays      = 3
	raritySuperRareDays = 6
	rarityUltraDays     = 10
	raritySecretDays    = 12
)

func (r Rarity) Label() string {
	switch r {
	case RarityRare:
		return "Rare"
	case RaritySuperRare:
		return "Super Rare"
	case RarityUltra:
		return "Ultra"
	case RaritySecret:
		return "Secret ✦"
	default:
		return "Common"
	}
}

type RarityInput struct {
	WornDays           int
	Favourite          bool
	BestSeasonWornDays int
}

func OutfitRarity(in RarityInput) (Rarity, bool) {
	switch {
	case in.WornDays < 1:
		return 0, false
	case in.WornDays >= rarityUltraDays && in.Favourite && in.BestSeasonWornDays >= raritySecretDays:
		return RaritySecret, true
	case in.WornDays >= rarityUltraDays && in.Favourite:
		return RarityUltra, true
	case in.WornDays >= raritySuperRareDays:
		return RaritySuperRare, true
	case in.WornDays >= rarityRareDays:
		return RarityRare, true
	default:
		return RarityCommon, true
	}
}

type MonthWornDays struct {
	Month time.Time
	Days  int
}

func BestSeasonWornDays(months []MonthWornDays) int {
	type seasonYear struct {
		season string
		year   int
	}
	totals := map[seasonYear]int{}
	best := 0
	for _, m := range months {
		key := seasonYear{season: CurrentSeason(m.Month, 0), year: m.Month.Year()}
		// December opens the winter that runs into the next year.
		if m.Month.Month() == time.December {
			key.year++
		}
		totals[key] += m.Days
		best = max(best, totals[key])
	}
	return best
}
