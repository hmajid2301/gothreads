package achievements

import (
	"context"
	"strings"
)

const (
	KindHalfCentury Kind = "half_century"
	KindCenturion   Kind = "centurion"
)

func init() {
	register(wearMilestone{kind: KindHalfCentury, target: 50}, wearMilestone{kind: KindCenturion, target: 100})
}

type wearMilestone struct {
	kind   Kind
	target int
}

func (r wearMilestone) Kind() Kind { return r.kind }

func (r wearMilestone) Evaluate(_ context.Context, snap Snapshot) ([]Award, error) {
	events := snap.itemWearEvents()
	var awards []Award
	for id, item := range snap.Items {
		if item.WearCount < r.target {
			continue
		}
		awards = append(awards, Award{
			Kind: r.kind, RefKey: id.String(), ItemID: id,
			Payload:  map[string]any{"wears": r.target},
			EarnedOn: snap.nthWearOn(nthWearInput{Item: item, Events: events[id], N: r.target}),
		})
	}
	return awards, nil
}

// Progress names the active item closest to the milestone.
func (r wearMilestone) Progress(_ context.Context, snap Snapshot) []Progress {
	var best *Item
	for _, item := range snap.Items {
		if item.ArchivedAt != nil || item.WearCount == 0 || item.WearCount >= r.target {
			continue
		}
		if best == nil || item.WearCount > best.WearCount || (item.WearCount == best.WearCount && strings.ToLower(item.Name) < strings.ToLower(best.Name)) {
			best = &item
		}
	}
	if best == nil {
		return nil
	}
	return []Progress{{Kind: r.kind, ItemID: best.ID, Label: best.Name, Current: best.WearCount, Target: r.target}}
}
