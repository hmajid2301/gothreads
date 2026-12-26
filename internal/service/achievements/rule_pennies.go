package achievements

import "context"

const KindPennies Kind = "pennies"

const penniesPerWear = 100

func init() { register(pennies{}) }

type pennies struct{}

func (pennies) Kind() Kind { return KindPennies }

func (pennies) Evaluate(_ context.Context, snap Snapshot) ([]Award, error) {
	events := snap.itemWearEvents()
	var awards []Award
	for id, item := range snap.Items {
		need, ok := penniesWears(item)
		if !ok || item.WearCount < need {
			continue
		}
		awards = append(awards, Award{
			Kind: KindPennies, RefKey: id.String(), ItemID: id,
			Payload:  map[string]any{"price_minor": item.PriceMinor, "currency": item.Currency, "wears": need},
			EarnedOn: snap.nthWearOn(nthWearInput{Item: item, Events: events[id], N: need}),
		})
	}
	return awards, nil
}

// Progress names the active item fewest wears away from pennies per wear.
func (pennies) Progress(_ context.Context, snap Snapshot) []Progress {
	var best Progress
	for _, item := range snap.Items {
		need, ok := penniesWears(item)
		if !ok || item.ArchivedAt != nil || item.WearCount >= need {
			continue
		}
		left := need - item.WearCount
		if best.Target == 0 || left < best.Target-best.Current || (left == best.Target-best.Current && item.Name < best.Label) {
			best = Progress{Kind: KindPennies, ItemID: item.ID, Label: item.Name, Current: item.WearCount, Target: need}
		}
	}
	if best.Target == 0 {
		return nil
	}
	return []Progress{best}
}

// penniesWears is the wear count at which price/wears first drops below 100 minor units.
func penniesWears(item Item) (int, bool) {
	if item.PriceMinor < penniesPerWear {
		return 0, false
	}
	return int(item.PriceMinor/penniesPerWear) + 1, true
}
