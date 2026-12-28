package pages_test

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitItemCopies(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	second := uuid.Must(uuid.NewV7())
	added := time.Date(2026, 1, 3, 9, 0, 0, 0, time.UTC)
	item := service.Item{ID: id, Name: "Navy socks", GroupID: &id, CreatedAt: added, WearCount: 5}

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
			want:    []string{"I own", "×1", `aria-label="Archive a copy"`, "disabled", `aria-label="Add a copy"`, "Own more than one?", "<svg"},
			wantNot: []string{"Which copy goes?", "−", "＋", `id="item-copies-list"`},
		},
		{
			name:   "several copies list a row each with wear, wash and archive",
			item:   item,
			copies: []service.Item{item, {ID: second, GroupID: &id, InWash: true, WearCount: 1, CreatedAt: added.AddDate(0, 0, 9)}},
			want: []string{
				"×2", "· 1 in the wash", `aria-controls="item-copies-list"`, `:data-copies-open="copiesOpen || null"`,
				"Added 3 Jan", "· 5 wears", "· this one", "Added 12 Jan", "· 1 wear", "Wear the copy Added 3 Jan · 5 wears today",
				fmt.Sprintf(`hx-post="/items/%s/wear"`, second), "Out of wash", `role="menu"`,
				fmt.Sprintf(`hx-post="/items/%s/copies/archive"`, id), "hx-confirm=", "Tap Archive on the one that’s gone.",
			},
			wantNot: []string{"Which copy goes?", "Copy 1", "Copy 2", "Jan 2026"},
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

			ctx := clock.WithNow(t.Context(), time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC))

			var buf bytes.Buffer
			require.NoError(t, pages.ItemCopies(pages.ItemCopiesInput{Item: tt.item, Copies: tt.copies, Today: clock.Today(ctx)}).Render(ctx, &buf))
			got := buf.String()

			for _, want := range tt.want {
				assert.Contains(t, got, want)
			}
			for _, not := range tt.wantNot {
				assert.NotContains(t, got, not)
			}
		})
	}
}
