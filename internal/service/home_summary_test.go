package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitBuildHomeSummaryLaundry(t *testing.T) {
	t.Parallel()

	london, err := time.LoadLocation("Europe/London")
	assert.NoError(t, err)
	group := uuid.Must(uuid.NewV7())
	early := time.Date(2026, 12, 18, 23, 30, 0, 0, time.UTC)
	late := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	boots := summaryItem("Brown Work Boots", service.Item{Laundry: service.Laundry{WearsSinceWash: 9, Threshold: 3}})
	tee := summaryItem("White Crew Tee", service.Item{Laundry: service.Laundry{WearsSinceWash: 2, Threshold: 1}})
	sock := summaryItem("Grey Socks", service.Item{InWash: true, InWashSince: &late})
	shirt := summaryItem("Oxford Shirt", service.Item{InWash: true, InWashSince: &early})
	copyA := summaryItem("Navy Tee", service.Item{ID: group, GroupID: &group, Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 1}})
	copyB := summaryItem("Navy Tee", service.Item{GroupID: &group, Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 1}})
	clean := summaryItem("Chinos", service.Item{Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 4}})
	never := summaryItem("Leather Belt", service.Item{Laundry: service.Laundry{WearsSinceWash: 40, Threshold: service.NeverWashThreshold}})

	tests := []struct {
		name    string
		items   []service.Item
		want    *service.SummaryLaundry
		wantDay string
	}{
		{name: "nothing due", items: []service.Item{clean, never}},
		{
			name:  "counts in-wash and due pieces, copies once",
			items: []service.Item{tee, sock, boots, copyA, copyB, shirt, clean},
			want:  &service.SummaryLaundry{Count: 5, Example: boots},
			wantDay: "2026-12-18",
		},
		{name: "only in the wash uses the first as the example", items: []service.Item{sock}, want: &service.SummaryLaundry{Count: 1, Example: sock}, wantDay: "2026-12-22"},
		{name: "due but nothing in the wash has no date", items: []service.Item{tee}, want: &service.SummaryLaundry{Count: 1, Example: tee}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildHomeSummary(service.HomeSummaryInput{Items: tt.items, Today: summaryToday, Location: london})

			if tt.want == nil {
				assert.Nil(t, got.Laundry)
				return
			}
			assert.Equal(t, tt.want.Count, got.Laundry.Count)
			assert.Equal(t, tt.want.Example.ID, got.Laundry.Example.ID)
			if tt.wantDay == "" {
				assert.Nil(t, got.Laundry.OldestInWash)
				return
			}
			assert.Equal(t, tt.wantDay, got.Laundry.OldestInWash.Format(time.DateOnly))
		})
	}
}

func TestUnitBuildHomeSummaryIdle(t *testing.T) {
	t.Parallel()

	old := summaryToday.AddDate(0, -6, 0)
	group := uuid.Must(uuid.NewV7())
	runners := summaryItem("Grey Runners", service.Item{CreatedAt: old})
	knit := summaryItem("Cream Knit", service.Item{CreatedAt: old})
	parka := summaryItem("Olive Parka", service.Item{CreatedAt: old})
	fresh := summaryItem("New Overshirt", service.Item{CreatedAt: summaryToday.AddDate(0, 0, -3)})
	worn := summaryItem("Daily Jeans", service.Item{CreatedAt: old})
	copyA := summaryItem("Black Tee", service.Item{ID: group, GroupID: &group, CreatedAt: old})
	copyB := summaryItem("Black Tee", service.Item{GroupID: &group, CreatedAt: old})
	lastWorn := map[uuid.UUID]time.Time{
		runners.ID: summaryToday.AddDate(0, 0, -90),
		knit.ID:    summaryToday.AddDate(0, 0, -40),
		worn.ID:    summaryToday.AddDate(0, 0, -2),
	}

	tests := []struct {
		name  string
		items []service.Item
		want  int
		names []string
	}{
		{name: "nothing idle", items: []service.Item{fresh, worn}},
		{name: "never worn first, copies counted once", items: []service.Item{knit, runners, parka, fresh, worn, copyA, copyB}, want: 4, names: []string{"Olive Parka", "Black Tee"}},
		{name: "one idle", items: []service.Item{knit, worn}, want: 1, names: []string{"Cream Knit"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildHomeSummary(service.HomeSummaryInput{Items: tt.items, LastWorn: lastWorn, Today: summaryToday})

			if tt.want == 0 {
				assert.Nil(t, got.Idle)
				return
			}
			assert.Equal(t, tt.want, got.Idle.Count)
			var names []string
			for _, item := range got.Idle.Examples {
				names = append(names, item.Name)
			}
			assert.Equal(t, tt.names, names)
		})
	}
}

func TestUnitBuildHomeSummaryRepairsAndDrafts(t *testing.T) {
	t.Parallel()

	due := func(days int) *time.Time {
		d := summaryToday.AddDate(0, 0, days)
		return &d
	}
	later := service.Repair{ItemName: "Brown Work Boots", DueOn: due(6)}
	undated := service.Repair{ItemName: "Waxed Jacket"}
	late := service.Repair{ItemName: "Navy Check Suit", DueOn: due(-2)}
	soon := service.Repair{ItemName: "Oxford Shirt", DueOn: due(1)}
	draft := summaryItem("Draft Scarf", service.Item{IsDraft: true})

	tests := []struct {
		name        string
		repairs     []service.Repair
		items       []service.Item
		wantOrder   []string
		wantOverdue int
		wantDrafts  int
	}{
		{name: "nothing open"},
		{name: "overdue first, then soonest due, undated last", repairs: []service.Repair{undated, later, late, soon}, wantOrder: []string{"Navy Check Suit", "Oxford Shirt", "Brown Work Boots", "Waxed Jacket"}, wantOverdue: 1},
		{name: "drafts are counted", items: []service.Item{draft, summaryItem("Chinos", service.Item{})}, wantDrafts: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildHomeSummary(service.HomeSummaryInput{Items: tt.items, Repairs: tt.repairs, Today: summaryToday})

			assert.Equal(t, tt.wantDrafts, got.Drafts)
			if tt.wantOrder == nil {
				assert.Nil(t, got.Repairs)
				return
			}
			var order []string
			for _, r := range got.Repairs.Open {
				order = append(order, r.ItemName)
			}
			assert.Equal(t, tt.wantOrder, order)
			assert.Equal(t, tt.wantOverdue, got.Repairs.Overdue)
		})
	}
}

var summaryToday = time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

func summaryItem(name string, item service.Item) service.Item {
	if item.ID == uuid.Nil {
		item.ID = uuid.Must(uuid.NewV7())
	}
	item.Name = name
	return item
}
