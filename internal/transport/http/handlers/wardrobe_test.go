package handlers_test

import (
	"cmp"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	servicemocks "gothreads/internal/service/mocks"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitWardrobeHandler_ShowHome(t *testing.T) {
	t.Parallel()

	today := todayUTC()
	cutoff := today.AddDate(0, 0, -service.NotWornDays)
	userID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	planned := &service.OutfitDay{Day: today, OutfitID: outfitID, OutfitName: "City Commute", Status: service.OutfitDayPlanned}
	wornDay := &service.OutfitDay{Day: today, OutfitID: outfitID, OutfitName: "City Commute", Status: service.OutfitDayWorn}
	tee, jeans, chinos := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee"}, service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Jeans"}, service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chinos"}
	swapped := &service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today, OutfitID: outfitID, OutfitName: "City Commute", Status: service.OutfitDayPlanned, Swapped: true, Items: []service.Item{tee, chinos}}
	dirty := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 3}}
	draft := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Imported Jacket", Category: "Outerwear", IsDraft: true}
	unworn := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Rain Coat", Category: "Outerwear"}
	london := &service.Location{Name: "London, England, United Kingdom", Latitude: 51.5}
	rainy := service.WeatherReport{
		Location: london,
		Weather:  &service.Weather{Code: 61, TempMin: 6, TempMax: 10, PrecipChance: 45},
	}
	rainOutfit := service.Outfit{
		ID:    uuid.Must(uuid.NewV7()),
		Name:  "Raincoat Look",
		Items: []service.Item{{Name: "Raincoat", Category: "Outerwear"}},
	}
	rainCandidates := []service.Outfit{
		{ID: uuid.Must(uuid.NewV7()), Name: "Never", Items: []service.Item{{Name: "Tee", Category: "Tops"}}},
		{ID: uuid.Must(uuid.NewV7()), Name: "Old A", LastWorn: today.AddDate(0, 0, -50)},
		{ID: uuid.Must(uuid.NewV7()), Name: "Old B", LastWorn: today.AddDate(0, 0, -40)},
		{ID: uuid.Must(uuid.NewV7()), Name: "Old C", LastWorn: today.AddDate(0, 0, -30)},
		{ID: uuid.Must(uuid.NewV7()), Name: "Boots", LastWorn: today.AddDate(0, 0, -20), Items: []service.Item{{Name: "Desert Boots", Category: "Shoes"}}},
	}
	drafts9 := make([]service.Item, 9)
	for i := range drafts9 {
		drafts9[i] = service.Item{ID: uuid.Must(uuid.NewV7()), Name: fmt.Sprintf("Draft %d", i), IsDraft: true}
	}

	tests := []struct {
		name       string
		setup      func(m wardrobeMocks)
		wantStatus int
		want       []string
		missing    []string
	}{
		{
			name: "needs you rows show only non-zero counts and link to filters",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{dirty, draft, unworn}, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(false, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(map[uuid.UUID]time.Time{
					dirty.ID: today,
					draft.ID: today,
				}, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				`id="needs-you"`, "1 thing</b> needs a wash: your Oxford Shirt", `href="/wardrobe?due=1"`,
				"1 draft</b> to finish", `href="/wardrobe?filter=drafts"`,
				"1 thing</b> hasn&#39;t left the wardrobe in a month", fmt.Sprintf(`href="/outfits/new?items=%s"`, unworn.ID),
			},
			missing: []string{"Recent Items", "Quick Actions", "Due for a wash", "Not worn in 30+ days"},
		},
		{
			name: "no weather location renders the page with an empty season",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return([]service.Outfit{
					{ID: outfitID, Name: "City Commute", LastWorn: today.AddDate(0, 0, -44)},
				}, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				`What are you <span class="mark-highlight px-1">wearing</span> today?`, `id="today-card"`, "Or change to", "City Commute", "Last worn 44 days ago",
			},
			missing: []string{"°C"},
		},
		{
			name: "empty wardrobe hides alternatives and chips",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(false, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Build your first outfit", `href="/outfits/new"`, `What are you <span class="mark-highlight px-1">wearing</span> today?`},
			missing: []string{
				"Or change to", "Suggest an outfit for today",
				"to wash", `href="/wardrobe?filter=drafts"`, `href="/wardrobe?notworn=1"`,
			},
		},
		{
			name: "worn today shows worn state and count",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return([]service.OutfitDay{*wornDay}, nil)
				m.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "City Commute", WornCount: 3}, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				"Worn today ✓", "Worn 3×", "City Commute", "Change outfit",
				fmt.Sprintf(`hx-get="/calendar/days/%s/edit"`, today.Format(time.DateOnly)),
			},
			missing: []string{"Mark as worn", "Planned today"},
		},
		{
			name: "planned today shows planned state and mark as worn",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return([]service.OutfitDay{*planned}, nil)
				m.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "City Commute", WornCount: 1}, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				"Planned today", "Mark as worn", "Worn 1×",
				fmt.Sprintf(`hx-post="/calendar/days/%s/worn"`, today.Format(time.DateOnly)),
			},
			missing: []string{"Worn today ✓"},
		},
		{
			name: "swapped today resets to the outfit's own pieces",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return([]service.OutfitDay{*swapped}, nil)
				m.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "City Commute", Items: []service.Item{tee, jeans}}, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				">swapped<", "Reset to outfit", `title="Chinos"`, "↻ Swap a piece",
				fmt.Sprintf(`&#34;item_ids&#34;:[&#34;%s&#34;,&#34;%s&#34;]`, tee.ID, jeans.ID),
			},
		},
		{
			name: "weather location sets season and rain promotes an alternative",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(rainy, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: service.CurrentSeason(today, london.Latitude), Limit: 20, Day: today}).
					Return([]service.Outfit{rainOutfit}, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want: []string{
				"London", "Rain, 6–10°C, 45% chance of rain.", `id="weather-sticker"`,
				"Or change to", "Raincoat Look", "Has an outer layer, for rain",
			},
			missing: []string{"England", "United Kingdom"},
		},
		{
			name: "weather error falls back to the question",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(false, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, assert.AnError)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{`What are you <span class="mark-highlight px-1">wearing</span> today?`},
			missing:    []string{"°C"},
		},
		{
			name: "not worn list error still renders the page",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, assert.AnError)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{`id="today-card"`, "✨ Suggest an outfit for today"},
			missing:    []string{"Or change to"},
		},
		{
			name: "get outfit error shows zero worn count",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return([]service.OutfitDay{*wornDay}, nil)
				m.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{}, assert.AnError)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Worn today ✓", "Worn 0×", "City Commute"},
		},
		{
			name: "outfit check error still renders the empty state",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(false, assert.AnError)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Build your first outfit"},
		},
		{
			name: "calendar errors still render the page",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{`id="today-card"`, "Suggest an outfit for today"},
			missing:    []string{"Mark as worn"},
		},
		{
			name: "last worn error hides the not worn chip",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{unworn}, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(false, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusOK,
			want:       []string{`id="today-card"`},
			missing:    []string{`href="/wardrobe?notworn=1"`},
		},
		{
			name: "rain promotes a rain-ready candidate ranked past the first three",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{
					Weather: &service.Weather{PrecipChance: 45},
				}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(rainCandidates, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"Or change to", "Boots", "Has boots, for rain"},
		},
		{
			name: "drafts row counts all drafts and pluralises",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(drafts9, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(false, nil)
				m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				m.outfits.EXPECT().ListNotWornLately(mock.Anything, service.NotWornLatelyInput{Cutoff: cutoff, Season: "", Limit: 20, Day: today}).Return(nil, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			want:       []string{"9 drafts</b> to finish", `href="/wardrobe?filter=drafts"`},
			missing:    []string{"1 draft</b>", "8 drafts</b>", "need a wash"},
		},
		{
			name: "item list error is a 500",
			setup: func(m wardrobeMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := setupWardrobeHandler(t)
			tt.setup(m)

			req := authedRequest(t, http.MethodGet, "/", nil, userID)
			w := httptest.NewRecorder()
			handler.ShowHome(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitWardrobeHandler_ShowHomeSentence(t *testing.T) {
	t.Parallel()

	today := todayUTC()
	userID := uuid.Must(uuid.NewV7())
	longAgo := today.AddDate(-1, 0, 0)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Grey Tee", CreatedAt: longAgo, Laundry: service.Laundry{WearsSinceWash: 4, Threshold: 3}}
	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Wool Coat", CreatedAt: longAgo}
	day := service.OutfitDay{Day: today, OutfitID: uuid.Must(uuid.NewV7()), OutfitName: "City Commute", Status: service.OutfitDayWorn, Items: []service.Item{tee}}

	tests := []struct {
		name     string
		open     bool
		prefsErr error
		lastErr  error
		want     []string
		missing  []string
	}{
		{
			name: "open sentence leaves the chores to Needs you",
			open: true,
			want: []string{
				`id="home-sentence"`, `<details class="group" open>`, `value="false"`,
				"Today you&#39;re", "grey tee</span></button>",
				`id="needs-you"`, "1 thing</b> needs a wash: your Grey Tee", "1 thing</b> hasn&#39;t left the wardrobe in a month", "Wool Coat",
			},
			missing: []string{"wool coat</span></a>", "1 thing</a>"},
		},
		{
			name:    "closed renders closed",
			want:    []string{`<details class="group">`, `value="true"`},
			missing: []string{`<details class="group" open>`},
		},
		{
			name:     "a settings error falls back to open",
			prefsErr: assert.AnError,
			want:     []string{`<details class="group" open>`},
		},
		{
			name:    "a last worn error drops the idle row",
			open:    true,
			lastErr: assert.AnError,
			want:    []string{"needs a wash: your Grey Tee"},
			missing: []string{"hasn&#39;t left the wardrobe"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := wardrobeMocks{
				items:    mocks.NewMockItemService(t),
				outfits:  mocks.NewMockOutfitService(t),
				calendar: mocks.NewMockCalendarService(t),
				lastWorn: mocks.NewMockLastWornLister(t),
				weather:  servicemocks.NewMockTodayWeather(t),
			}
			prefs := mocks.NewMockHomeSentencePrefs(t)
			handler := handlers.NewWardrobeHandler(handlers.NewWardrobeHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Service: m.items, Outfits: m.outfits,
				Calendar: m.calendar, LastWorn: m.lastWorn, Weather: m.weather, HomePrefs: prefs,
			})
			m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{tee, coat}, nil)
			m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
			m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
			m.outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything).Return(nil, nil)
			m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return([]service.OutfitDay{day}, nil)
			m.calendar.EXPECT().PastPlans(mock.Anything, today).Return(nil, nil)
			m.outfits.EXPECT().GetOutfit(mock.Anything, day.OutfitID).Return(service.Outfit{}, nil)
			m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(map[uuid.UUID]time.Time{tee.ID: today}, tt.lastErr)
			prefs.EXPECT().HomeSentenceOpen(mock.Anything).Return(tt.open, tt.prefsErr)

			w := httptest.NewRecorder()
			handler.ShowHome(w, authedRequest(t, http.MethodGet, "/", nil, userID))

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitWardrobeHandler_ShowHomeAskSuggestion(t *testing.T) {
	t.Parallel()

	today := todayUTC()
	userID := uuid.Must(uuid.NewV7())
	work := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Work"}

	tests := []struct {
		name    string
		entries []service.OutfitDay
		want    []string
		missing []string
	}{
		{
			name:    "the next entry with an occasion becomes the one suggestion",
			entries: []service.OutfitDay{{Day: today.AddDate(0, 0, 1), OutfitName: "Office", Occasions: []service.Occasion{work}}},
			want:    []string{`data-prompt="What should I wear for Work tomorrow?"`, `placeholder="What should I wear to…"`},
		},
		{
			name:    "no upcoming occasion shows no suggestion",
			want:    []string{`placeholder="What should I wear to…"`},
			missing: []string{"data-prompt="},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := setupWardrobeHandler(t)
			m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil)
			m.outfits.EXPECT().HasOutfits(mock.Anything).Return(true, nil)
			m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
			m.outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything).Return(nil, nil)
			m.calendar.EXPECT().ListRange(mock.Anything, service.WeekStart(today), today.AddDate(0, 0, 14)).Return(tt.entries, nil)
			m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil)

			w := httptest.NewRecorder()
			handler.ShowHome(w, authedRequest(t, http.MethodGet, "/", nil, userID))

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestShowWardrobe(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	t.Run("shows wardrobe with items", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, _ := setupWardrobeTest(t)

		items := []service.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"},
		}
		itemSvc.EXPECT().ListItems(mock.Anything).Return(items, nil)
		itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{
			Category: map[string]int{"Tops": 1},
			Fit:      map[service.FitFilter]int{service.FitFilterGood: 3, service.FitFilterPoor: 1, service.FitFilterUnset: 5},
		}, nil)
		itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

		req := authedRequest(t, http.MethodGet, "/wardrobe", nil, userID)
		w := httptest.NewRecorder()

		handler.ShowWardrobe(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		body := w.Body.String()
		for _, s := range []string{
			"Shirt",
			">Wardrobe</h1>",
			`name="fit" value="good"`, `name="fit" value="poor"`, `name="fit" value="unset"`,
			`id="wardrobe-grid"`,
			`aria-label="Clothing category"`,
			`id="wardrobe-results"`,
			`href="/insights"`,
			`form="wardrobe-filters"`,
		} {
			assert.Contains(t, body, s)
		}
		assert.Contains(t, beforeWardrobeGrid(t, body), `name="q"`)
		assert.NotContains(t, body, `id="wardrobe-stats"`)
	})

	t.Run("shows the grid instead of stats", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name           string
			items          []service.Item
			want           []string
			missing        []string
			emptyStateCopy string
		}{
			{
				name:  "empty wardrobe hides the filter rail",
				items: []service.Item{},
				want:  []string{"0 items", "Upload First Item"},
				missing: []string{
					`name="category"`, `aria-label="Open filters"`, `id="wardrobe-stats"`, "Add prices to your items", "Avg cost / wear",
				},
				emptyStateCopy: "Your wardrobe is empty",
			},
			{
				name: "items from different categories appear together",
				items: []service.Item{
					{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"},
					{ID: uuid.Must(uuid.NewV7()), Name: "Boots", Category: "Shoes"},
				},
				want:    []string{`id="wardrobe-grid"`, "Tee", "Boots", "2 items"},
				missing: []string{`id="wardrobe-stats"`, "Avg cost / wear"},
			},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				handler, itemSvc, _ := setupWardrobeTest(t)
				itemSvc.EXPECT().ListItems(mock.Anything).Return(tt.items, nil)
				itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil)
				itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

				w := httptest.NewRecorder()
				handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe", nil, userID))

				require.Equal(t, http.StatusOK, w.Code)
				body := w.Body.String()
				for _, s := range tt.want {
					assert.Contains(t, body, s)
				}
				for _, s := range tt.missing {
					assert.NotContains(t, body, s)
				}
				if tt.emptyStateCopy != "" {
					assert.Contains(t, beforeWardrobeGrid(t, body), tt.emptyStateCopy)
				}
			})
		}
	})

	t.Run("returns 500 on service error", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, _ := setupWardrobeTest(t)

		itemSvc.EXPECT().ListItems(mock.Anything).Return(nil, assert.AnError)
		itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil).Maybe()
		itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil).Maybe()

		req := authedRequest(t, http.MethodGet, "/wardrobe", nil, userID)
		w := httptest.NewRecorder()

		handler.ShowWardrobe(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})

	t.Run("returns 500 on count error", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, _ := setupWardrobeTest(t)
		itemSvc.EXPECT().ListItems(mock.Anything).Return(nil, nil)
		itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, assert.AnError)
		itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil).Maybe()

		w := httptest.NewRecorder()
		handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe", nil, userID))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestUnitShowWardrobe_Archived(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	active := []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Active Tee", Category: "Tops", Price: &service.Money{Minor: 1000, Currency: "GBP"}}}
	archived := []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Old Coat", Category: "Outerwear", Archived: true, Price: &service.Money{Minor: 5000, Currency: "GBP"}}}
	sold := service.Item{
		ID: uuid.Must(uuid.NewV7()), Name: "Sold Jacket", Category: "Outerwear", Archived: true,
		Archive: service.ArchiveDetails{Destination: "sold", Amount: &service.Money{Minor: 3500, Currency: "GBP"}},
	}
	donated := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Donated Tee", Category: "Tops", Archived: true, Archive: service.ArchiveDetails{Destination: "donated", Why: "doesnt_fit"}}

	tests := []struct {
		name           string
		url            string
		archived       []service.Item
		search         *service.ItemFilter
		counts         map[string]int
		want           []string
		missing        []string
		gridMissing    []string
		emptyStateCopy string
	}{
		{
			name: "dest filter searches archived by destination", url: "/wardrobe?archived=1&dest=sold", archived: []service.Item{sold},
			search: &service.ItemFilter{Archived: true, Destination: "sold", Sort: service.ItemSortCategory}, counts: map[string]int{"sold": 1},
			want: []string{"Sold Jacket", "Sold · £35", "Went: Sold"},
		},
		{
			name: "none filter searches items without a destination", url: "/wardrobe?archived=1&dest=none",
			search: &service.ItemFilter{Archived: true, Destination: "none", Sort: service.ItemSortCategory},
			want:   []string{`name="dest" value="none" checked`},
		},
		{
			name: "unknown dest is ignored", url: "/wardrobe?archived=1&dest=eaten", archived: archived,
			missing: []string{"Went:"},
		},
		{
			name: "dest is ignored without archived", url: "/wardrobe?dest=sold",
			missing: []string{"Went:", `data-facet="dest"`},
		},
		{
			name: "destination chips show counts and hide zero counts", url: "/wardrobe?archived=1", archived: []service.Item{sold, donated, archived[0]},
			counts:      map[string]int{"sold": 1, "donated": 1, "none": 1},
			want:        []string{`data-facet="dest" open`, `name="dest" value="sold"`, `name="dest" value="donated"`, `name="dest" value="none"`, "Sold · £35", ">Donated</span>", ">No reason</span>"},
			missing:     []string{`name="dest" value="lost"`, `name="dest" value="recycled"`},
		},
		{
			name: "closet hides archived and links to them", url: "/wardrobe", archived: archived,
			want:        []string{"Active Tee", `>Wardrobe</h1>`, `href="/wardrobe?archived=1"`, "Archived (1) →"},
			missing:     []string{`id="wardrobe-stats"`, "60.00"},
			gridMissing: []string{"Old Coat"},
		},
		{
			name: "archived view lists only archived", url: "/wardrobe?archived=1", archived: archived,
			want:        []string{"Old Coat", ">Archived</h1>", `href="/wardrobe"`, "← Back to wardrobe"},
			missing:     []string{"My closet", `id="wardrobe-stats"`, "60.00"},
			gridMissing: []string{"Active Tee", "Wear it today"},
		},
		{
			name: "no archived items hides the chip", url: "/wardrobe",
			missing: []string{"Archived ("},
		},
		{
			name: "empty archived view", url: "/wardrobe?archived=1",
			want:           []string{"Nothing archived", "Back to closet"},
			emptyStateCopy: "Nothing archived",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, itemSvc, _ := setupWardrobeTest(t)
			isArchived := strings.Contains(tt.url, "archived=1")
			switch {
			case tt.search != nil:
				itemSvc.EXPECT().SearchItems(mock.Anything, *tt.search).Return(tt.archived, nil)
			case isArchived:
				itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(tt.archived, nil)
			default:
				itemSvc.EXPECT().ListItems(mock.Anything).Return(active, nil)
			}
			if isArchived {
				itemSvc.EXPECT().CountArchivedByDestination(mock.Anything).Return(tt.counts, nil)
			}
			itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{Archived: len(tt.archived)}, nil)
			itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			for _, s := range tt.want {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, body, s)
			}
			if tt.emptyStateCopy != "" {
				assert.Contains(t, beforeWardrobeGrid(t, body), tt.emptyStateCopy)
			}
			_, grid, ok := strings.Cut(body, `id="wardrobe-grid"`)
			require.True(t, ok)
			for _, s := range tt.gridMissing {
				assert.NotContains(t, grid, s)
			}
		})
	}
}

func TestUnitShowWardrobe_Filters(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	active := []service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Nike Tee", Category: "Tops", Laundry: service.Laundry{WearsSinceWash: 3, Threshold: 3}},
		{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms"},
	}
	match := []service.Item{active[0]}
	topsGroup := uuid.Must(uuid.NewV7())
	topsCopy := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee (copy)", Category: "Tops", GroupID: &topsGroup}
	topsAnchor := service.Item{ID: topsGroup, Name: "Tee", Category: "Tops", GroupID: &topsGroup}

	tests := []struct {
		name           string
		url            string
		wantFilter     service.ItemFilter
		results        []service.Item
		want           []string
		gridMissing    []string
		emptyStateCopy string
	}{
		{
			name:        "query params filter the grid",
			url:         "/wardrobe?q=+nike+&category=Tops&brand=Nike&color=Black&size=uk:9&material=Wool",
			wantFilter:  service.ItemFilter{Query: "nike", Category: "Tops", Brand: "Nike", Color: "Black", Size: &service.Size{System: service.SizeUK, Value: "9"}, Material: "Wool", Sort: service.ItemSortBest},
			results:     match,
			want:        []string{"Nike Tee", "1 item", `id="wardrobe-grid"`},
			gridMissing: []string{"Jeans"},
		},
		{
			name:       "malformed size is ignored",
			url:        "/wardrobe?size=garbage&q=nike",
			wantFilter: service.ItemFilter{Query: "nike", Sort: service.ItemSortBest},
			results:    active,
			want:       []string{"Nike Tee", "Jeans"},
		},
		{
			name:       "unknown size system is ignored",
			url:        "/wardrobe?size=foo:1&q=nike",
			wantFilter: service.ItemFilter{Query: "nike", Sort: service.ItemSortBest},
			results:    active,
			want:       []string{"Nike Tee", "Jeans"},
		},
		{
			name:       "empty size value is ignored",
			url:        "/wardrobe?size=uk:&q=nike",
			wantFilter: service.ItemFilter{Query: "nike", Sort: service.ItemSortBest},
			results:    active,
			want:       []string{"Nike Tee", "Jeans"},
		},
		{
			name:        "due filter keeps items due for a wash",
			url:         "/wardrobe?due=1",
			wantFilter:  service.ItemFilter{Due: true, Sort: service.ItemSortCategory},
			results:     active,
			want:        []string{"Due for a wash", "Nike Tee", "1 item", `name="due" value="1"`},
			gridMissing: []string{"Jeans"},
		},
		{
			name:        "copies group into a single tile with a count",
			url:         "/wardrobe?category=Tops",
			wantFilter:  service.ItemFilter{Category: "Tops", Sort: service.ItemSortCategory},
			results:     []service.Item{topsCopy, topsAnchor},
			want:        []string{"Tee", "×2"},
			gridMissing: []string{"Tee (copy)"},
		},
		{
			name:           "archived view searches archived items",
			url:            "/wardrobe?archived=1&q=coat",
			wantFilter:     service.ItemFilter{Query: "coat", Archived: true, Sort: service.ItemSortBest},
			results:        []service.Item{},
			want:           []string{"No pieces match", `href="/wardrobe?archived=1"`},
			emptyStateCopy: "No pieces match",
		},
		{
			name:       "swatch filter",
			url:        "/wardrobe?swatch=Light+blue",
			wantFilter: service.ItemFilter{Swatch: "Light blue", Sort: service.ItemSortCategory},
			results:    active,
			want:       []string{"Remove filter: Colour: Light blue"},
		},
		{
			name:       "formality filter",
			url:        "/wardrobe?formality=smart",
			wantFilter: service.ItemFilter{Formality: "smart", Sort: service.ItemSortCategory},
			results:    active,
			want:       []string{"Remove filter: Formality: Smart", `name="formality" value="smart" checked`, "Filters · 1"},
		},
		{
			name:       "formality not set filter",
			url:        "/wardrobe?formality=none",
			wantFilter: service.ItemFilter{Formality: "none", Sort: service.ItemSortCategory},
			results:    active,
			want:       []string{"Remove filter: Formality: Not set"},
		},
		{
			name:       "unknown formality is ignored",
			url:        "/wardrobe?formality=gala&q=nike",
			wantFilter: service.ItemFilter{Query: "nike", Sort: service.ItemSortBest},
			results:    active,
			want:       []string{"Nike Tee"},
		},
		{
			name:       "pattern filter",
			url:        "/wardrobe?pattern=check",
			wantFilter: service.ItemFilter{Pattern: "check", Sort: service.ItemSortCategory},
			results:    active,
			want:       []string{"Remove filter: Pattern: Check", "Filters · 1"},
		},
		{
			name:       "pattern not set filter",
			url:        "/wardrobe?pattern=none",
			wantFilter: service.ItemFilter{Pattern: "none", Sort: service.ItemSortCategory},
			results:    active,
			want:       []string{"Remove filter: Pattern: Not set", `name="pattern" value="none" checked`},
		},
		{
			name:       "unknown pattern is ignored",
			url:        "/wardrobe?pattern=spotted&q=nike",
			wantFilter: service.ItemFilter{Query: "nike", Sort: service.ItemSortBest},
			results:    active,
			want:       []string{"Nike Tee"},
		},
		{
			name:           "no results shows clear filters",
			url:            "/wardrobe?q=sandals",
			wantFilter:     service.ItemFilter{Query: "sandals", Sort: service.ItemSortBest},
			results:        []service.Item{},
			want:           []string{"No pieces match", "Clear filters", `href="/wardrobe"`, "0 items"},
			gridMissing:    []string{"Nike Tee", "Jeans"},
			emptyStateCopy: "No pieces match",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, itemSvc, _ := setupWardrobeTest(t)
			itemSvc.EXPECT().SearchItems(mock.Anything, tt.wantFilter).Return(tt.results, nil)
			itemSvc.EXPECT().CountArchivedByDestination(mock.Anything).Return(nil, nil).Maybe()
			itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil)
			itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			for _, s := range tt.want {
				assert.Contains(t, body, s)
			}
			assert.NotContains(t, body, "Your wardrobe is empty")
			if tt.emptyStateCopy != "" {
				assert.Contains(t, beforeWardrobeGrid(t, body), tt.emptyStateCopy)
			}
			_, grid, ok := strings.Cut(body, `id="wardrobe-grid"`)
			require.True(t, ok)
			for _, s := range tt.gridMissing {
				assert.NotContains(t, grid, s)
			}
		})
	}

	t.Run("returns 500 on search error", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, _ := setupWardrobeTest(t)
		itemSvc.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Query: "x", Sort: service.ItemSortBest}).Return(nil, assert.AnError)
		itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil).Maybe()
		itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil).Maybe()

		w := httptest.NewRecorder()
		handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe?q=x", nil, userID))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestUnitShowWardrobe_NotWorn(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	today := todayUTC()
	longAgo := today.AddDate(0, -6, 0)
	stale := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Stale Coat", Category: "Outerwear", CreatedAt: longAgo}
	never := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Never Scarf", Category: "Accessories", CreatedAt: longAgo}
	fresh := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Fresh Tee", Category: "Tops", CreatedAt: longAgo}
	added := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "New Boots", Category: "Shoes", CreatedAt: today.AddDate(0, 0, -2)}
	lastWorn := map[uuid.UUID]time.Time{
		stale.ID: today.AddDate(0, 0, -45),
		fresh.ID: today.AddDate(0, 0, -3),
	}

	tests := []struct {
		name        string
		url         string
		wantFilter  service.ItemFilter
		want        []string
		gridMissing []string
	}{
		{
			name:        "shows items not worn in 30 days, skipping new ones",
			url:         "/wardrobe?notworn=1",
			wantFilter:  service.ItemFilter{NotWorn: true, Sort: service.ItemSortCategory},
			want:        []string{"Stale Coat", "Never Scarf", "2 items", "Remove filter: Not worn lately", `name="notworn" value="1"`},
			gridMissing: []string{"Fresh Tee", "New Boots"},
		},
		{
			name:        "keeps notworn when removing another filter",
			url:         "/wardrobe?notworn=1&brand=Barbour",
			wantFilter:  service.ItemFilter{NotWorn: true, Brand: "Barbour", Sort: service.ItemSortCategory},
			want:        []string{"Stale Coat", `href="/wardrobe?notworn=1"`, `href="/wardrobe?brand=Barbour"`},
			gridMissing: []string{"Fresh Tee", "New Boots"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := setupWardrobeHandler(t)
			m.items.EXPECT().SearchItems(mock.Anything, tt.wantFilter).Return([]service.Item{fresh, stale, added, never}, nil)
			m.items.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil)
			m.items.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)
			m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(lastWorn, nil)

			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			for _, s := range tt.want {
				assert.Contains(t, body, s)
			}
			_, grid, ok := strings.Cut(body, `id="wardrobe-grid"`)
			require.True(t, ok)
			for _, s := range tt.gridMissing {
				assert.NotContains(t, grid, s)
			}
		})
	}

	t.Run("returns 500 when last worn dates fail", func(t *testing.T) {
		t.Parallel()

		handler, m := setupWardrobeHandler(t)
		m.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{NotWorn: true, Sort: service.ItemSortCategory}).Return([]service.Item{stale}, nil)
		m.items.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil).Maybe()
		m.items.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil).Maybe()
		m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, assert.AnError)

		w := httptest.NewRecorder()
		handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe?notworn=1", nil, userID))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestUnitParseItemSort(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value string
		query string
		want  service.ItemSort
	}{
		{name: "empty is category", want: service.ItemSortCategory},
		{name: "category", value: "category", want: service.ItemSortCategory},
		{name: "newest", value: "newest", want: service.ItemSortNewest},
		{name: "least worn", value: "least-worn", want: service.ItemSortLeastWorn},
		{name: "most worn", value: "most-worn", want: service.ItemSortMostWorn},
		{name: "longest unworn", value: "longest-unworn", want: service.ItemSortLongestUnworn},
		{name: "unknown falls back to category", value: "price", want: service.ItemSortCategory},
		{name: "empty with search text is best", query: "oxford", want: service.ItemSortBest},
		{name: "unknown with search text is best", value: "price", query: "oxford", want: service.ItemSortBest},
		{name: "best with search text", value: "best", query: "oxford", want: service.ItemSortBest},
		{name: "best needs search text", value: "best", want: service.ItemSortCategory},
		{name: "explicit sort with search text", value: "most-worn", query: "oxford", want: service.ItemSortMostWorn},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, handlers.ParseItemSort(tt.value, tt.query))
		})
	}
}

func TestUnitShowWardrobe_Sort(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	longAgo := todayUTC().AddDate(0, -6, 0)
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Brown Boots", Category: "Shoes", WearCount: 9, CreatedAt: longAgo}
	oxford := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Oxford", Category: "Tops", WearCount: 2, CreatedAt: longAgo.AddDate(0, 0, 1)}
	chinos := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Olive Chinos", Category: "Bottoms", WearCount: 5, CreatedAt: longAgo.AddDate(0, 0, 2)}
	listed := []service.Item{boots, oxford, chinos}
	lastWorn := map[uuid.UUID]time.Time{
		boots.ID:  todayUTC().AddDate(0, 0, -40),
		oxford.ID: todayUTC().AddDate(0, 0, -90),
	}

	tests := []struct {
		name       string
		url        string
		search     *service.ItemFilter
		lastWorn   bool
		wantOrder  []string
		wantInBody []string
	}{
		{name: "default is category order", url: "/wardrobe", wantOrder: []string{"White Oxford", "Olive Chinos", "Brown Boots"}},
		{name: "most worn", url: "/wardrobe?sort=most-worn", wantOrder: []string{"Brown Boots", "Olive Chinos", "White Oxford"}},
		{name: "least worn", url: "/wardrobe?sort=least-worn", wantOrder: []string{"White Oxford", "Olive Chinos", "Brown Boots"}},
		{name: "newest", url: "/wardrobe?sort=newest", wantOrder: []string{"Olive Chinos", "White Oxford", "Brown Boots"}},
		{name: "longest unworn loads last worn dates", url: "/wardrobe?sort=longest-unworn", lastWorn: true, wantOrder: []string{"Olive Chinos", "White Oxford", "Brown Boots"}},
		{
			name: "not worn keeps its oldest-worn order by default", url: "/wardrobe?notworn=1",
			search: &service.ItemFilter{NotWorn: true, Sort: service.ItemSortCategory}, lastWorn: true,
			wantOrder: []string{"Olive Chinos", "White Oxford", "Brown Boots"},
		},
		{
			name: "not worn follows an explicit sort", url: "/wardrobe?notworn=1&sort=most-worn",
			search: &service.ItemFilter{NotWorn: true, Sort: service.ItemSortMostWorn}, lastWorn: true,
			wantOrder: []string{"Brown Boots", "Olive Chinos", "White Oxford"}, wantInBody: []string{`href="/wardrobe?sort=most-worn"`},
		},
		{
			name: "best match keeps search order", url: "/wardrobe?q=o",
			search:    &service.ItemFilter{Query: "o", Sort: service.ItemSortBest},
			wantOrder: []string{"Brown Boots", "White Oxford", "Olive Chinos"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, m := setupWardrobeHandler(t)
			if tt.search != nil {
				m.items.EXPECT().SearchItems(mock.Anything, *tt.search).Return(listed, nil)
			} else {
				m.items.EXPECT().ListItems(mock.Anything).Return(listed, nil)
			}
			if tt.lastWorn {
				m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(lastWorn, nil)
			}
			m.items.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil)
			m.items.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			_, grid, ok := strings.Cut(w.Body.String(), `id="wardrobe-grid"`)
			require.True(t, ok)
			assert.Equal(t, tt.wantOrder, cardOrder(grid, tt.wantOrder))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitShowWardrobe_FormalityNudge(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	items := []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Grey Tee", Category: "Tops"}}

	tests := []struct {
		name      string
		url       string
		missing   int
		counts    bool
		wantNudge bool
	}{
		{name: "shows at three missing", url: "/wardrobe", missing: 3, counts: true, wantNudge: true},
		{name: "hidden below three", url: "/wardrobe", missing: 2, counts: true},
		{name: "filtered view skips the count", url: "/wardrobe?category=Tops"},
		{name: "archived view skips the count", url: "/wardrobe?archived=1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := wardrobeMocks{items: mocks.NewMockItemService(t)}
			formality := mocks.NewMockFormalityBackfillService(t)
			handler := handlers.NewWardrobeHandler(handlers.NewWardrobeHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Service: m.items, Formality: formality,
			})
			m.items.EXPECT().ListItems(mock.Anything).Return(items, nil).Maybe()
			m.items.EXPECT().ListArchivedItems(mock.Anything).Return(items, nil).Maybe()
			m.items.EXPECT().SearchItems(mock.Anything, mock.Anything).Return(items, nil).Maybe()
			m.items.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil)
			m.items.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)
			m.items.EXPECT().CountArchivedByDestination(mock.Anything).Return(nil, nil).Maybe()
			if tt.counts {
				formality.EXPECT().MissingFormalityCount(mock.Anything).Return(tt.missing, nil)
			}
			w := httptest.NewRecorder()

			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			assert.Equal(t, tt.wantNudge, strings.Contains(body, `id="formality-nudge"`))
			if tt.wantNudge {
				assert.Contains(t, body, "3 items have no formality yet.")
				assert.Contains(t, body, `href="/items/formality"`)
			}
		})
	}
}

func TestUnitShowWardrobe_FilterForm(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	items := []service.Item{{ID: uuid.Must(uuid.NewV7()), Name: "Nike Tee", Category: "Tops"}}
	values := service.ItemFilterValues{Brands: []string{"Levi's", "Nike"}, Swatches: []string{"Blue", "Stripes"}, Materials: []string{"Cotton", "Wool"}}

	tests := []struct {
		name    string
		url     string
		values  service.ItemFilterValues
		want    []string
		missing []string
	}{
		{
			name:   "renders the htmx filter form",
			url:    "/wardrobe",
			values: values,
			want: []string{
				`id="wardrobe-filters"`, `hx-get="/wardrobe"`, `hx-select="#wardrobe-results"`, `hx-target="#wardrobe-results"`,
				`hx-push-url="true"`,
				`hx-select-oob="#wardrobe-heading, #wardrobe-count:innerHTML, #wardrobe-select, #active-filters, #filters-count, #wardrobe-show-count, #wardrobe-empty-state, #wardrobe-filter-state"`,
				`hx-select-oob="#wardrobe-heading, #wardrobe-count:innerHTML, #wardrobe-select, #wardrobe-show-count, #wardrobe-empty-state, #wardrobe-rail-body"`, `role="search"`,
				`hx-trigger="input changed delay:300ms from:#wardrobe-search, change, change from:#wardrobe-sort, submit"`, `hx-history="false"`,
				`@item-upload-completed.window=`, `hx-push-url="false"`,
				`hx-include="closest form"`, `hx-sync="#wardrobe-page:abort"`,
				`id="wardrobe-results"`, `name="q"`, `form="wardrobe-filters"`, `id="wardrobe-search"`, `type="search"`,
				`name="category" value="" checked`, `name="category" value="Dresses"`,
				`name="brand"`, `name="brand" value="Levi&#39;s"`, `name="swatch" value="" checked`, `name="swatch" value="Stripes"`, `swatch-stripes`, `bg-swatch-blue`,
				`name="material" value="" checked`, `name="material" value="Wool"`,
			},
			missing: []string{`name="size"`, `name="archived"`, "Clear filters", "filter = &#39;", `x-data="{ showUpload: false, selectedFiles: [], activeIndex: 0, filter:`},
		},
		{
			name:   "reflects the active filters",
			url:    "/wardrobe?q=nike&category=Tops&brand=Nike&material=Wool&swatch=Blue&color=Sky",
			values: values,
			want: []string{
				`value="nike"`, `name="category" value="Tops" checked`, `name="brand" value="Nike" checked`,
				`name="swatch" value="Blue" checked`, `name="color" value="Sky" type="hidden"`,
				`name="material" value="Wool" checked`,
				`>Clear filters`,
			},
			missing: []string{`name="category" value="" checked`},
		},
		{
			name:    "archived view keeps archived in the form",
			url:     "/wardrobe?archived=1",
			values:  service.ItemFilterValues{},
			want:    []string{`name="archived" value="1" type="hidden"`},
			missing: []string{`name="brand"`, `name="swatch"`, `name="color"`, `name="size"`, `name="material"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, itemSvc, _ := setupWardrobeTest(t)
			itemSvc.EXPECT().ListItems(mock.Anything).Return(items, nil).Maybe()
			itemSvc.EXPECT().ListArchivedItems(mock.Anything).Return(nil, nil).Maybe()
			itemSvc.EXPECT().SearchItems(mock.Anything, mock.Anything).Return(items, nil).Maybe()
			itemSvc.EXPECT().CountArchivedByDestination(mock.Anything).Return(nil, nil).Maybe()
			itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{Category: map[string]int{"Tops": 1, "Dresses": 1}}, nil)
			itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(tt.values, nil)

			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			body := w.Body.String()
			for _, s := range tt.want {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, body, s)
			}
		})
	}

	t.Run("returns 500 when filter values fail", func(t *testing.T) {
		t.Parallel()

		handler, itemSvc, _ := setupWardrobeTest(t)
		itemSvc.EXPECT().ListItems(mock.Anything).Return(items, nil)
		itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil)
		itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, assert.AnError)

		w := httptest.NewRecorder()
		handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe", nil, userID))

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestUnitDeadUIRemoved(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name      string
		render    func(t *testing.T) string
		addButton int
	}{
		{
			name: "home",
			render: func(t *testing.T) string {
				t.Helper()
				handler, m := setupHomeHandler(t)
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
				m.outfits.EXPECT().HasOutfits(mock.Anything).Return(false, nil)
				m.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)
				w := httptest.NewRecorder()
				handler.ShowHome(w, authedRequest(t, http.MethodGet, "/", nil, userID))
				require.Equal(t, http.StatusOK, w.Code)
				return w.Body.String()
			},
			addButton: -1,
		},
		{
			name: "wardrobe",
			render: func(t *testing.T) string {
				t.Helper()
				handler, itemSvc, _ := setupWardrobeTest(t)
				itemSvc.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
				itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil)
				itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)
				w := httptest.NewRecorder()
				handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, "/wardrobe", nil, userID))
				require.Equal(t, http.StatusOK, w.Code)
				return w.Body.String()
			},
			addButton: 1,
		},
		{
			name: "outfits",
			render: func(t *testing.T) string {
				t.Helper()
				handler, svc, weather := setupOutfitMockTest(t)
				weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil)
				svc.EXPECT().BrowseOutfits(mock.Anything, service.OutfitFilter{Sort: service.SortLongestWorn, Ratings: true, Archived: new(bool)}).Return(service.OutfitBrowse{}, nil)
				svc.EXPECT().ListItemsForBuilder(mock.Anything).Return(nil, nil)
				w := httptest.NewRecorder()
				handler.ShowOutfits(w, authedRequest(t, http.MethodGet, "/outfits", nil, userID))
				require.Equal(t, http.StatusOK, w.Code)
				return w.Body.String()
			},
			addButton: -1,
		},
	}

	deadUI := []string{
		"AI Suggest",
		"Good morning",
		"Cost / Wear",
		"$/Wear",
		"This Month",
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := tt.render(t)
			for _, s := range deadUI {
				assert.False(t, strings.Contains(body, s), "page still shows %q", s)
			}
			if tt.addButton >= 0 {
				assert.Equal(t, tt.addButton, strings.Count(body, "+ Add Item"))
			}
		})
	}
}

func TestUnitWardrobe_UploadRedirect(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name         string
		url          string
		setup        func(*mocks.MockItemService)
		wantStatus   int
		wantLocation string
	}{
		{
			name:         "upload query redirects to the add page",
			url:          "/wardrobe?upload=1",
			wantStatus:   http.StatusSeeOther,
			wantLocation: "/items/new",
		},
		{
			name: "plain wardrobe still renders",
			url:  "/wardrobe",
			setup: func(s *mocks.MockItemService) {
				s.EXPECT().ListItems(mock.Anything).Return(nil, nil)
				s.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{}, nil)
				s.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)
			},
			wantStatus: http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, itemSvc, _ := setupWardrobeTest(t)
			if tt.setup != nil {
				tt.setup(itemSvc)
			}
			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantLocation != "" {
				assert.Equal(t, tt.wantLocation, w.Header().Get("Location"))
			}
		})
	}
}

type wardrobeMocks struct {
	items    *mocks.MockItemService
	outfits  *mocks.MockOutfitService
	calendar *mocks.MockCalendarService
	lastWorn *mocks.MockLastWornLister
	weather  *servicemocks.MockTodayWeather
}

func setupWardrobeHandler(t *testing.T) (*handlers.WardrobeHandler, wardrobeMocks) {
	t.Helper()

	handler, m := newWardrobeHandler(t)
	m.calendar.EXPECT().PastPlans(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	return handler, m
}

func newWardrobeHandler(t *testing.T) (*handlers.WardrobeHandler, wardrobeMocks) {
	t.Helper()

	m := wardrobeMocks{
		items:    mocks.NewMockItemService(t),
		outfits:  mocks.NewMockOutfitService(t),
		calendar: mocks.NewMockCalendarService(t),
		lastWorn: mocks.NewMockLastWornLister(t),
		weather:  servicemocks.NewMockTodayWeather(t),
	}
	handler := handlers.NewWardrobeHandler(handlers.NewWardrobeHandlerInput{
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Service:  m.items,
		Outfits:  m.outfits,
		Calendar: m.calendar,
		LastWorn: m.lastWorn,
		Weather:  m.weather,
	})
	return handler, m
}

func setupHomeHandler(t *testing.T) (*handlers.WardrobeHandler, wardrobeMocks) {
	t.Helper()

	handler, m := setupWardrobeHandler(t)
	m.lastWorn.EXPECT().ListLastWornDates(mock.Anything).Return(nil, nil).Maybe()
	m.weather.EXPECT().Today(mock.Anything).Return(service.WeatherReport{}, nil).Maybe()
	m.outfits.EXPECT().ListNotWornLately(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	return handler, m
}

func setupWardrobeTest(t *testing.T) (*handlers.WardrobeHandler, *mocks.MockItemService, *mocks.MockOutfitService) {
	t.Helper()

	handler, m := setupWardrobeHandler(t)
	return handler, m.items, m.outfits
}

func beforeWardrobeGrid(t *testing.T, html string) string {
	t.Helper()

	prefix, _, ok := strings.Cut(html, `id="wardrobe-grid"`)
	require.True(t, ok, "missing wardrobe grid")
	return prefix
}

func todayUTC() time.Time {
	y, mo, d := time.Now().UTC().Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)
}

func cardOrder(grid string, names []string) []string {
	out := slices.Clone(names)
	slices.SortFunc(out, func(a, b string) int { return cmp.Compare(strings.Index(grid, a), strings.Index(grid, b)) })
	return out
}
