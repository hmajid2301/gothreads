package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitSortItems(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	group := uuid.Must(uuid.NewV7())
	items := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Parka", Category: "Outerwear", WearCount: 3, CreatedAt: day.AddDate(0, 0, -1)},
		{ID: group, GroupID: &group, CopyCount: 2, Name: "Oxford", Category: "Tops", WearCount: 7, CreatedAt: day.AddDate(0, 0, -10)},
		{ID: uuid.Must(uuid.NewV7()), Name: "Chinos", Category: "Bottoms", WearCount: 3, CreatedAt: day.AddDate(0, 0, -5)},
		{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops", CreatedAt: day.AddDate(0, 0, -2)},
		{ID: uuid.Must(uuid.NewV7()), Name: "Kilt", Category: "Kilts", WearCount: 1, CreatedAt: day},
		{ID: uuid.Must(uuid.NewV7()), Name: "Boots", Category: "Shoes", CreatedAt: day.AddDate(0, 0, -20)},
	}
	lastWorn := map[uuid.UUID]time.Time{
		items[0].ID: day.AddDate(0, 0, -3),
		items[1].ID: day.AddDate(0, 0, -1),
		items[2].ID: day.AddDate(0, 0, -30),
		items[4].ID: day.AddDate(0, 0, -30),
	}

	tests := []struct {
		sort service.ItemSort
		want []string
	}{
		{sort: service.ItemSortCategory, want: []string{"Tee", "Oxford", "Chinos", "Boots", "Parka", "Kilt"}},
		{sort: service.ItemSortNewest, want: []string{"Kilt", "Parka", "Tee", "Chinos", "Oxford", "Boots"}},
		{sort: service.ItemSortLeastWorn, want: []string{"Tee", "Boots", "Kilt", "Parka", "Chinos", "Oxford"}},
		{sort: service.ItemSortMostWorn, want: []string{"Oxford", "Parka", "Chinos", "Kilt", "Tee", "Boots"}},
		{sort: service.ItemSortLongestUnworn, want: []string{"Tee", "Boots", "Kilt", "Chinos", "Parka", "Oxford"}},
		{sort: service.ItemSortBest, want: []string{"Parka", "Oxford", "Chinos", "Tee", "Kilt", "Boots"}},
	}
	for _, tt := range tests {
		t.Run(string(tt.sort), func(t *testing.T) {
			t.Parallel()

			got := service.SortItems(service.SortItemsInput{Items: items, Sort: tt.sort, LastWorn: lastWorn})

			names := make([]string, len(got))
			for i, item := range got {
				names[i] = item.Name
			}
			assert.Equal(t, tt.want, names)
			assert.Equal(t, "Parka", items[0].Name, "input is not reordered")
		})
	}
}

func TestUnitDefaultItemSort(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		query string
		want  service.ItemSort
	}{
		{name: "no search text", want: service.ItemSortCategory},
		{name: "search text", query: "oxford", want: service.ItemSortBest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.DefaultItemSort(tt.query))
		})
	}
}
