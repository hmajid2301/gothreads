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

func TestUnitHomeSentence(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())
	entryID := uuid.Must(uuid.NewV7())
	bomber := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Rust Bomber Jacket", Color: "Orange", ImageURL: "/images/bomber.png"}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee", Category: "Tops"}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Dark Jeans"}
	pieces := []service.SentencePiece{{Item: bomber, Label: "rust bomber jacket"}, {Item: tee, Label: "white crew tee"}, {Item: jeans, Label: "dark jeans"}}
	weather := &service.SentenceWeather{Chip: "☁️ 12–14°C", Phrase: "grey out"}
	wash := &service.SentenceWash{Piece: service.SentencePiece{Item: tee, Label: "white crew tee"}}
	notWorn := &service.SentenceNotWorn{Count: 32, Examples: []service.SentencePiece{{Item: bomber, Label: "rust bomber jacket"}, {Item: jeans, Label: "dark jeans"}}}

	tests := []struct {
		name     string
		sentence service.HomeSentence
		open     bool
		want     []string
		missing  []string
	}{
		{
			name: "worn today reads as one sentence",
			open: true,
			sentence: service.HomeSentence{
				Today: today, Location: "London", Weather: weather,
				Outfit:  service.SentenceOutfit{State: service.SentenceWorn, EntryID: entryID, OutfitID: outfitID, Name: "City Commute", Pieces: pieces},
				Wash:    wash,
				NotWorn: notWorn,
			},
			want: []string{
				"Friday 25 December · London", "It&#39;s", "☁️ 12–14°C", "and grey out.",
				"Today you&#39;re", `wearing</span> your`,
				fmt.Sprintf(`hx-get="/calendar/entries/%s/swap?date=2026-12-25&amp;item=%s"`, entryID, bomber.ID),
				fmt.Sprintf(`id="sentence-swap-chip-%s"`, bomber.ID), `data-day-editor-fallback="home-sentence"`,
				`aria-label="Swap Rust Bomber Jacket"`, `title="Rust Bomber Jacket"`, "rust bomber jacket</span></button>, ",
				"white crew tee</span></button> and ", "dark jeans</span></button>.",
				fmt.Sprintf(`href="/items/%s"`, jeans.ID), `@click="swapping = !swapping"`, "Tap a piece to swap it for today.",
				`src="/images/bomber.png?w=480"`, "bg-secondary text-ink", "bg-cat-tops text-ink", "bg-swatch-orange",
				"↻ Swap a piece", "Change outfit", "✨ Surprise me", `hx-post="/calendar/days/2026-12-25/surprise"`,
				`hx-get="/calendar/days/2026-12-25/edit"`, `hx-target="#day-editor"`,
				"needs a wash", `href="/wardrobe?notworn=1"`, "32 things</a> haven&#39;t left the wardrobe in a month, like your",
				"Hey threads,", `href="/ask"`, `aria-label="Ask threads"`,
			},
			missing: []string{"you&#39;ve planned", "Nothing&#39;s planned", "bg-swatch-soft-"},
		},
		{
			name: "planned today says planned",
			open: true,
			sentence: service.HomeSentence{
				Today:  today,
				Outfit: service.SentenceOutfit{State: service.SentencePlanned, EntryID: entryID, OutfitID: outfitID, Name: "City Commute", Pieces: pieces[:1], More: 3},
			},
			want:    []string{"Today you&#39;ve", `planned</span> your`, "rust bomber jacket</span></button> and 3 more."},
			missing: []string{"wearing</span>", "It&#39;s", " · "},
		},
		{
			name: "an entry without pieces names the outfit",
			open: true,
			sentence: service.HomeSentence{
				Today:  today,
				Outfit: service.SentenceOutfit{State: service.SentencePlanned, OutfitID: outfitID, Name: "Gig Night"},
			},
			want:    []string{fmt.Sprintf(`href="/outfits/%s"`, outfitID), ">Gig Night</a>.", "Change outfit"},
			missing: []string{"↻ Swap a piece"},
		},
		{
			name:     "nothing planned invites a pick",
			open:     true,
			sentence: service.HomeSentence{Today: today, Outfit: service.SentenceOutfit{State: service.SentenceNothingPlanned}},
			want:     []string{"Nothing&#39;s planned for today yet.", "Pick an outfit", "✨ Surprise me"},
			missing:  []string{"↻ Swap a piece", "Change outfit", "needs a wash", "haven&#39;t left"},
		},
		{
			name:     "no outfits points to the builder",
			open:     true,
			sentence: service.HomeSentence{Today: today, Outfit: service.SentenceOutfit{State: service.SentenceNoOutfits}},
			want:     []string{`href="/outfits/new"`, "Build your first one"},
			missing:  []string{"✨ Surprise me", "Pick an outfit"},
		},
		{
			name: "wash with others and a single not worn item",
			open: true,
			sentence: service.HomeSentence{
				Today:   today,
				Outfit:  service.SentenceOutfit{State: service.SentenceNothingPlanned},
				Wash:    &service.SentenceWash{Piece: wash.Piece, Others: 2},
				NotWorn: &service.SentenceNotWorn{Count: 1, Examples: notWorn.Examples[:1]},
			},
			want: []string{"and 2 others", "need a wash", "1 thing</a> hasn&#39;t left the wardrobe in a month: your"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.HomeSentence(tt.sentence, tt.open))

			for _, s := range append([]string{
				`id="home-sentence"`, `hx-get="/"`, `hx-select="#home-sentence"`, `hx-swap="outerHTML"`,
				`hx-trigger="calendar-day-changed from:body"`, `hx-disinherit="*"`,
				`hx-post="/settings/home-sentence"`, `hx-include="#home-sentence-open"`, `hx-target="#home-sentence-open"`,
				`id="home-sentence-open"`,
			}, tt.want...) {
				assert.Contains(t, html, s)
			}
			for _, s := range append([]string{`id="home-today-change"`, `id="ask-answer"`, `hx-post="/outfits/suggest"`}, tt.missing...) {
				assert.NotContains(t, html, s)
			}
			assert.Equal(t, 1, strings.Count(html, "<p "), "the Sentence is one paragraph")
		})
	}
}

func TestUnitHomeSentenceOpenState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		open      bool
		wantOpen  bool
		wantValue string
	}{
		{name: "open posts close next", open: true, wantOpen: true, wantValue: `value="false"`},
		{name: "closed posts open next", open: false, wantValue: `value="true"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.HomeSentence(service.HomeSentence{}, tt.open))

			assert.Equal(t, tt.wantOpen, strings.Contains(html, `<details class="group" open>`))
			assert.Contains(t, html, tt.wantValue)
		})
	}
}

func TestUnitHomeShowsSentenceBelowWeek(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	html := render(t, pages.Home(pages.HomeView{
		Today:        today,
		Week:         service.WeekOf(today, nil),
		Sentence:     service.HomeSentence{Today: today},
		SentenceOpen: true,
	}))

	week := strings.Index(html, `id="home-week"`)
	sentence := strings.Index(html, `id="home-sentence"`)
	assert.Positive(t, week)
	assert.Greater(t, sentence, week)
	assert.Contains(t, html, `id="today-card"`)
	assert.Equal(t, 1, strings.Count(html, `id="ask-answer"`))
}
