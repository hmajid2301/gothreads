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

func TestUnitTodayCardSentence(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())
	entryID := uuid.Must(uuid.NewV7())
	bomber := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Rust Bomber Jacket", Category: "Outerwear", Color: "Orange", ImageURL: "/images/bomber.png"}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee", Category: "Tops"}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark Jeans", Category: "Bottoms"}
	seven := make([]service.Item, 7)
	for i := range seven {
		seven[i] = service.Item{ID: uuid.Must(uuid.NewV7()), Name: string(rune('A' + i)), Category: "Accessories"}
	}
	weather := service.WeatherReport{
		Location: &service.Location{Name: "London, England", Latitude: 51.5},
		Weather:  &service.Weather{Code: 3, TempMin: 11.6, TempMax: 14.2},
	}
	day := func(status service.OutfitDayStatus, items ...service.Item) *service.OutfitDay {
		return &service.OutfitDay{ID: entryID, Day: today, OutfitID: outfitID, OutfitName: "City Commute", Status: status, Items: items}
	}
	view := func(d *service.OutfitDay, report service.WeatherReport) pages.HomeView {
		return pages.HomeView{
			Today: today, Day: d, WornCount: 3, HasOutfits: true, Weather: report,
			Sentence: service.BuildHomeSentence(service.HomeSentenceInput{Today: today, Weather: report, Day: d, HasOutfits: true}),
		}
	}
	chip := func(item service.Item) string {
		return fmt.Sprintf(`hx-get="/calendar/entries/%s/swap?date=2026-12-25&amp;item=%s"`, entryID, item.ID)
	}
	surprise := `hx-post="/calendar/days/2026-12-25/surprise"`
	undo := fmt.Sprintf(`hx-delete="/calendar/days/2026-12-25/entries/%s/worn"`, entryID)

	tests := []struct {
		name    string
		view    pages.HomeView
		want    []string
		missing []string
	}{
		{
			name: "worn today reads as one sentence beside the collage",
			view: view(day(service.OutfitDayWorn, bomber, tee, jeans), weather),
			want: []string{
				"It&#39;s", "☁️ 12–14°C", "and grey out.", "Today you&#39;re", `wearing</span> your`,
				chip(bomber), chip(tee), chip(jeans), fmt.Sprintf(`id="swap-chip-%s"`, bomber.ID), `data-day-editor-fallback="today-card"`,
				`aria-label="Swap Rust Bomber Jacket"`, `title="Rust Bomber Jacket"`,
				"rust bomber jacket</span></button>, ", "white crew tee</span></button> and ", "dark jeans</span></button>.",
				`src="/images/bomber.png?w=480"`, "bg-cat-outerwear text-ink", "bg-cat-tops text-ink",
				fmt.Sprintf(`href="/outfits/%s"`, outfitID), ">City Commute</a>", "Worn 3×",
				"Change outfit", `id="home-today-change"`, `hx-get="/calendar/days/2026-12-25/edit"`, `hx-target="#day-editor"`,
				surprise, "Surprise me", "What threads sends",
				"Undo log", undo,
			},
			missing: []string{"Log as worn", "Mark as worn", "you&#39;ve planned", "Swap a piece", "swapping", "Reset to outfit", "Worn today ✓", "Planned today"},
		},
		{
			name: "planned today offers to log it",
			view: view(day(service.OutfitDayPlanned, bomber, tee), service.WeatherReport{}),
			want: []string{
				"Today you&#39;ve", `planned</span> your`, chip(bomber),
				"✓ Log as worn", `hx-post="/calendar/days/2026-12-25/worn"`, "Change outfit", surprise,
			},
			missing: []string{"Undo log", undo, "It&#39;s", "wearing</span>"},
		},
		{
			name: "pieces past the fifth stay swappable behind a more toggle",
			view: view(day(service.OutfitDayPlanned, seven...), service.WeatherReport{}),
			want: []string{
				chip(seven[0]), chip(seven[4]), chip(seven[5]), chip(seven[6]),
				"e</span></button> and ", `aria-expanded="false"`, `:aria-expanded="more.toString()"`, ">2 more</button>",
				`</button><span id="sentence-more-pieces" x-show="more" x-cloak> (<button`, "f</span></button> and ", "g</span></button>)</span></span>.",
			},
			missing: []string{":class"},
		},
		{
			name:    "an entry without pieces names the outfit",
			view:    view(day(service.OutfitDayPlanned), service.WeatherReport{}),
			want:    []string{"Today you&#39;ve", "City Commute", "Change outfit"},
			missing: []string{"/swap?"},
		},
		{
			name: "nothing planned invites a pick",
			view: pages.HomeView{
				Today: today, HasOutfits: true, Weather: weather,
				Sentence: service.BuildHomeSentence(service.HomeSentenceInput{Today: today, Weather: weather, HasOutfits: true}),
			},
			want:    []string{"☁️ 12–14°C", "Nothing&#39;s planned for today yet.", "Pick an outfit", surprise, "Surprise me"},
			missing: []string{"Change outfit", "Log as worn", "Undo log", "/swap?", "Suggest an outfit for today"},
		},
		{
			name: "no outfits points to the builder",
			view: pages.HomeView{
				Today:    today,
				Sentence: service.BuildHomeSentence(service.HomeSentenceInput{Today: today}),
			},
			want:    []string{`href="/outfits/new"`, "Build your first one"},
			missing: []string{"Surprise me", "Pick an outfit", "Change outfit"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.TodayCard(tt.view))

			for _, s := range append([]string{
				`id="today-card"`, `hx-get="/"`, `hx-select="#today-card"`, `hx-swap="outerHTML"`,
				`hx-trigger="calendar-day-changed from:body"`, `hx-disinherit="*"`,
			}, tt.want...) {
				assert.Contains(t, html, s)
			}
			for _, s := range append([]string{`id="home-sentence"`, "Hey threads", `id="ask-answer"`, "wash", "left the wardrobe", "/wardrobe?"}, tt.missing...) {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitDaySentence(t *testing.T) {
	t.Parallel()

	today := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Sage Tee", Category: "Tops"}
	snow := service.WeatherReport{Weather: &service.Weather{Code: 71, TempMin: -1, TempMax: 3}}
	entry := func(on time.Time, status service.OutfitDayStatus) *service.OutfitDay {
		return &service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: on, OutfitName: "Lusekofte", Status: status, Items: []service.Item{tee}}
	}

	tests := []struct {
		name    string
		on      time.Time
		day     *service.OutfitDay
		weather service.WeatherReport
		want    []string
		missing []string
	}{
		{
			name: "tomorrow names the day once", on: today.AddDate(0, 0, 1), day: entry(today.AddDate(0, 0, 1), service.OutfitDayPlanned), weather: snow,
			want: []string{"Tomorrow it&#39;ll be", "and snowy", "You&#39;ve", `planned</span> your`, "swap?date=2027-01-03"}, missing: []string{"Tomorrow you"},
		},
		{name: "later this week uses the weekday", on: today.AddDate(0, 0, 4), day: entry(today.AddDate(0, 0, 4), service.OutfitDayPlanned), want: []string{"On Wednesday you&#39;ve", `planned</span>`}},
		{name: "a logged past day", on: today.AddDate(0, 0, -2), day: entry(today.AddDate(0, 0, -2), service.OutfitDayWorn), want: []string{"On Thursday you", `wore</span> your`}},
		{name: "yesterday's plan that was never logged", on: today.AddDate(0, 0, -1), day: entry(today.AddDate(0, 0, -1), service.OutfitDayPlanned), want: []string{"Yesterday you&#39;d", `planned</span>`}},
		{name: "far days use the date", on: today.AddDate(0, 0, 12), day: entry(today.AddDate(0, 0, 12), service.OutfitDayPlanned), want: []string{"On 14 January you&#39;ve"}},
		{name: "an empty future day", on: today.AddDate(0, 0, 5), want: []string{"Nothing&#39;s planned for Thursday yet."}},
		{name: "an empty past day", on: today.AddDate(0, 0, -1), want: []string{"Nothing logged for yesterday."}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := service.BuildHomeSentence(service.HomeSentenceInput{Today: today, On: tt.on, Weather: tt.weather, Day: tt.day, HasOutfits: true})

			html := render(t, pages.DaySentence(s))

			for _, want := range tt.want {
				assert.Contains(t, html, want)
			}
			for _, missing := range tt.missing {
				assert.NotContains(t, html, missing)
			}
		})
	}
}

func TestUnitHomeSaysItOnce(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee", Category: "Tops"}
	day := &service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitName: "Market Run", Status: service.OutfitDayWorn, Items: []service.Item{tee}}
	report := service.WeatherReport{
		Location: &service.Location{Name: "London", Latitude: 51.5},
		Weather:  &service.Weather{Code: 61, TempMin: 6.8, TempMax: 9.9, PrecipChance: 45},
	}
	summary := service.HomeSummary{
		Repairs: &service.SummaryRepairs{Open: []service.Repair{{ID: uuid.Must(uuid.NewV7()), ItemName: "Navy Check Suit", DoneBy: "Tailor Joe"}}},
		Laundry: &service.SummaryLaundry{Count: 13, Example: service.Item{Name: "Brown Work Boots"}},
		Idle:    &service.SummaryIdle{Count: 5, Examples: []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Grey Runners"}}},
	}
	work := []service.OutfitDay{{Day: today.AddDate(0, 0, 2), Occasions: []service.Occasion{{Name: "Work"}}}}
	sentence := service.BuildHomeSentence(service.HomeSentenceInput{Today: today, Weather: report, Day: day, HasOutfits: true, Upcoming: work})

	html := render(t, pages.Home(pages.HomeView{
		Today: today, Day: day, HasOutfits: true, Weather: report, Week: service.WeekOf(today, []service.OutfitDay{*day}),
		Summary: summary, Sentence: sentence,
	}))
	_, html, found := strings.Cut(html, `id="main"`)
	assert.True(t, found)

	for _, s := range []string{
		"13 things", "wash", "Navy Check Suit", "left the wardrobe", `href="/wardrobe?due=1"`, `href="/wardrobe?notworn=1"`,
		fmt.Sprintf("id=\"swap-chip-%s\"", tee.ID), "Change outfit", "Surprise me</span>", "7–10°", `id="ask-answer"`, "data-prompt=",
	} {
		assert.Equal(t, 1, strings.Count(html, s), s)
	}
	for _, s := range []string{`id="home-sentence"`, `id="weather-sticker"`, "Swap a piece", "Today&#39;s pieces", "Hey threads"} {
		assert.NotContains(t, html, s)
	}
}
