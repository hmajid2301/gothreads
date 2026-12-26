package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitSwapPicker(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White tee", Category: "Tops"}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark jeans", Category: "Bottoms"}
	entry := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitName: "Boxing Day", Items: []service.Item{tee, jeans}}
	candidate := func(name string, lastWorn time.Time, rain bool) service.SwapCandidate {
		return service.SwapCandidate{Item: service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: "Tops", ImageURL: fmt.Sprintf("/images/%s.png", strings.ToLower(name))}, LastWorn: lastWorn, Rain: rain}
	}
	grey := candidate("Grey", today.AddDate(0, 0, -12), false)
	rainy := candidate("Rainy", time.Time{}, true)
	many := []service.SwapCandidate{rainy, grey}
	for i := range 6 {
		many = append(many, candidate(fmt.Sprintf("Extra%d", i), today, false))
	}

	tests := []struct {
		name       string
		day        time.Time
		candidates []service.SwapCandidate
		want       []string
		missing    []string
	}{
		{
			name:       "candidates swap into the same position",
			candidates: []service.SwapCandidate{rainy, grey},
			want: []string{
				`id="day-editor-title"`, "Swap your White tee", "Only today changes", `id="swap-errors"`,
				fmt.Sprintf(`hx-put="/calendar/entries/%s/items"`, entry.ID),
				fmt.Sprintf(`&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;]`, grey.Item.ID, jeans.ID),
				fmt.Sprintf(`&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;]`, rainy.Item.ID, jeans.ID),
				`&#34;date&#34;:&#34;2026-12-25&#34;`, `hx-swap="none"`,
				"Grey", "Last worn 12 days ago", "Rainy", "Never worn", "🌧 good for rain", `src="/images/grey.png?w=480"`,
			},
			missing: []string{"See all", `x-show="all"`},
		},
		{
			name:       "more than six candidates hide behind see all",
			candidates: many,
			want:       []string{"See all 8", `x-show="all"`, "x-cloak", "Worn today", "Extra5"},
		},
		{
			name:    "nothing to swap in",
			want:    []string{"Swap your White tee", "Nothing else in Tops is free to wear"},
			missing: []string{"hx-put=", "See all"},
		},
		{
			name:    "a planned day names the day that changes",
			day:     time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
			want:    []string{"Only Thu 31 Dec changes."},
			missing: []string{"Only today changes"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			in := pages.SwapPickerInput{Entry: entry, Piece: tee, Candidates: tt.candidates, Today: today}
			if !tt.day.IsZero() {
				in.Entry.Day = tt.day
			}

			html := render(t, pages.SwapPicker(in))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
