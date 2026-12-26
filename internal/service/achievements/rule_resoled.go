package achievements

import "context"

const KindResoled Kind = "resoled"

func init() { register(resoled{}) }

type resoled struct{}

func (resoled) Kind() Kind { return KindResoled }

func (resoled) Evaluate(_ context.Context, snap Snapshot) ([]Award, error) {
	var awards []Award
	for _, r := range snap.Repairs {
		if r.Kind != "shoe_repair" {
			continue
		}
		awards = append(awards, Award{Kind: KindResoled, RefKey: r.ID.String(), ItemID: r.ItemID, EarnedOn: r.DoneOn})
	}
	return awards, nil
}

func (resoled) Progress(context.Context, Snapshot) []Progress { return nil }
