package achievements

import "context"

const KindTripDone Kind = "trip_done"

func init() { register(tripDone{}) }

type tripDone struct{}

func (tripDone) Kind() Kind { return KindTripDone }

func (tripDone) Evaluate(_ context.Context, snap Snapshot) ([]Award, error) {
	var awards []Award
	for _, t := range snap.Trips {
		dayAfter := t.ReturnOn.AddDate(0, 0, 1)
		if snap.Today.Before(dayAfter) {
			continue
		}
		awards = append(awards, Award{
			Kind: KindTripDone, RefKey: t.ID.String(), TripID: t.ID,
			Payload:  map[string]any{"destination": t.Destination, "packed": t.Packed, "worn": t.Worn},
			EarnedOn: dayAfter,
		})
	}
	return awards, nil
}

func (tripDone) Progress(context.Context, Snapshot) []Progress { return nil }
