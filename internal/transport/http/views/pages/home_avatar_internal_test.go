package pages

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitHomeGopherVariant(t *testing.T) {
	t.Parallel()

	planned := &service.OutfitDay{OutfitName: "Market Run", Items: []service.Item{{Name: "White Crew Tee", Category: "Tops"}}}
	tests := []struct {
		name    string
		day     *service.OutfitDay
		weather *service.Weather
		want    components.DressedGopherVariant
	}{
		{name: "nothing planned holds the hanger", weather: &service.Weather{Code: 61, PrecipChance: 80}, want: components.DressedGopherHanger},
		{name: "planned without a forecast", day: planned, want: components.DressedGopherDressed},
		{name: "rain code", day: planned, weather: &service.Weather{Code: 61}, want: components.DressedGopherRain},
		{name: "high rain chance", day: planned, weather: &service.Weather{Code: 2, PrecipChance: 60}, want: components.DressedGopherRain},
		{name: "clear", day: planned, weather: &service.Weather{Code: 0}, want: components.DressedGopherSun},
		{name: "mostly clear", day: planned, weather: &service.Weather{Code: 1}, want: components.DressedGopherSun},
		{name: "overcast", day: planned, weather: &service.Weather{Code: 3}, want: components.DressedGopherDressed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := HomeView{Day: tt.day, Weather: service.WeatherReport{Weather: tt.weather}}

			assert.Equal(t, tt.want, homeGopherFor(view).variant)
		})
	}
}

func TestUnitHomeGopherBubble(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	at := func(hour int) time.Time { return today.Add(time.Duration(hour) * time.Hour) }
	hour := func(h, precip int) service.HourWeather {
		return service.HourWeather{Time: at(h), Code: 3, Temp: 9, PrecipChance: precip}
	}
	rainAtNoon := []service.HourWeather{hour(8, 10), hour(12, 70), hour(15, 80), hour(18, 20), hour(21, 10)}
	planned := &service.OutfitDay{OutfitName: "Market Run"}
	weather := &service.Weather{Code: 61, PrecipChance: 80}

	tests := []struct {
		name  string
		day   *service.OutfitDay
		hours []service.HourWeather
		now   time.Time
		want  homeBubble
	}{
		{
			name:  "nothing planned asks to be dressed before any weather turn",
			hours: rainAtNoon,
			now:   at(7),
			want:  homeBubble{kind: homeBubbleDressMe, text: "Dress me?", short: "Dress me?"},
		},
		{
			name:  "rain starting later today",
			day:   planned,
			hours: rainAtNoon,
			now:   at(9),
			want:  homeBubble{kind: homeBubbleWeather, text: "☂️ Rain from 12pm", short: "☂️ 12pm", said: "Rain from 12pm"},
		},
		{
			name:  "before the first hint a rainy morning still counts as a turn",
			day:   planned,
			hours: []service.HourWeather{hour(8, 70), hour(12, 70)},
			now:   at(6),
			want:  homeBubble{kind: homeBubbleWeather, text: "☂️ Rain from 8am", short: "☂️ 8am", said: "Rain from 8am"},
		},
		{
			name:  "rain clearing later today",
			day:   planned,
			hours: rainAtNoon,
			now:   at(13),
			want:  homeBubble{kind: homeBubbleWeather, text: "🌂 Dry from 6pm", short: "🌂 6pm", said: "Dry from 6pm"},
		},
		{
			name:  "no turn left today",
			day:   planned,
			hours: rainAtNoon,
			now:   at(19),
		},
		{
			name:  "dry all day",
			day:   planned,
			hours: []service.HourWeather{hour(8, 0), hour(12, 10), hour(15, 0)},
			now:   at(7),
		},
		{
			name: "no hourly forecast",
			day:  planned,
			now:  at(9),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := HomeView{Today: today, Now: tt.now, Day: tt.day, Weather: service.WeatherReport{Weather: weather, Hours: tt.hours}}

			assert.Equal(t, tt.want, homeGopherFor(view).bubble)
		})
	}
}

func TestUnitHomeGopherLabel(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	items := []service.Item{
		{Name: "Rust Bomber Jacket", Category: "Outerwear"},
		{Name: "White Crew Tee", Category: "Tops"},
		{Name: "Dark Straight Jeans", Category: "Bottoms"},
	}
	rain := &service.Weather{Code: 61, TempMin: 6.8, TempMax: 9.9, PrecipChance: 80}
	rainAtNoon := []service.HourWeather{
		{Time: today.Add(8 * time.Hour), Code: 3, Temp: 8},
		{Time: today.Add(12 * time.Hour), Code: 61, Temp: 9, PrecipChance: 80},
	}

	tests := []struct {
		name string
		view HomeView
		want string
	}{
		{
			name: "dressed without a forecast",
			view: HomeView{Day: &service.OutfitDay{OutfitName: "Market Run", Items: items[1:]}},
			want: "Your gopher wearing today's outfit: White Crew Tee and Dark Straight Jeans.",
		},
		{
			name: "rain with a turn later today",
			view: HomeView{
				Today: today, Now: today.Add(9 * time.Hour), Day: &service.OutfitDay{OutfitName: "Market Run", Items: items},
				Weather: service.WeatherReport{Weather: rain, Hours: rainAtNoon},
			},
			want: "Your gopher under an umbrella, wearing today's outfit: Rust Bomber Jacket, White Crew Tee and Dark Straight Jeans. Rain, up to 10°. Rain from 12pm.",
		},
		{
			name: "sun",
			view: HomeView{Day: &service.OutfitDay{OutfitName: "Market Run", Items: items[1:2]}, Weather: service.WeatherReport{Weather: &service.Weather{Code: 0, TempMin: 12, TempMax: 20}}},
			want: "Your gopher in sunglasses, wearing today's outfit: White Crew Tee. Clear, up to 20°.",
		},
		{
			name: "photo outfit without items names the outfit",
			view: HomeView{Day: &service.OutfitDay{OutfitName: "Market Run"}},
			want: "Your gopher wearing today's outfit, Market Run.",
		},
		{
			name: "nothing planned",
			view: HomeView{Weather: service.WeatherReport{Weather: rain}},
			want: "Your gopher holding an empty hanger: nothing planned for today yet. Rain, up to 10°.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, homeGopherFor(tt.view).label)
		})
	}
}
