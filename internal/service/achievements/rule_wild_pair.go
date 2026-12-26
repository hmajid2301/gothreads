package achievements

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/gofrs/uuid/v5"
)

const KindWildPair Kind = "wild_pair"

const wildPairPrior = 20

func init() { register(wildPair{}) }

type wildPair struct{}

func (wildPair) Kind() Kind { return KindWildPair }

// Evaluate awards a pair the first time two veterans (each with 20+ earlier wears) are worn on the same day.
func (wildPair) Evaluate(_ context.Context, snap Snapshot) ([]Award, error) {
	prior := make(map[uuid.UUID]int)
	paired := make(map[[2]uuid.UUID]bool)
	var awards []Award
	for i := 0; i < len(snap.Wears); {
		day := snap.Wears[i].WornOn
		var worn []uuid.UUID
		for ; i < len(snap.Wears) && snap.Wears[i].WornOn.Equal(day); i++ {
			if _, ok := snap.Items[snap.Wears[i].ItemID]; ok && !slices.Contains(worn, snap.Wears[i].ItemID) {
				worn = append(worn, snap.Wears[i].ItemID)
			}
		}
		slices.SortFunc(worn, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		for x := 0; x < len(worn); x++ {
			for y := x + 1; y < len(worn); y++ {
				pair := [2]uuid.UUID{worn[x], worn[y]}
				if paired[pair] {
					continue
				}
				paired[pair] = true
				if prior[pair[0]] < wildPairPrior || prior[pair[1]] < wildPairPrior {
					continue
				}
				awards = append(awards, Award{
					Kind: KindWildPair, RefKey: pairKey(pair[0], pair[1]),
					Payload:  map[string]any{"prior_wears": []int{prior[pair[0]], prior[pair[1]]}},
					EarnedOn: day,
				})
			}
		}
		for _, id := range worn {
			prior[id]++
		}
	}
	return awards, nil
}

func (wildPair) Progress(context.Context, Snapshot) []Progress { return nil }

func (wildPair) RemapRefKey(key string, ids map[uuid.UUID]uuid.UUID) string {
	a, b, ok := strings.Cut(remapSegments(key, ids), ":")
	if !ok {
		return key
	}
	if b < a {
		a, b = b, a
	}
	return fmt.Sprintf("%s:%s", a, b)
}

func pairKey(a, b uuid.UUID) string {
	return fmt.Sprintf("%s:%s", a, b)
}
