package achievements

import "context"

const KindFirstWear Kind = "first_wear"

func init() { register(firstWear{}) }

type firstWear struct{}

func (firstWear) Kind() Kind { return KindFirstWear }

func (firstWear) Evaluate(_ context.Context, snap Snapshot) ([]Award, error) {
	var awards []Award
	for itemID, dates := range snap.ItemWearDates() {
		awards = append(awards, Award{Kind: KindFirstWear, RefKey: itemID.String(), ItemID: itemID, EarnedOn: dates[0]})
	}
	return awards, nil
}

func (firstWear) Progress(context.Context, Snapshot) []Progress { return nil }
