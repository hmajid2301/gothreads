package achievements

import (
	"context"

	"gothreads/internal/clock"
)

const KindSold Kind = "sold"

func init() { register(sold{}) }

type sold struct{}

func (sold) Kind() Kind { return KindSold }

func (sold) Evaluate(_ context.Context, snap Snapshot) ([]Award, error) {
	var awards []Award
	for id, item := range snap.Items {
		if item.ArchiveDestination != "sold" || item.ArchiveAmountMinor == nil || item.ArchivedAt == nil {
			continue
		}
		earnedOn := clock.TodayAt(*item.ArchivedAt, snap.zone())
		if item.LeftOn != nil {
			earnedOn = *item.LeftOn
		}
		awards = append(awards, Award{
			Kind: KindSold, RefKey: id.String(), ItemID: id,
			Payload:  map[string]any{"amount_minor": *item.ArchiveAmountMinor, "currency": item.ArchiveCurrency},
			EarnedOn: earnedOn,
		})
	}
	return awards, nil
}

func (sold) Progress(context.Context, Snapshot) []Progress { return nil }
