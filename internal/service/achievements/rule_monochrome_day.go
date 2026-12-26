package achievements

import (
	"context"
	"slices"
)

const KindMonochromeDay Kind = "monochrome_day"

const monochromeItems = 3

var notAColour = []string{"", "Pattern", "Stripes"}

func init() { register(monochromeDay{}) }

type monochromeDay struct{}

func (monochromeDay) Kind() Kind { return KindMonochromeDay }

func (monochromeDay) Evaluate(_ context.Context, snap Snapshot) ([]Award, error) {
	var awards []Award
	for _, e := range snap.Entries {
		counts := make(map[string]int)
		for _, id := range e.ItemIDs {
			if item, ok := snap.Items[id]; ok && !slices.Contains(notAColour, item.ColorSwatch) {
				counts[item.ColorSwatch]++
			}
		}
		swatch, n := topSwatch(counts)
		if n < monochromeItems {
			continue
		}
		awards = append(awards, Award{
			Kind: KindMonochromeDay, RefKey: e.ID.String(), OutfitID: e.OutfitID,
			Payload: map[string]any{"swatch": swatch, "items": n}, EarnedOn: e.WornOn,
		})
	}
	return awards, nil
}

func (monochromeDay) Progress(context.Context, Snapshot) []Progress { return nil }

func topSwatch(counts map[string]int) (string, int) {
	var swatch string
	var n int
	for s, c := range counts {
		if c > n || (c == n && s < swatch) {
			swatch, n = s, c
		}
	}
	return swatch, n
}
