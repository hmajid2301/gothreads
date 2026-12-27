package pages_test

import (
	"fmt"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitItemCopies(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	second := uuid.Must(uuid.NewV7())
	item := service.Item{ID: id, Name: "Navy socks", GroupID: &id}

	tests := []struct {
		name    string
		item    service.Item
		copies  []service.Item
		want    []string
		wantNot []string
	}{
		{
			name:    "a single item still shows the count with minus disabled",
			item:    item,
			copies:  []service.Item{item},
			want:    []string{"I own", "×1", `aria-label="Archive a copy"`, "disabled", `aria-label="Add a copy"`, "Own more than one?"},
			wantNot: []string{"Which copy goes?"},
		},
		{
			name:   "several copies list a row each with wear, wash and archive",
			item:   item,
			copies: []service.Item{item, {ID: second, GroupID: &id, InWash: true, WearCount: 1}},
			want: []string{
				"×2", "Which copy goes?", "Copy 1 · this one", "1 wear · in the wash",
				fmt.Sprintf(`hx-post="/items/%s/wear"`, second), "Out of wash", `aria-label="Archive copy 2"`,
				fmt.Sprintf(`hx-post="/items/%s/copies/archive"`, id),
			},
		},
		{
			name:    "an archived item shows no copies row",
			item:    service.Item{ID: id, Archived: true},
			copies:  []service.Item{item},
			wantNot: []string{"I own"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := render(t, pages.ItemCopies(tt.item, tt.copies))

			for _, want := range tt.want {
				assert.Contains(t, got, want)
			}
			for _, not := range tt.wantNot {
				assert.NotContains(t, got, not)
			}
		})
	}
}
