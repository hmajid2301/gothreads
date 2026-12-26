package achievements

import (
	"time"

	"github.com/gofrs/uuid/v5"
)

// Snapshot is loaded once per sweep. Wears and Entries are in date order; dates are midnight UTC.
type Snapshot struct {
	Today   time.Time
	Zone    *time.Location
	Items   map[uuid.UUID]Item
	Wears   []Wear
	Repairs []Repair
	Trips   []Trip
	Entries []WornEntry

	WeeksLogged []time.Time
}

type Item struct {
	ID                 uuid.UUID
	Name               string
	Category           string
	WearCount          int
	PriceMinor         int64
	Currency           string
	ColorSwatch        string
	ArchivedAt         *time.Time
	LeftOn             *time.Time
	ArchiveDestination string
	ArchiveAmountMinor *int64
	ArchiveCurrency    string
}

type Wear struct {
	ItemID uuid.UUID
	WornOn time.Time
}

type Repair struct {
	ID     uuid.UUID
	ItemID uuid.UUID
	Kind   string
	DoneOn time.Time
}

type Trip struct {
	ID          uuid.UUID
	Destination string
	DepartOn    time.Time
	ReturnOn    time.Time
	Packed      int
	Worn        int
}

type WornEntry struct {
	ID       uuid.UUID
	OutfitID uuid.UUID
	WornOn   time.Time
	PhotoURL string
	ItemIDs  []uuid.UUID
}

// ItemWearDates lists each known item's distinct wear days, oldest first.
func (s Snapshot) ItemWearDates() map[uuid.UUID][]time.Time {
	out := make(map[uuid.UUID][]time.Time)
	for _, w := range s.Wears {
		if _, ok := s.Items[w.ItemID]; !ok {
			continue
		}
		dates := out[w.ItemID]
		if n := len(dates); n > 0 && dates[n-1].Equal(w.WornOn) {
			continue
		}
		out[w.ItemID] = append(dates, w.WornOn)
	}
	return out
}

func (s Snapshot) itemWearEvents() map[uuid.UUID][]time.Time {
	out := make(map[uuid.UUID][]time.Time)
	for _, w := range s.Wears {
		if _, ok := s.Items[w.ItemID]; ok {
			out[w.ItemID] = append(out[w.ItemID], w.WornOn)
		}
	}
	return out
}

// nthWearOn dates an item's nth wear. Wears counted before history was logged come first, so a milestone
// reached among them is dated to the earliest logged wear, or today when nothing is logged.
type nthWearInput struct {
	Item   Item
	Events []time.Time
	N      int
}

func (s Snapshot) nthWearOn(in nthWearInput) time.Time {
	untracked := max(in.Item.WearCount-len(in.Events), 0)
	switch idx := in.N - untracked; {
	case idx >= 1 && idx <= len(in.Events):
		return in.Events[idx-1]
	case len(in.Events) > 0:
		return in.Events[0]
	default:
		return s.Today
	}
}

func (s Snapshot) zone() *time.Location {
	if s.Zone == nil {
		return time.UTC
	}
	return s.Zone
}

func dayKey(t time.Time) string {
	return t.Format(time.DateOnly)
}
