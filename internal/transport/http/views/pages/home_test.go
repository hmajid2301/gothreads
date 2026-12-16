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

func TestUnitHomeHeadline(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	london := &service.Location{Name: "London, England, United Kingdom", Latitude: 51.5}

	tests := []struct {
		name    string
		weather service.WeatherReport
		want    []string
		missing []string
	}{
		{
			name: "weather summary and short location",
			weather: service.WeatherReport{
				Location: london,
				Weather:  &service.Weather{Code: 61, TempMin: 6.8, TempMax: 9.9, PrecipChance: 45},
			},
			want: []string{
				"Fri 11 Dec", "London", "Rain, 7–10°C, 45% chance of rain. What are you wearing?",
			},
			missing: []string{"England", "United Kingdom"},
		},
		{
			name:    "no location falls back to the question",
			weather: service.WeatherReport{},
			want:    []string{"Fri 11 Dec", "What are you wearing?"},
			missing: []string{"°C"},
		},
		{
			name:    "location without forecast falls back to the question",
			weather: service.WeatherReport{Location: london},
			want:    []string{"Fri 11 Dec", "London", "What are you wearing?"},
			missing: []string{"°C"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Home(pages.HomeView{Today: today, Weather: tt.weather}))
			for _, s := range append([]string{
				`id="today-card"`, `id="weather-badge"`, `hx-get="/"`, `hx-select="#today-card"`,
				`hx-swap="outerHTML"`, `hx-trigger="calendar-day-changed from:body"`, `hx-disinherit="*"`, `id="day-editor"`,
			}, tt.want...) {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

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

	tests := []struct {
		name    string
		view    pages.HomeView
		want    []string
		missing []string
	}{
		{
			name: "worn today shows it as done",
			view: pages.HomeView{Today: today, Day: worn, WornCount: 3, HasOutfits: true},
			want: []string{
				"Cold Morning Walk", `src="/images/knit.png?w=480"`, `src="/images/jeans.png?w=480"`,
				"Worn today ✓", "Worn 3×", "Swap a piece", "Change outfit",
				`hx-get="/calendar/days/2026-12-11/edit"`, `hx-target="#day-editor"`,
			},
			missing: []string{`/worn"`, "Mark as worn", "Planned today"},
		},
		{
			name: "planned today offers mark as worn",
			view: pages.HomeView{Today: today, Day: planned, WornCount: 1, HasOutfits: true},
			want: []string{
				"Cold Morning Walk", "Planned today", `hx-post="/calendar/days/2026-12-11/worn"`, "Mark as worn",
				"Worn 1×", "Swap a piece", "Change outfit",
			},
			missing: []string{"Worn today ✓"},
		},
		{
			name:    "no outfits at all points to the builder",
			view:    pages.HomeView{Today: today},
			want:    []string{`href="/outfits/new"`, "Build your first outfit"},
			missing: []string{"Or change to", "Suggest an outfit for today", "Swap a piece"},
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

func TestUnitHomeAlternatives(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	boots := service.Outfit{
		ID:   uuid.Must(uuid.NewV7()),
		Name: "Rain Day",
		Items: []service.Item{
			{Name: "Raincoat", Category: "Outerwear", ImageURL: "/images/coat.png"},
		},
	}
	never := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "City Commute", Cover: "/images/commute.png"}
	alternatives := []service.HomeAlternative{
		{Outfit: boots, Reason: "Has boots, for rain"},
		{Outfit: never, Reason: "Never worn"},
	}

	html := render(t, pages.Home(pages.HomeView{Today: today, HasOutfits: true, Alternatives: alternatives}))

	for _, s := range []string{
		"Or change to", "Rain Day", "Has boots, for rain", "City Commute", "Never worn",
		`src="/images/coat.png?w=480"`, `src="/images/commute.png?w=480"`,
		`aria-label="Outfit alternatives"`,
		`hx-put="/calendar/days/2026-12-11"`,
		fmt.Sprintf(`hx-vals="{&#34;outfit_id&#34;:&#34;%s&#34;}"`, boots.ID),
		fmt.Sprintf(`hx-vals="{&#34;outfit_id&#34;:&#34;%s&#34;}"`, never.ID),
		`hx-post="/outfits/suggest"`, `hx-swap="none"`, "✨ Suggest an outfit for today",
		`$dispatch('add-toast'`, "Outfit suggestion started",
	} {
		assert.Contains(t, html, s)
	}
}

func TestUnitHomeEmptyAlternatives(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	html := render(t, pages.Home(pages.HomeView{Today: today, HasOutfits: true}))

	assert.NotContains(t, html, "Or change to")
	assert.NotContains(t, html, `aria-label="Outfit alternatives"`)
	assert.NotContains(t, html, "Build your first outfit")
	assert.Contains(t, html, "✨ Suggest an outfit for today")
}

func TestUnitHomeChips(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	chips := []pages.HomeChip{
		{Label: "🫧 5 to wash", Href: "/wardrobe?due=1"},
		{Label: "🧺 1 draft", Href: "/wardrobe?filter=drafts"},
		{Label: "👕 2 not worn lately", Href: "/wardrobe?notworn=1"},
	}

	html := render(t, pages.Home(pages.HomeView{Today: today, Chips: chips}))
	for _, c := range chips {
		assert.Contains(t, html, fmt.Sprintf(`href="%s"`, c.Href))
		assert.Contains(t, html, c.Label)
	}

	empty := render(t, pages.Home(pages.HomeView{Today: today}))
	for _, href := range []string{"/wardrobe?due=1", "/wardrobe?filter=drafts", "/wardrobe?notworn=1"} {
		assert.NotContains(t, empty, href)
	}
}
