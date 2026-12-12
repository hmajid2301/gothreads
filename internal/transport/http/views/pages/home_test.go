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

func TestUnitTodayCard(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())
	items := []service.Item{
		{Name: "Oat Knit", Category: "Tops", ImageURL: "/images/knit.png"},
		{Name: "Old Jeans", Category: "Bottoms", ImageURL: "/images/jeans.png", Archived: true},
	}
	planned := &service.OutfitDay{Day: today, OutfitID: outfitID, OutfitName: "Cold Morning Walk", Status: service.OutfitDayPlanned, Items: items}
	worn := &service.OutfitDay{Day: today, OutfitID: outfitID, OutfitName: "Cold Morning Walk", Status: service.OutfitDayWorn, Items: items}
	recent := []service.Outfit{{ID: outfitID, Name: "City Commute"}}

	tests := []struct {
		name    string
		view    pages.HomeView
		want    []string
		missing []string
	}{
		{
			name: "planned today offers mark as worn",
			view: pages.HomeView{Today: today, Day: planned, HasOutfits: true},
			want: []string{
				`id="today-card"`, "Cold Morning Walk", `src="/images/knit.png?w=480"`, `src="/images/jeans.png?w=480"`,
				`hx-post="/calendar/days/2026-12-11/worn"`, "Mark as worn",
			},
		},
		{
			name:    "worn today shows it as done",
			view:    pages.HomeView{Today: today, Day: worn, HasOutfits: true},
			want:    []string{"Cold Morning Walk", "Worn today"},
			missing: []string{`/worn"`, "Mark as worn"},
		},
		{
			name: "nothing today offers recent outfits and AI",
			view: pages.HomeView{Today: today, Recent: recent, HasOutfits: true},
			want: []string{
				`aria-label="Recent outfits"`, `hx-put="/calendar/days/2026-12-11"`,
				fmt.Sprintf(`hx-vals="{&#34;outfit_id&#34;:&#34;%s&#34;}"`, outfitID),
				">City Commute</button>", `href="/outfits/new"`, "Dress with AI",
			},
			missing: []string{"Mark as worn"},
		},
		{
			name:    "no outfits at all points to the builder",
			view:    pages.HomeView{Today: today},
			want:    []string{`href="/outfits/new"`, "Build your first outfit"},
			missing: []string{`aria-label="Recent outfits"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Home(tt.view))
			for _, s := range append([]string{`id="weather-badge"`, `hx-trigger="calendar-day-changed from:body"`, `hx-disinherit="*"`}, tt.want...) {
				assert.Contains(t, html, s)
			}
			for _, s := range append([]string{"Total Items"}, tt.missing...) {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitHomeLists(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", ImageURL: "/images/shirt.png", Laundry: service.Laundry{WearsSinceWash: 4, Threshold: 3}}
	socks := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Wool Socks", Category: "Accessories", Laundry: service.Laundry{WearsSinceWash: 2, Threshold: 2}}
	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Rain Coat", Category: "Outerwear"}
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Desert Boots", Category: "Shoes"}

	tests := []struct {
		name    string
		view    pages.HomeView
		want    []string
		missing []string
	}{
		{
			name: "due for a wash lists items with mark washed and a see all link",
			view: pages.HomeView{Today: today, DueWash: []service.Item{shirt, socks}},
			want: []string{
				"Due for a wash", "Oxford Shirt", "Wool Socks", `src="/images/shirt.png?w=480"`,
				fmt.Sprintf(`hx-post="/items/%s/wash"`, shirt.ID), `href="/wardrobe?due=1"`, "See all",
				`x-show="!done"`, "x-cloak",
			},
		},
		{
			name: "not worn lately shows never worn and the last wear date",
			view: pages.HomeView{
				Today:    today,
				NotWorn:  []service.Item{coat, boots},
				LastWorn: map[uuid.UUID]time.Time{boots.ID: time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)},
			},
			want: []string{
				"Not worn in 30+ days", fmt.Sprintf(`href="/items/%s"`, coat.ID), "Rain Coat", "Never worn",
				"Desert Boots", "Last worn 12 Oct",
			},
		},
		{
			name:    "empty lists are hidden",
			view:    pages.HomeView{Today: today},
			missing: []string{"Due for a wash", "Not worn in 30+ days"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Home(tt.view))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitQuickActionIcons(t *testing.T) {
	t.Parallel()

	html := render(t, pages.Home(pages.HomeView{}))
	for _, icon := range []string{"📷", "🔗"} {
		t.Run(icon, func(t *testing.T) {
			t.Parallel()

			assert.Regexp(t, `class="[^"]*\bbg-highlight\b[^"]*\btext-2xl\b[^"]*">`+icon+`</div>`, html)
			assert.NotRegexp(t, `class="[^"]*\bbg-primary\b[^"]*">`+icon+`</div>`, html)
		})
	}
}
