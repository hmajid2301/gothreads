package pages_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitItemHistoryTab(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Levi's 501", ImageURL: "/images/jeans.jpg"}
	sneakers := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Court Sneakers", Category: "Shoes"}
	ref := func(item service.Item) service.ItemRef { return service.ItemRef{ID: item.ID, Name: item.Name} }
	purchase := service.Purchase{On: time.Date(2025, 3, 14, 0, 0, 0, 0, time.UTC), Bought: true, Retailer: "Selfridges"}
	wearID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		history service.ItemHistory
		want    []string
		missing []string
	}{
		{
			name: "wears, washes and repairs with chips, rows and often worn with",
			history: service.ItemHistory{
				Wears: []service.WearEvent{{
					ID: wearID, WornOn: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), OutfitName: "Saturday Market Run", Notes: "Cold morning",
					WornWith: []service.ItemRef{ref(jeans), ref(sneakers)},
				}},
				Washes:        []service.WashEvent{{WashedOn: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC), WearsBefore: 5}},
				Repairs:       []service.Repair{{DoneBy: "Tailor Joe", Description: "zip replaced", DroppedOn: &purchase.On}},
				Purchase:      purchase,
				OftenWornWith: []service.ItemCount{{Item: jeans, Wears: 6}, {Item: sneakers, Wears: 1}},
			},
			want: []string{
				`role="group" aria-label="Show"`,
				`aria-pressed="true"`, "Everything</button>", `Wears <span class="tabular-nums opacity-70">1</span>`, `Washes <span class="tabular-nums opacity-70">1</span>`, `Repairs <span class="tabular-nums opacity-70">1</span>`,
				"aria-pressed:bg-info aria-pressed:text-ink",
				`@click="kind = &#39;wash&#39;"`,
				`data-kind="wear"`, `data-kind="wash"`, `data-kind="repair"`, `data-kind="purchase"`,
				`x-show="kind === &#39;all&#39; || kind === &#39;wash&#39;"`, "x-cloak",
				"This month", "March 2025",
				"Mon 21 Dec", "Fri 14 Mar 2025",
				"Saturday Market Run", "Cold morning", "after 5 wears", "At Tailor Joe", "Bought at Selfridges",
				fmt.Sprintf(`href="/items/%s"`, jeans.ID), fmt.Sprintf(`href="/items/%s"`, sneakers.ID),
				"Often worn with", "6 days together", "1 day together", "lg:grid-cols-5",
				"Worn once",
				fmt.Sprintf(`hx-delete="/items/%s/wears/%s"`, itemID, wearID),
				`hx-confirm="Remove this wear on 21 Dec?"`, `aria-label="Remove wear on 21 Dec"`, `hx-swap="none"`,
			},
			missing: []string{":class"},
		},
		{
			name:     "never worn keeps the empty state and still shows washes and the purchase",
			history:  service.ItemHistory{Washes: []service.WashEvent{{WashedOn: time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)}}, Purchase: purchase},
			want:     []string{"Not worn yet", `Washes <span class="tabular-nums opacity-70">1</span>`, `data-kind="wash"`, "Bought at Selfridges"},
			missing:  []string{"Wears <span", "Repairs <span", "Often worn with", "lg:grid-cols-5", `data-kind="wear"`, "hx-delete"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemHistoryTab(pages.ItemHistoryInput{ItemID: itemID, History: tt.history, Today: today}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
