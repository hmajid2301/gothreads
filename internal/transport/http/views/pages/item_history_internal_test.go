package pages

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitHistoryTimeline(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	ptr := func(t time.Time) *time.Time { return &t }
	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	jeans := service.ItemRef{ID: uuid.Must(uuid.NewV7()), Name: "Levi's 501"}

	type row struct {
		Kind   historyKind
		On     time.Time
		Title  string
		Detail string
	}
	type group struct {
		Label string
		Kinds []historyKind
		Rows  []row
	}

	tests := []struct {
		name    string
		history service.ItemHistory
		want    []group
	}{
		{
			name: "merges every kind newest first, grouped by month",
			history: service.ItemHistory{
				Wears: []service.WearEvent{
					{WornOn: day(2026, 12, 21), OutfitName: "Saturday Market Run", WornWith: []service.ItemRef{jeans}},
					{WornOn: day(2026, 10, 1)},
				},
				Washes: []service.WashEvent{{WashedOn: day(2026, 12, 21), WearsBefore: 5}, {WashedOn: day(2026, 11, 2), WearsBefore: 1}},
				Repairs: []service.Repair{
					{DoneBy: "Tailor Joe", Description: "zip replaced", Cost: gbp(1800), DroppedOn: ptr(day(2026, 10, 2)), DoneOn: ptr(day(2026, 10, 9))},
				},
				Purchase: service.Purchase{On: day(2025, 3, 14), Bought: true, Retailer: "Selfridges", Price: gbp(14000)},
			},
			want: []group{
				{Label: "This month", Kinds: []historyKind{historyWash, historyWear}, Rows: []row{
					{historyWash, day(2026, 12, 21), "Washed", "after 5 wears"},
					{historyWear, day(2026, 12, 21), "Worn", "Saturday Market Run"},
				}},
				{Label: "November 2026", Kinds: []historyKind{historyWash}, Rows: []row{
					{historyWash, day(2026, 11, 2), "Washed", "after 1 wear"},
				}},
				{Label: "October 2026", Kinds: []historyKind{historyRepair, historyWear}, Rows: []row{
					{historyRepair, day(2026, 10, 9), "Back from Tailor Joe", ""},
					{historyRepair, day(2026, 10, 2), "At Tailor Joe", "zip replaced · £18"},
					{historyWear, day(2026, 10, 1), "Worn", ""},
				}},
				{Label: "March 2025", Kinds: []historyKind{historyPurchase}, Rows: []row{
					{historyPurchase, day(2025, 3, 14), "Bought at Selfridges", "£140"},
				}},
			},
		},
		{
			name: "open, done-on-the-spot and unnamed repairs",
			history: service.ItemHistory{
				Repairs: []service.Repair{
					{Kind: "repair", DroppedOn: ptr(day(2026, 12, 20))},
					{DoneBy: "Me", Description: "sewed a button", DoneOn: ptr(day(2026, 12, 10))},
				},
				Purchase: service.Purchase{On: day(2026, 12, 1)},
			},
			want: []group{
				{Label: "This month", Kinds: []historyKind{historyRepair, historyPurchase}, Rows: []row{
					{historyRepair, day(2026, 12, 20), "At the repairer", "repair"},
					{historyRepair, day(2026, 12, 10), "Repaired by Me", "sewed a button"},
					{historyPurchase, day(2026, 12, 1), "Added to your wardrobe", ""},
				}},
			},
		},
		{
			name:    "added without a date keeps retailer and price as detail",
			history: service.ItemHistory{Purchase: service.Purchase{On: day(2026, 6, 1), Retailer: "Uniqlo", Price: gbp(2990)}},
			want: []group{
				{Label: "June 2026", Kinds: []historyKind{historyPurchase}, Rows: []row{
					{historyPurchase, day(2026, 6, 1), "Added to your wardrobe", "Uniqlo · £29.90"},
				}},
			},
		},
		{
			name:    "bought without a retailer",
			history: service.ItemHistory{Purchase: service.Purchase{On: day(2026, 6, 1), Bought: true}},
			want: []group{
				{Label: "June 2026", Kinds: []historyKind{historyPurchase}, Rows: []row{{historyPurchase, day(2026, 6, 1), "Bought", ""}}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			groups := historyTimeline(tt.history, today)

			got := make([]group, len(groups))
			for i, g := range groups {
				got[i] = group{Label: g.Label, Kinds: g.Kinds}
				for _, r := range g.Rows {
					got[i].Rows = append(got[i].Rows, row{r.Kind, r.On, r.Title, r.Detail})
				}
			}
			assert.Equal(t, tt.want, got)
		})
	}
}
