package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitRecentOutfits(t *testing.T) {
	t.Parallel()

	ids := make([]uuid.UUID, 7)
	for i := range ids {
		ids[i] = uuid.Must(uuid.NewV7())
	}
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	od := func(n, id int, name string) service.OutfitDay {
		return service.OutfitDay{Day: day.AddDate(0, 0, n), OutfitID: ids[id], OutfitName: name}
	}

	tests := []struct {
		name  string
		days  []service.OutfitDay
		limit int
		want  []string
	}{
		{name: "empty", limit: 5},
		{name: "newest first and distinct", days: []service.OutfitDay{od(0, 0, "A"), od(1, 1, "B"), od(2, 0, "A"), od(3, 2, "C")}, limit: 5, want: []string{"C", "A", "B"}},
		{
			name:  "capped at limit",
			days:  []service.OutfitDay{od(0, 0, "A"), od(1, 1, "B"), od(2, 2, "C"), od(3, 3, "D"), od(4, 4, "E"), od(5, 5, "F"), od(6, 6, "G")},
			limit: 5,
			want:  []string{"G", "F", "E", "D", "C"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, o := range service.RecentOutfits(tt.days, tt.limit) {
				got = append(got, o.Name)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitDueForWash(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		items []service.Item
		limit int
		want  []string
	}{
		{
			name: "only items at or over threshold, most overdue first",
			items: []service.Item{
				laundryItem("Below", 2, 5),
				laundryItem("At", 5, 5),
				laundryItem("Over", 9, 5),
				laundryItem("Never", 12, service.NeverWashThreshold),
			},
			limit: 6,
			want:  []string{"Over", "At"},
		},
		{
			name: "capped at limit",
			items: []service.Item{
				laundryItem("A", 3, 1), laundryItem("B", 3, 1), laundryItem("C", 3, 1), laundryItem("D", 3, 1),
			},
			limit: 2,
			want:  []string{"A", "B"},
		},
		{name: "nothing due", items: []service.Item{laundryItem("Fresh", 0, 3)}, limit: 6},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, names(service.DueForWash(tt.items, tt.limit)))
		})
	}
}

func TestUnitNotWornSince(t *testing.T) {
	t.Parallel()

	cutoff := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	never := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Never"}
	old := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Old"}
	older := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Older"}
	recent := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Recent"}
	lastWorn := map[uuid.UUID]time.Time{
		old.ID:    cutoff.AddDate(0, 0, -1),
		older.ID:  cutoff.AddDate(0, -2, 0),
		recent.ID: cutoff.AddDate(0, 0, 20),
	}

	tests := []struct {
		name  string
		items []service.Item
		limit int
		want  []string
	}{
		{name: "never worn first then oldest", items: []service.Item{recent, old, never, older}, limit: 6, want: []string{"Never", "Older", "Old"}},
		{name: "capped at limit", items: []service.Item{recent, old, never, older}, limit: 2, want: []string{"Never", "Older"}},
		{name: "everything worn lately", items: []service.Item{recent}, limit: 6},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, names(service.NotWornSince(tt.items, lastWorn, cutoff, tt.limit)))
		})
	}
}

func laundryItem(name string, wears, threshold int) service.Item {
	return service.Item{Name: name, Laundry: service.Laundry{WearsSinceWash: wears, Threshold: threshold}}
}

func names(items []service.Item) []string {
	var out []string
	for _, i := range items {
		out = append(out, i.Name)
	}
	return out
}
