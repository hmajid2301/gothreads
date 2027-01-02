package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitDayWarnings(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	tomorrow := today.AddDate(0, 0, 1)
	tee := warnItem("White Crew Tee", "Tops")
	jeans := warnItem("Dark Straight Jeans", "Bottoms")
	trainers := warnItem("White Court Sneakers", "Shoes")
	boots := warnItem("Brown Work Boots", "Shoes")
	coat := warnItem("Navy Overcoat", "Outerwear")
	coat.OutdoorLayer = new(true)
	washing := tee
	washing.InWash = true
	repairing := boots
	repairing.AtRepair = true
	due := tee
	due.Laundry = service.Laundry{WearsSinceWash: 5, Threshold: 5}
	dueInWash := due
	dueInWash.InWash = true
	suede := warnItem("Tan Loafers", "Shoes")
	suede.Materials = []service.Material{{Name: "Suede"}}
	cold := &service.Weather{TempMin: -1, TempMax: 4, PrecipChance: 10}
	mild := &service.Weather{TempMin: 3, TempMax: 6, PrecipChance: 10}
	rainy := &service.Weather{TempMin: 8, TempMax: 12, PrecipChance: 70}
	plan := func(day time.Time, items ...service.Item) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, Status: service.OutfitDayPlanned, Items: items}
	}
	sleep := func(day time.Time, items ...service.Item) service.OutfitDay {
		e := plan(day, items...)
		e.Occasions = []service.Occasion{{Name: "Sleep"}}
		return e
	}
	lounge := func(day time.Time, items ...service.Item) service.OutfitDay {
		e := plan(day, items...)
		e.OutfitTags = []string{"lounge"}
		return e
	}
	wore := func(days int, items ...service.Item) service.OutfitDay {
		e := plan(tomorrow.AddDate(0, 0, -days), items...)
		e.Status = service.OutfitDayWorn
		return e
	}

	tests := []struct {
		name     string
		entries  []service.OutfitDay
		day      time.Time
		forecast *service.Weather
		earlier  []service.OutfitDay
		want     []warnWant
	}{
		{name: "in the wash", entries: []service.OutfitDay{plan(tomorrow, washing, jeans)}, want: []warnWant{{service.WarnInWash, "White Crew Tee", 0, true}}},
		{name: "at repair", entries: []service.OutfitDay{plan(tomorrow, tee, repairing)}, want: []warnWant{{service.WarnAtRepair, "Brown Work Boots", 0, true}}},
		{name: "due a wash", entries: []service.OutfitDay{plan(tomorrow, due, jeans)}, want: []warnWant{{service.WarnWashDue, "White Crew Tee", 0, false}}},
		{name: "in the wash already counts as the wash", entries: []service.OutfitDay{plan(tomorrow, dueInWash)}, want: []warnWant{{service.WarnInWash, "White Crew Tee", 0, true}}},
		{name: "cold without a layer", entries: []service.OutfitDay{plan(tomorrow, tee, jeans)}, forecast: cold, want: []warnWant{{service.WarnCold, "", 0, true}}},
		{name: "cold with a coat", entries: []service.OutfitDay{plan(tomorrow, coat, tee, jeans)}, forecast: cold},
		{name: "six degrees is fine", entries: []service.OutfitDay{plan(tomorrow, tee, jeans)}, forecast: mild},
		{name: "trainers in the rain", entries: []service.OutfitDay{plan(tomorrow, tee, trainers)}, forecast: rainy, want: []warnWant{{service.WarnRain, "White Court Sneakers", 0, false}}},
		{name: "suede in the rain", entries: []service.OutfitDay{plan(tomorrow, suede)}, forecast: rainy, want: []warnWant{{service.WarnRain, "Tan Loafers", 0, false}}},
		{name: "boots in the rain", entries: []service.OutfitDay{plan(tomorrow, tee, boots)}, forecast: rainy},
		{name: "trainers on a dry day", entries: []service.OutfitDay{plan(tomorrow, tee, trainers)}, forecast: mild},
		{name: "a low chance of rain matches the swap list", entries: []service.OutfitDay{plan(tomorrow, tee, trainers)}, forecast: &service.Weather{Code: 61, TempMax: 10, PrecipChance: 39}},
		{
			name: "same top and bottoms three days running", entries: []service.OutfitDay{plan(tomorrow, tee, jeans, boots)},
			earlier: []service.OutfitDay{wore(2, tee, jeans, boots), wore(1, tee, jeans, boots)},
			want:    []warnWant{{service.WarnStreak, "White Crew Tee", 3, false}, {service.WarnStreak, "Dark Straight Jeans", 3, false}},
		},
		{name: "two days running is fine", entries: []service.OutfitDay{plan(tomorrow, tee)}, earlier: []service.OutfitDay{wore(1, tee)}},
		{name: "a gap breaks the run", entries: []service.OutfitDay{plan(tomorrow, tee)}, earlier: []service.OutfitDay{wore(3, tee), wore(2, tee)}},
		{
			name: "a planned day counts towards the run", entries: []service.OutfitDay{plan(tomorrow.AddDate(0, 0, 1), jeans)}, day: tomorrow.AddDate(0, 0, 1),
			earlier: []service.OutfitDay{wore(1, jeans), plan(tomorrow, jeans)},
			want:    []warnWant{{service.WarnStreak, "Dark Straight Jeans", 3, false}},
		},
		{name: "coats and shoes repeat", entries: []service.OutfitDay{plan(tomorrow, coat, boots)}, earlier: []service.OutfitDay{wore(2, coat, boots), wore(1, coat, boots)}},
		{
			name: "blocking problems come first", entries: []service.OutfitDay{plan(tomorrow, due, trainers)}, forecast: &service.Weather{TempMax: 2, PrecipChance: 80},
			want: []warnWant{{service.WarnCold, "", 0, true}, {service.WarnWashDue, "White Crew Tee", 0, false}, {service.WarnRain, "White Court Sneakers", 0, false}},
		},
		{name: "each piece once across outfits", entries: []service.OutfitDay{plan(tomorrow, washing), plan(tomorrow, washing, jeans)}, want: []warnWant{{service.WarnInWash, "White Crew Tee", 0, true}}},
		{name: "sleepwear needs no layer", entries: []service.OutfitDay{sleep(tomorrow, tee, jeans)}, forecast: cold},
		{name: "lounge outfits skip the rain", entries: []service.OutfitDay{lounge(tomorrow, tee, trainers)}, forecast: rainy},
		{name: "sleepwear still needs a wash", entries: []service.OutfitDay{sleep(tomorrow, washing)}, forecast: cold, want: []warnWant{{service.WarnInWash, "White Crew Tee", 0, true}}},
		{name: "worn entries need nothing", entries: []service.OutfitDay{wore(0, washing)}, forecast: cold},
		{name: "past days need nothing", entries: []service.OutfitDay{plan(today.AddDate(0, 0, -1), washing)}, day: today.AddDate(0, 0, -1), forecast: cold},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			day := tt.day
			if day.IsZero() {
				day = tomorrow
			}

			got := service.DayWarnings(service.DayWarningsInput{Entries: tt.entries, Day: day, Today: today, Forecast: tt.forecast, Earlier: tt.earlier})

			gotWants := make([]warnWant, len(got))
			for i, w := range got {
				gotWants[i] = warnWant{w.Kind, w.Item.Name, w.Days, w.Blocking()}
				assert.Equal(t, tt.entries[0].ID, w.Entry.ID)
			}
			assert.Equal(t, len(tt.want), len(got))
			if len(tt.want) > 0 {
				assert.Equal(t, tt.want, gotWants)
			}
		})
	}
}

func TestUnitDayWarningsColdTemp(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		units service.Units
		want  string
	}{
		{name: "metric", units: service.UnitsMetric, want: "4°C"},
		{name: "imperial", units: service.UnitsImperial, want: "39°F"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			day := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
			entry := service.OutfitDay{Day: day, Status: service.OutfitDayPlanned, Items: []service.Item{warnItem("Tee", "Tops")}}

			got := service.DayWarnings(service.DayWarningsInput{Entries: []service.OutfitDay{entry}, Day: day, Today: day, Forecast: &service.Weather{TempMax: 4, Units: tt.units}})

			if assert.Len(t, got, 1) {
				assert.Equal(t, tt.want, got[0].Temp)
			}
		})
	}
}

func TestUnitRainShy(t *testing.T) {
	t.Parallel()

	withMaterial := func(item service.Item, material string) service.Item {
		item.Materials = []service.Material{{Name: material}}
		return item
	}
	tests := []struct {
		name string
		item service.Item
		want bool
	}{
		{name: "sneakers", item: warnItem("White Court Sneakers", "Shoes"), want: true},
		{name: "trainers", item: warnItem("Air Trainers", "Shoes"), want: true},
		{name: "runners", item: warnItem("Grey Runners", "Shoes"), want: true},
		{name: "suede", item: withMaterial(warnItem("Tan Loafers", "Shoes"), "Suede"), want: true},
		{name: "canvas", item: withMaterial(warnItem("Plimsolls", "Shoes"), "Canvas"), want: true},
		{name: "leather loafers", item: withMaterial(warnItem("Black Loafers", "Shoes"), "Leather")},
		{name: "suede boots", item: withMaterial(warnItem("Chelsea Boots", "Shoes"), "Suede")},
		{name: "not shoes", item: warnItem("Sneaker Socks", "Accessories")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.RainShy(tt.item))
		})
	}
}

func TestUnitDayWarningNote(t *testing.T) {
	t.Parallel()

	tee := warnItem("Grey Tee", "Tops")

	tests := []struct {
		name    string
		warning service.DayWarning
		want    string
	}{
		{name: "in the wash", warning: service.DayWarning{Kind: service.WarnInWash, Item: tee}, want: "Grey Tee in the wash"},
		{name: "at repair", warning: service.DayWarning{Kind: service.WarnAtRepair, Item: tee}, want: "Grey Tee at repair"},
		{name: "due a wash", warning: service.DayWarning{Kind: service.WarnWashDue, Item: tee}, want: "Grey Tee due a wash"},
		{name: "cold", warning: service.DayWarning{Kind: service.WarnCold, Temp: "4°C"}, want: "4°C and no outer layer"},
		{name: "rain", warning: service.DayWarning{Kind: service.WarnRain, Item: tee}, want: "Grey Tee in the rain"},
		{name: "streak", warning: service.DayWarning{Kind: service.WarnStreak, Item: tee, Days: 4}, want: "Grey Tee 4 days running"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.warning.Note())
		})
	}
}

func TestUnitRangeWarnings(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	tee := warnItem("White Crew Tee", "Tops")
	jeans := warnItem("Dark Straight Jeans", "Bottoms")
	washing := warnItem("Grey Tee", "Tops")
	washing.InWash = true
	entry := func(offset int, status service.OutfitDayStatus, items ...service.Item) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today.AddDate(0, 0, offset), Status: status, Items: items}
	}
	days := []service.OutfitDay{
		entry(-2, service.OutfitDayWorn, tee),
		entry(-1, service.OutfitDayWorn, tee),
		entry(0, service.OutfitDayWorn, tee),
		entry(1, service.OutfitDayPlanned, tee, washing),
		entry(2, service.OutfitDayPlanned, jeans),
	}

	tests := []struct {
		name     string
		from     time.Time
		to       time.Time
		forecast map[string]service.Weather
		want     map[string][]string
	}{
		{
			name: "starts at today and counts streaks from earlier days",
			from: today.AddDate(0, 0, -3), to: today.AddDate(0, 0, 2),
			want: map[string][]string{
				"2026-12-28": nil,
				"2026-12-29": {"Grey Tee in the wash", "White Crew Tee 4 days running"},
				"2026-12-30": nil,
			},
		},
		{
			name: "uses the forecast for each day",
			from: today.AddDate(0, 0, 2), to: today.AddDate(0, 0, 2),
			forecast: map[string]service.Weather{"2026-12-30": {TempMax: 2}},
			want:     map[string][]string{"2026-12-30": {"2°C and no outer layer"}},
		},
		{name: "a range in the past has no days", from: today.AddDate(0, 0, -5), to: today.AddDate(0, 0, -1), want: map[string][]string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.RangeWarnings(service.RangeWarningsInput{Days: days, From: tt.from, To: tt.to, Today: today, Forecast: tt.forecast})

			notes := map[string][]string{}
			for _, d := range got {
				var dayNotes []string
				for _, w := range d.Warnings {
					dayNotes = append(dayNotes, w.Note())
				}
				notes[d.Day.Format(time.DateOnly)] = dayNotes
			}
			assert.Equal(t, tt.want, notes)
		})
	}
}

type warnWant struct {
	Kind     service.DayWarningKind
	Item     string
	Days     int
	Blocking bool
}

func warnItem(name, category string) service.Item {
	return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: category}
}
