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
				"Friday 11 December", "London", "Rain, 7–10°C, 45% chance of rain.", "45% rain", `id="weather-sticker"`, `href="/settings"`,
			},
			missing: []string{"England", "United Kingdom"},
		},
		{
			name: "imperial summary and sticker",
			weather: service.WeatherReport{
				Location: london,
				Weather:  &service.Weather{Code: 61, TempMin: 7, TempMax: 10, PrecipChance: 45, Units: service.UnitsImperial},
				Units:    service.UnitsImperial,
			},
			want:    []string{"Rain, 45–50°F, 45% chance of rain.", "45–50°"},
			missing: []string{"°C", "7–10°"},
		},
		{
			name:    "no location asks for one",
			weather: service.WeatherReport{},
			want:    []string{"Friday 11 December", "Set your location"},
			missing: []string{"°C"},
		},
		{
			name:    "location without forecast says weather is unavailable",
			weather: service.WeatherReport{Location: london},
			want:    []string{"Friday 11 December", "London", "No forecast"},
			missing: []string{"°C"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Home(pages.HomeView{Today: today, Weather: tt.weather}))
			for _, s := range append([]string{
				`id="today-card"`, `What are you <span class="mark-highlight px-1">wearing</span> today?`, `hx-get="/"`, `hx-select="#today-card"`,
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
	surprise := `hx-post="/calendar/days/2026-12-11/surprise"`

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
				"Worn today ✓", "Worn 3×", "Change outfit",
				`hx-get="/calendar/days/2026-12-11/edit"`, `hx-target="#day-editor"`,
				surprise, "✨ Surprise me",
			},
			missing: []string{`/worn"`, "Mark as worn", "Planned today"},
		},
		{
			name: "planned today offers mark as worn",
			view: pages.HomeView{Today: today, Day: planned, WornCount: 1, HasOutfits: true},
			want: []string{
				"Cold Morning Walk", "Planned today", `hx-post="/calendar/days/2026-12-11/worn"`, "Mark as worn",
				"Worn 1×", "Change outfit", surprise,
			},
			missing: []string{"Worn today ✓"},
		},
		{
			name:    "no outfits at all points to the builder",
			view:    pages.HomeView{Today: today},
			want:    []string{`href="/outfits/new"`, "Build your first outfit"},
			missing: []string{"Or change to", "Suggest an outfit for today", "Surprise me"},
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

func TestUnitTodayCardSwap(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Uniqlo Supima Cotton Crew Neck T-Shirt", Category: "Tops"}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark jeans", Category: "Bottoms"}
	chinos := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chinos", Category: "Bottoms"}
	entryID := uuid.Must(uuid.NewV7())
	day := func(status service.OutfitDayStatus, swapped bool, items ...service.Item) *service.OutfitDay {
		return &service.OutfitDay{ID: entryID, Day: today, OutfitName: "Boxing Day", Status: status, Swapped: swapped, Items: items}
	}
	chip := func(item service.Item) string {
		return fmt.Sprintf(`hx-get="/calendar/entries/%s/swap?date=2026-12-25&amp;item=%s"`, entryID, item.ID)
	}
	reset := fmt.Sprintf(`hx-vals="{&#34;date&#34;:&#34;2026-12-25&#34;,&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;]}"`, tee.ID, jeans.ID)

	tests := []struct {
		name    string
		view    pages.HomeView
		want    []string
		missing []string
	}{
		{
			name: "planned day shows a chip per piece",
			view: pages.HomeView{Today: today, Day: day(service.OutfitDayPlanned, false, tee, jeans), OutfitItemIDs: []uuid.UUID{tee.ID, jeans.ID}, HasOutfits: true},
			want: []string{
				"↻ Swap a piece", `x-data="{ swapping: false }"`, `@click="swapping = !swapping"`, `:aria-pressed="swapping.toString()"`,
				`title="Uniqlo Supima Cotton Crew Neck T-Shirt"`, `title="Dark jeans"`, chip(tee), chip(jeans), `hx-target="#day-editor"`,
				`data-day-editor-fallback="today-card"`,
			},
			missing: []string{">swapped<", "Reset to outfit"},
		},
		{
			name:    "worn day still swaps",
			view:    pages.HomeView{Today: today, Day: day(service.OutfitDayWorn, false, tee, jeans), HasOutfits: true},
			want:    []string{"↻ Swap a piece", chip(tee)},
			missing: []string{"Mark as worn"},
		},
		{
			name: "swapped day offers a reset to the outfit's pieces",
			view: pages.HomeView{Today: today, Day: day(service.OutfitDayPlanned, true, tee, chinos), OutfitItemIDs: []uuid.UUID{tee.ID, jeans.ID}, HasOutfits: true},
			want: []string{
				">swapped<", "Reset to outfit", fmt.Sprintf(`hx-put="/calendar/entries/%s/items"`, entryID), reset, chip(chinos),
			},
		},
		{
			name:    "swapped day without the outfit's pieces hides reset",
			view:    pages.HomeView{Today: today, Day: day(service.OutfitDayPlanned, true, tee, chinos), HasOutfits: true},
			want:    []string{">swapped<"},
			missing: []string{"Reset to outfit"},
		},
		{
			name:    "nothing planned hides the chips",
			view:    pages.HomeView{Today: today, HasOutfits: true},
			missing: []string{"Swap a piece", "/swap?"},
		},
		{
			name:    "an entry without pieces hides the chips",
			view:    pages.HomeView{Today: today, Day: day(service.OutfitDayPlanned, false), HasOutfits: true},
			missing: []string{"Swap a piece", "/swap?"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.TodayCard(tt.view))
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
		fmt.Sprintf(`hx-vals="{&#34;outfit_id&#34;:&#34;%s&#34;,&#34;source&#34;:&#34;alternative&#34;}"`, boots.ID),
		fmt.Sprintf(`hx-vals="{&#34;outfit_id&#34;:&#34;%s&#34;,&#34;source&#34;:&#34;alternative&#34;}"`, never.ID),
		`hx-post="/outfits/suggest"`, `hx-swap="none"`, "✨ Suggest an outfit for today",
	} {
		assert.Contains(t, html, s)
	}
	assert.NotContains(t, html, "$dispatch('add-toast'")
}

func TestUnitHomeEmptyAlternatives(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	html := render(t, pages.Home(pages.HomeView{Today: today, HasOutfits: true}))

	assert.NotContains(t, html, "Or change to")
	assert.NotContains(t, html, `aria-label="Outfit alternatives"`)
	assert.NotContains(t, html, "Build your first outfit")
	assert.Contains(t, html, "✨ Suggest an outfit for today")
	assert.Contains(t, html, `hx-post="/calendar/days/2026-12-11/surprise"`)
	assert.Contains(t, html, "✨ Surprise me")
}

func TestUnitHomeWeek(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	tue := service.OutfitDay{Day: today.AddDate(0, 0, -2), OutfitName: "Office Tuesday", Items: []service.Item{{Name: "Suit", Category: "Outerwear", ImageURL: "/images/suit.png"}}}
	gig := service.OutfitDay{Day: today, OutfitName: "Gig Night", Items: []service.Item{{Name: "Leather", Category: "Outerwear", ImageURL: "/images/leather.png"}}}
	late := service.OutfitDay{Day: today, OutfitName: "Late Drinks"}

	tests := []struct {
		name    string
		week    []service.WeekDay
		want    []string
		missing []string
	}{
		{
			name: "days link to the day editor with previews",
			week: service.WeekOf(today, []service.OutfitDay{tue, gig, late}),
			want: []string{
				`id="home-week"`, "This week", `href="/calendar"`,
				`hx-get="/calendar/days/2026-12-21/edit"`, `hx-get="/calendar/days/2026-12-27/edit"`,
				`aria-label="Tuesday 22 December: Office Tuesday"`, `src="/images/suit.png`,
				`aria-label="Today, Thursday 24 December: Gig Night"`, "+1 more",
				`aria-label="Friday 25 December: nothing planned, plan an outfit"`,
			},
		},
		{
			name:    "no week hides the strip",
			missing: []string{`id="home-week"`, "This week"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Home(pages.HomeView{Today: today, Week: tt.week}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitHomeHourHints(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	hours := []service.HourWeather{
		{Time: today.Add(8 * time.Hour), Code: 3, Temp: 9.6},
		{Time: today.Add(9 * time.Hour), Code: 3, Temp: 10},
		{Time: today.Add(18 * time.Hour), Code: 61, Temp: 11, PrecipChance: 70},
	}
	worn := &service.OutfitDay{Day: today, OutfitName: "Market Run", Status: service.OutfitDayWorn, Items: []service.Item{{Name: "Rust Bomber", Category: "Outerwear", OuterwearType: "Jacket"}}}

	tests := []struct {
		name    string
		view    pages.HomeView
		want    []string
		missing []string
	}{
		{
			name: "outfit layer hints per hour",
			view: pages.HomeView{Today: today, Day: worn, Weather: service.WeatherReport{Hours: hours}},
			want: []string{`aria-label="Hourly forecast"`, "Through the day", "8am", "10°", "jacket on", "6pm", "rain likely"},
			missing: []string{"9am"},
		},
		{
			name:    "imperial hourly temperatures",
			view:    pages.HomeView{Today: today, Day: worn, Weather: service.WeatherReport{Hours: hours, Units: service.UnitsImperial}},
			want:    []string{"8am", "49°", "6pm", "52°"},
			missing: []string{"10°", "11°"},
		},
		{
			name:    "no hourly forecast hides the row",
			view:    pages.HomeView{Today: today, Day: worn},
			missing: []string{"Through the day", `aria-label="Hourly forecast"`},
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

func TestUnitHomeNeedsYou(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	due := func(days int) *time.Time {
		d := today.AddDate(0, 0, days)
		return &d
	}
	since := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	suit := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemName: "Navy Check Suit", DoneBy: "Tailor Joe", DueOn: due(-2)}
	boots := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemName: "Brown Work Boots", DoneBy: "The Cobbler", DueOn: due(6)}
	runners := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Grey Runners"}
	knit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Cream Knit"}
	full := service.HomeSummary{
		Repairs: &service.SummaryRepairs{Open: []service.Repair{suit, boots}, Overdue: 1},
		Laundry: &service.SummaryLaundry{Count: 13, Example: service.Item{Name: "Brown Work Boots"}, OldestInWash: &since},
		Idle:    &service.SummaryIdle{Count: 5, Examples: []service.Item{runners, knit}},
		Drafts:  2,
	}

	tests := []struct {
		name    string
		summary service.HomeSummary
		want    []string
		missing []string
	}{
		{
			name:    "one row per topic",
			summary: full,
			want: []string{
				`id="needs-you"`, "Needs you",
				"Collect the Navy Check Suit from Tailor Joe", "2 days late", `href="/repairs"`, "1 more at repair",
				fmt.Sprintf(`hx-get="/repairs/%s/collect?from=home"`, suit.ID), ">Collected</button>", `id="repair-modal"`,
				"13 things</b> need a wash, including your Brown Work Boots", "Oldest in the wash since Fri 18 Dec", `href="/wardrobe?due=1"`, ">Review</a>",
				"5 things</b> haven&#39;t left the wardrobe in a month", "Grey Runners, Cream Knit and <a href=\"/wardrobe?notworn=1\"", ">3 more</a>",
				fmt.Sprintf(`href="/outfits/new?items=%s"`, runners.ID), ">Style one</a>",
				"2 drafts</b> to finish", `href="/wardrobe?filter=drafts"`, ">Finish</a>",
			},
		},
		{
			name: "singular rows",
			summary: service.HomeSummary{
				Repairs: &service.SummaryRepairs{Open: []service.Repair{{ID: uuid.Must(uuid.NewV7()), ItemName: "Oxford Shirt", DueOn: due(3)}}},
				Laundry: &service.SummaryLaundry{Count: 1, Example: service.Item{Name: "White Crew Tee"}},
				Idle:    &service.SummaryIdle{Count: 1, Examples: []service.Item{knit}},
				Drafts:  1,
			},
			want: []string{
				"Collect the Oxford Shirt", "Due back Tue 29 Dec",
				"1 thing</b> needs a wash: your White Crew Tee",
				"1 thing</b> hasn&#39;t left the wardrobe in a month", "Cream Knit",
				"1 draft</b> to finish",
			},
			missing: []string{"more at repair", "Oldest in the wash", "days late", "more</a>"},
		},
		{name: "nothing needs you", missing: []string{`id="needs-you"`, `id="repair-modal"`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Home(pages.HomeView{Today: today, Summary: tt.summary}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range append([]string{`id="home-repairs"`, "Wardrobe shortcuts", "to wash", "not worn lately"}, tt.missing...) {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitHomeSaysItOnce(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	summary := service.HomeSummary{
		Repairs: &service.SummaryRepairs{Open: []service.Repair{{ID: uuid.Must(uuid.NewV7()), ItemName: "Navy Check Suit", DoneBy: "Tailor Joe"}}},
		Laundry: &service.SummaryLaundry{Count: 13, Example: service.Item{Name: "Brown Work Boots"}},
		Idle:    &service.SummaryIdle{Count: 5, Examples: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Grey Runners"}}},
	}
	sentence := service.HomeSentence{Today: today, Outfit: service.SentenceOutfit{State: service.SentenceNothingPlanned}}

	html := render(t, pages.Home(pages.HomeView{Today: today, Summary: summary, Sentence: sentence, SentenceOpen: true}))
	_, html, found := strings.Cut(html, `id="main"`)
	assert.True(t, found)

	for _, s := range []string{"13 things", "wash", "Navy Check Suit", "left the wardrobe", `href="/wardrobe?due=1"`, `href="/wardrobe?notworn=1"`} {
		assert.Equal(t, 1, strings.Count(html, s), s)
	}
}
