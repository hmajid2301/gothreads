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
				`aria-pressed="true"`, "Everything</button>", `Wears <span class="tabular-nums opacity-80">1</span>`, `Washes <span class="tabular-nums opacity-80">1</span>`, `Repairs <span class="tabular-nums opacity-80">1</span>`,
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
			want:     []string{"Not worn yet", `Washes <span class="tabular-nums opacity-80">1</span>`, `data-kind="wash"`, "Bought at Selfridges"},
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

func TestUnitItemHistoryWeather(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	rain := &service.RecordedWeather{Day: day(18), TempMinC: 2, TempMaxC: 9, WeatherCode: 61, LocationName: "Leeds", LocationBasis: service.WeatherHomeDaily}
	assumed := &service.RecordedWeather{Day: day(10), TempMinC: -4.4, TempMaxC: -0.4, WeatherCode: 0, LocationName: "Leeds", LocationBasis: service.WeatherHomeAssumed}
	unknown := &service.RecordedWeather{Day: day(4), TempMinC: 5, TempMaxC: -2.6, WeatherCode: 42, LocationName: "Lisbon", LocationBasis: service.WeatherTrip}
	wear := func(on time.Time, w *service.RecordedWeather) service.WearEvent {
		return service.WearEvent{ID: uuid.Must(uuid.NewV7()), WornOn: on, OutfitName: "Commute", Weather: w}
	}
	washes := []service.WashEvent{{WashedOn: day(18), WearsBefore: 2}}

	tests := []struct {
		name    string
		history service.ItemHistory
		want    []string
		missing []string
		count   map[string]int
	}{
		{
			name: "metric badges with legend, duplicate same-day wears share a badge",
			history: service.ItemHistory{
				Units:  service.UnitsMetric,
				Wears:  []service.WearEvent{wear(day(18), rain), wear(day(18), rain), wear(day(10), assumed), wear(day(4), unknown), wear(day(2), nil)},
				Washes: washes,
			},
			want: []string{
				`<span aria-hidden="true">· ☔ 9°</span>`,
				`<span class="sr-only">Rain · daily high 9°C. Daily weather for Leeds</span>`,
				`title="Daily weather for Leeds"`, `title="Daily weather for Lisbon"`,
				`<span aria-hidden="true">· ☀️ 0°</span>`,
				`<span aria-hidden="true">· −3°</span>`, "Condition unavailable",
				`aria-label="Weather key"`, "Weather shows each wear day&#39;s high in Celsius.",
				"Estimated using your saved home location",
				`href="https://open-meteo.com/"`, "Weather data: Open-Meteo", "Daily model estimates; temperatures rounded for display.",
			},
			missing: []string{"−0", "Coat thermometer"},
			count:   map[string]int{"data-weather": 4, `aria-label="Weather key"`: 1, "Weather data: Open-Meteo": 1},
		},
		{
			name:    "imperial badge names Fahrenheit",
			history: service.ItemHistory{Units: service.UnitsImperial, Wears: []service.WearEvent{wear(day(18), rain)}},
			want:    []string{`· ☔ 48°`, "Rain · daily high 48°F", "high in Fahrenheit."},
			missing: []string{"Estimated using your saved home location", "9°C"},
		},
		{
			name:    "no weather rows means no badge, separator or legend",
			history: service.ItemHistory{Units: service.UnitsMetric, Wears: []service.WearEvent{wear(day(18), nil)}, Washes: washes},
			missing: []string{"data-weather", "Weather key", "Open-Meteo", "Coat thermometer"},
		},
		{
			name: "coat thermometer range",
			history: service.ItemHistory{
				Units: service.UnitsMetric, Wears: []service.WearEvent{wear(day(18), rain)},
				Coat: &service.CoatThermometer{MinC: -4.4, MaxC: 12.2, Days: 6},
			},
			want: []string{
				`aria-labelledby="coat-thermometer-heading"`, "Coat thermometer",
				"Worn on days from −4°C to 12°C", "Based on 6 wear days with weather.",
				"Daily lows and highs, not temperatures at the time you wore it.",
			},
		},
		{
			name:    "coat endpoints rounding together",
			history: service.ItemHistory{Units: service.UnitsMetric, Coat: &service.CoatThermometer{MinC: -0.4, MaxC: 0.3, Days: 3}},
			want:    []string{"Worn on days around 0°C"},
			missing: []string{"−0", "from"},
		},
		{
			name:    "coat in fahrenheit",
			history: service.ItemHistory{Units: service.UnitsImperial, Coat: &service.CoatThermometer{MinC: -4, MaxC: 12, Days: 3}},
			want:    []string{"Worn on days from 25°F to 54°F"},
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
			for s, n := range tt.count {
				assert.Equal(t, n, strings.Count(html, s), s)
			}
		})
	}
}
