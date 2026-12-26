package achievements

import (
	"context"
	"fmt"
)

const KindBackFromDead Kind = "back_from_dead"

const backFromDeadDays = 90

func init() { register(backFromDead{}) }

type backFromDead struct{}

func (backFromDead) Kind() Kind { return KindBackFromDead }

func (backFromDead) Evaluate(_ context.Context, snap Snapshot) ([]Award, error) {
	var awards []Award
	for itemID, dates := range snap.ItemWearDates() {
		for i := 1; i < len(dates); i++ {
			gap := int(dates[i].Sub(dates[i-1]).Hours() / 24)
			if gap < backFromDeadDays {
				continue
			}
			awards = append(awards, Award{
				Kind: KindBackFromDead, RefKey: fmt.Sprintf("%s:%s", itemID, dayKey(dates[i])), ItemID: itemID,
				Payload: map[string]any{"gap_days": gap}, EarnedOn: dates[i],
			})
		}
	}
	return awards, nil
}

func (backFromDead) Progress(context.Context, Snapshot) []Progress { return nil }
