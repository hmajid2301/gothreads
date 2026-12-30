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
	planned := &service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitName: "Market Run", Status: service.OutfitDayPlanned}

	tests := []struct {
		name    string
		day     *service.OutfitDay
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
			want:    []string{"Fri 11 Dec", "Friday 11 December", "London", "🌧️ 7–10°C", "and wet out.", `href="/settings"`},
			missing: []string{"England", "United Kingdom", `id="weather-sticker"`, "chance of rain"},
		},
		{
			name: "imperial summary and sticker",
			weather: service.WeatherReport{
				Location: london,
				Weather:  &service.Weather{Code: 61, TempMin: 7, TempMax: 10, PrecipChance: 45, Units: service.UnitsImperial},
				Units:    service.UnitsImperial,
			},
			want:    []string{"🌧️ 45–50°F"},
			missing: []string{"°C", "7–10°"},
		},
		{
			name:    "no location asks for one",
			day:     planned,
			weather: service.WeatherReport{},
			want:    []string{"Friday 11 December", "Set your location", `href="/settings"`},
			missing: []string{"°C", "Dress me?"},
		},
		{
			name:    "no location with nothing planned asks to be dressed first",
			weather: service.WeatherReport{},
			want:    []string{"Friday 11 December", "Dress me?"},
			missing: []string{"°C", "Set your location"},
		},
		{
			name:    "location without forecast",
			day:     planned,
			weather: service.WeatherReport{Location: london},
			want:    []string{"Friday 11 December", "London"},
			missing: []string{"°C", "No forecast", "Set your location"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			sentence := service.BuildHomeSentence(service.HomeSentenceInput{Today: today, Weather: tt.weather, Day: tt.day, HasOutfits: true})
			html := render(t, pages.Home(pages.HomeView{Today: today, Weather: tt.weather, Day: tt.day, HasOutfits: true, Sentence: sentence}))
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

func TestUnitHomeAvatar(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee", Category: "Tops"}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark Straight Jeans", Category: "Bottoms"}
	planned := &service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitName: "Market Run", Status: service.OutfitDayPlanned, Items: []service.Item{tee, jeans}}
	rain := service.WeatherReport{
		Location: &service.Location{Name: "London", Latitude: 51.5},
		Weather:  &service.Weather{Code: 61, TempMin: 6.8, TempMax: 9.9, PrecipChance: 80},
		Hours: []service.HourWeather{
			{Time: today.Add(8 * time.Hour), Code: 3, Temp: 8},
			{Time: today.Add(12 * time.Hour), Code: 61, Temp: 9, PrecipChance: 80},
		},
	}
	nothingPlanned := service.HomeSentence{Outfit: service.SentenceOutfit{State: service.SentenceNothingPlanned}}
	noOutfits := service.HomeSentence{Outfit: service.SentenceOutfit{State: service.SentenceNoOutfits}}

	tests := []struct {
		name    string
		view    pages.HomeView
		want    []string
		missing []string
	}{
		{
			name: "dressed in today's outfit",
			view: pages.HomeView{Today: today, Day: planned, Weather: service.WeatherReport{Location: rain.Location}},
			want: []string{
				`aria-label="Your gopher wearing today&#39;s outfit: White Crew Tee and Dark Straight Jeans."`,
				"text-swatch-white",
			},
			missing: []string{"Dress me?", "Rain from", "-hanger-tag", "Set your location"},
		},
		{
			name: "dressed without a location links to settings",
			view: pages.HomeView{Today: today, Day: planned},
			want: []string{
				`aria-label="Your gopher wearing today&#39;s outfit: White Crew Tee and Dark Straight Jeans."`,
				`<a id="home-avatar-location" href="/settings" class="bg-highlight`, "Set your location",
			},
			missing: []string{"Dress me?", "Rain from"},
		},
		{
			name: "rain turn later today",
			view: pages.HomeView{Today: today, Now: today.Add(9 * time.Hour), Day: planned, Weather: rain},
			want: []string{
				`aria-label="Your gopher under an umbrella, wearing today&#39;s outfit: White Crew Tee and Dark Straight Jeans. Rain, up to 10°. Rain from 12pm."`,
				`<span aria-hidden="true" class="bg-highlight`, "-umbrella", "☂️ Rain from 12pm", "☂️ 12pm",
			},
			missing: []string{"Dress me?", "Set your location"},
		},
		{
			name: "nothing planned asks to be dressed",
			view: pages.HomeView{Today: today, Now: today.Add(9 * time.Hour), Weather: rain, Sentence: nothingPlanned},
			want: []string{
				`aria-label="Your gopher holding an empty hanger: nothing planned for today yet. Rain, up to 10°."`,
				"-hanger-tag", `id="home-avatar-dress"`, `hx-get="/calendar/days/2026-12-28/edit"`, `hx-target="#day-editor"`,
				`hx-sync="#day-editor:replace"`, `data-day-editor-fallback="today-card"`, "Dress me?",
			},
			missing: []string{"Rain from", "-umbrella", "Make an outfit?"},
		},
		{
			name: "no outfits asks for one",
			view: pages.HomeView{Today: today, Now: today.Add(9 * time.Hour), Sentence: noOutfits},
			want: []string{
				`aria-label="Your gopher holding an empty hanger: nothing planned for today yet."`,
				`<a id="home-avatar-make-outfit" href="/outfits/new" class="bg-primary`, "Make an outfit?",
			},
			missing: []string{"Dress me?", "Set your location", `id="home-avatar-dress"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.HomeAvatar(tt.view))

			for _, s := range append([]string{
				`<figure id="home-avatar" hx-get="/" hx-select="#home-avatar" hx-swap="outerHTML" hx-trigger="calendar-day-changed from:body" hx-disinherit="*"`,
				`<div aria-hidden="true" class="flex h-28 items-end sm:h-56">`,
			}, tt.want...) {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			assert.Equal(t, 1, strings.Count(html, "aria-label=\"Your gopher"))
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

	html := render(t, pages.Home(pages.HomeView{Today: today, HasOutfits: true, Alternatives: alternatives, Sentence: nothingPlanned(today)}))

	for _, s := range []string{
		"Or change to", "Rain Day", "Has boots, for rain", "City Commute", "Never worn",
		`src="/images/coat.png?w=480"`, `src="/images/commute.png?w=480"`,
		`aria-label="Outfit alternatives"`,
		`hx-put="/calendar/days/2026-12-11"`,
		fmt.Sprintf(`hx-vals="{&#34;outfit_id&#34;:&#34;%s&#34;,&#34;source&#34;:&#34;alternative&#34;}"`, boots.ID),
		fmt.Sprintf(`hx-vals="{&#34;outfit_id&#34;:&#34;%s&#34;,&#34;source&#34;:&#34;alternative&#34;}"`, never.ID),
	} {
		assert.Contains(t, html, s)
	}
	assert.NotContains(t, html, "$dispatch('add-toast'")
}

func TestUnitHomeEmptyAlternatives(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	html := render(t, pages.Home(pages.HomeView{Today: today, HasOutfits: true, Sentence: nothingPlanned(today)}))

	assert.NotContains(t, html, "Or change to")
	assert.NotContains(t, html, `aria-label="Outfit alternatives"`)
	assert.NotContains(t, html, "Build your first outfit")
	assert.NotContains(t, html, "Suggest an outfit for today")
	assert.Contains(t, html, `hx-post="/calendar/days/2026-12-11/surprise"`)
	assert.Contains(t, html, "Surprise me")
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
			name:    "outfit layer hints per hour",
			view:    pages.HomeView{Today: today, Day: worn, Weather: service.WeatherReport{Hours: hours}},
			want:    []string{`aria-label="Hourly forecast"`, "Through the day", "8am", "10°", "jacket on", "6pm", "rain likely"},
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

func nothingPlanned(today time.Time) service.HomeSentence {
	return service.BuildHomeSentence(service.HomeSentenceInput{Today: today, HasOutfits: true})
}
