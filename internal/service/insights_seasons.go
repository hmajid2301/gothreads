package service

import (
	"cmp"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

const seasonTopN = 3

var insightSeasons = []string{SeasonWinter, SeasonSpring, SeasonSummer, SeasonAutumn}

type SeasonFavourites struct {
	Season  string
	Current bool
	Days    int
	Items   []ItemCount
	Outfit  *OutfitCount
}

func seasonOf(t time.Time) string {
	return CurrentSeason(t, 0)
}

func seasonFavourites(today time.Time, wears []ItemWear, outfitWears []OutfitWear, byID map[uuid.UUID]Item, outfits []Outfit) ([]SeasonFavourites, []Item) {
	itemsBySeason := map[string][]ItemWear{}
	for _, w := range wears {
		itemsBySeason[seasonOf(w.WornOn)] = append(itemsBySeason[seasonOf(w.WornOn)], w)
	}
	outfitsBySeason := map[string][]OutfitWear{}
	for _, w := range outfitWears {
		outfitsBySeason[seasonOf(w.WornOn)] = append(outfitsBySeason[seasonOf(w.WornOn)], w)
	}

	current := seasonOf(today)
	seasonsWorn := map[uuid.UUID]int{}
	everySeason := true
	out := make([]SeasonFavourites, 0, len(insightSeasons))
	for _, s := range insightSeasons {
		ranked := rankItems(itemsBySeason[s], byID)
		for _, r := range ranked {
			seasonsWorn[r.Item.ID]++
		}
		fav := SeasonFavourites{
			Season:  s,
			Current: s == current,
			Days:    len(dressedDays(itemsBySeason[s], outfitsBySeason[s])),
			Items:   ranked[:min(len(ranked), seasonTopN)],
		}
		if top := rankOutfits(outfitsBySeason[s], outfits); len(top) > 0 {
			fav.Outfit = &top[0]
		}
		if fav.Days == 0 {
			everySeason = false
		}
		out = append(out, fav)
	}

	if !everySeason {
		return out, nil
	}
	totals := map[uuid.UUID]int{}
	for _, w := range wears {
		totals[w.ItemID]++
	}
	var core []Item
	for id, n := range seasonsWorn {
		if n == len(insightSeasons) {
			core = append(core, byID[id])
		}
	}
	slices.SortFunc(core, func(a, b Item) int {
		return cmp.Or(cmp.Compare(totals[b.ID], totals[a.ID]), cmp.Compare(a.Name, b.Name))
	})
	return out, core[:min(len(core), seasonTopN)]
}
