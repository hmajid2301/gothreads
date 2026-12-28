package service_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitWeekOf(t *testing.T) {
	t.Parallel()

	monday := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	wed := service.OutfitDay{Day: monday.AddDate(0, 0, 2), OutfitName: "Gig Night"}
	wedLate := service.OutfitDay{Day: monday.AddDate(0, 0, 2), OutfitName: "Late Drinks"}
	sun := service.OutfitDay{Day: monday.AddDate(0, 0, 6), OutfitName: "Cosy Sunday"}
	lastWeek := service.OutfitDay{Day: monday.AddDate(0, 0, -1), OutfitName: "Old"}

	tests := []struct {
		name    string
		today   time.Time
		entries []service.OutfitDay
		want    map[int][]string
	}{
		{name: "monday starts the week", today: monday, entries: []service.OutfitDay{wed, sun}, want: map[int][]string{2: {"Gig Night"}, 6: {"Cosy Sunday"}}},
		{name: "sunday belongs to the week before it", today: monday.AddDate(0, 0, 6), entries: []service.OutfitDay{sun}, want: map[int][]string{6: {"Cosy Sunday"}}},
		{name: "several entries on one day stay together", today: monday.AddDate(0, 0, 3), entries: []service.OutfitDay{wed, wedLate}, want: map[int][]string{2: {"Gig Night", "Late Drinks"}}},
		{name: "entries outside the week are dropped", today: monday, entries: []service.OutfitDay{lastWeek}, want: map[int][]string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			week := service.WeekOf(tt.today, tt.entries)

			assert.Len(t, week, 7)
			for i, day := range week {
				assert.Equal(t, monday.AddDate(0, 0, i), day.Day)
				var names []string
				for _, e := range day.Entries {
					names = append(names, e.OutfitName)
				}
				assert.Equal(t, tt.want[i], names)
			}
		})
	}
}

func TestUnitWeekStart(t *testing.T) {
	t.Parallel()

	monday := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		today time.Time
	}{
		{name: "monday", today: monday},
		{name: "friday", today: monday.AddDate(0, 0, 4)},
		{name: "sunday", today: monday.AddDate(0, 0, 6)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, monday, service.WeekStart(tt.today))
		})
	}
}

func TestUnitHourHints(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	at := func(h int, temp float64, precip int) service.HourWeather {
		return service.HourWeather{Time: day.Add(time.Duration(h) * time.Hour), Temp: temp, PrecipChance: precip}
	}
	bomber := service.Item{Name: "Rust Bomber", Category: "Outerwear", OuterwearType: "Jacket"}
	tee := service.Item{Name: "White Tee", Category: "Tops"}

	tests := []struct {
		name  string
		hours []service.HourWeather
		items []service.Item
		want  []string
	}{
		{
			name:  "keeps the hint hours only",
			hours: []service.HourWeather{at(7, 9, 0), at(8, 9, 0), at(12, 16, 0), at(13, 17, 0), at(15, 16, 0), at(18, 12, 0), at(21, 10, 0)},
			items: []service.Item{bomber, tee},
			want:  []string{"8:jacket on", "12:jacket off", "15:jacket off", "18:jacket on", "21:jacket on"},
		},
		{
			name:  "untyped outerwear counts as a layer",
			hours: []service.HourWeather{at(8, 9, 0)},
			items: []service.Item{{Name: "Rust Bomber", Category: "Outerwear"}},
			want:  []string{"8:bomber on"},
		},
		{
			name:  "untyped outerwear skips a trailing model code",
			hours: []service.HourWeather{at(8, 9, 0), at(12, 18, 0)},
			items: []service.Item{{Name: "Barbour Bedale Wax Jacket with hood C40", Category: "Outerwear"}},
			want:  []string{"8:jacket on", "12:jacket off"},
		},
		{
			name:  "untyped outerwear with no garment word says layer",
			hours: []service.HourWeather{at(8, 9, 0)},
			items: []service.Item{{Name: "Barbour Beaufort 2024", Category: "Outerwear"}},
			want:  []string{"8:layer on"},
		},
		{
			name:  "a suit is not an outdoor layer",
			hours: []service.HourWeather{at(8, 9, 0)},
			items: []service.Item{{Name: "Navy Suit", Category: "Outerwear", OuterwearType: "Suit"}},
			want:  []string{"8:add a layer"},
		},
		{
			name:  "rain beats temperature",
			hours: []service.HourWeather{at(8, 9, 70)},
			items: []service.Item{bomber},
			want:  []string{"8:rain likely"},
		},
		{
			name:  "no outdoor layer in the outfit",
			hours: []service.HourWeather{at(8, 9, 0), at(12, 18, 0)},
			items: []service.Item{tee},
			want:  []string{"8:add a layer", "12:no layer needed"},
		},
		{
			name:  "no outfit yet",
			hours: []service.HourWeather{at(8, 9, 0)},
			want:  []string{"8:add a layer"},
		},
		{name: "no hours", items: []service.Item{bomber}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, h := range service.HourHints(tt.hours, tt.items) {
				got = append(got, fmt.Sprintf("%d:%s", h.Hour.Time.Hour(), h.Hint))
			}

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitRecentOutfits(t *testing.T) {
	t.Parallel()

	ids := make([]uuid.UUID, 7)
	for i := range ids {
		ids[i] = uuid.Must(uuid.NewV7())
	}
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	od := func(n, id int, name string) service.OutfitDay {
		return service.OutfitDay{Day: day.AddDate(0, 0, n), OutfitID: ids[id], OutfitName: name}
	}

	tests := []struct {
		name  string
		days  []service.OutfitDay
		limit int
		want  []string
	}{
		{name: "empty", limit: 5},
		{name: "newest first and distinct", days: []service.OutfitDay{od(0, 0, "A"), od(1, 1, "B"), od(2, 0, "A"), od(3, 2, "C")}, limit: 5, want: []string{"C", "A", "B"}},
		{
			name:  "capped at limit",
			days:  []service.OutfitDay{od(0, 0, "A"), od(1, 1, "B"), od(2, 2, "C"), od(3, 3, "D"), od(4, 4, "E"), od(5, 5, "F"), od(6, 6, "G")},
			limit: 5,
			want:  []string{"G", "F", "E", "D", "C"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, o := range service.RecentOutfits(tt.days, tt.limit) {
				got = append(got, o.Name)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitDueForWash(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	wornToday := func(item service.Item) service.Item {
		item.Laundry.LastWorn = today
		return item
	}

	tests := []struct {
		name  string
		items []service.Item
		want  []string
	}{
		{
			name: "only items at or over threshold, most overdue first",
			items: []service.Item{
				laundryItem("Below", 2, 5),
				laundryItem("At", 5, 5),
				laundryItem("Over", 9, 5),
				laundryItem("Never", 12, service.NeverWashThreshold),
			},
			want: []string{"Over", "At"},
		},
		{
			name:  "last allowed wear today is not due yet",
			items: []service.Item{wornToday(laundryItem("Wearing", 2, 2)), wornToday(laundryItem("Past it", 3, 2))},
			want:  []string{"Past it"},
		},
		{name: "nothing due", items: []service.Item{laundryItem("Fresh", 0, 3)}},
		{
			name:  "items in the wash come first even below threshold",
			items: []service.Item{laundryItem("Over", 9, 5), inWash(laundryItem("Basket", 0, 5)), inWash(laundryItem("Never", 0, service.NeverWashThreshold))},
			want:  []string{"Basket", "Never", "Over"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, names(service.DueForWash(tt.items, today)))
		})
	}
}

func TestUnitNotWornSince(t *testing.T) {
	t.Parallel()

	cutoff := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	never := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Never"}
	old := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Old"}
	older := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Older"}
	recent := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Recent"}
	added := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Added", CreatedAt: cutoff.AddDate(0, 0, 3)}
	lastWorn := map[uuid.UUID]time.Time{
		old.ID:    cutoff.AddDate(0, 0, -1),
		older.ID:  cutoff.AddDate(0, -2, 0),
		recent.ID: cutoff.AddDate(0, 0, 20),
	}

	tests := []struct {
		name  string
		items []service.Item
		limit int
		want  []string
	}{
		{name: "never worn first then oldest", items: []service.Item{recent, old, never, older}, limit: 6, want: []string{"Never", "Older", "Old"}},
		{name: "capped at limit", items: []service.Item{recent, old, never, older}, limit: 2, want: []string{"Never", "Older"}},
		{name: "everything worn lately", items: []service.Item{recent}, limit: 6},
		{name: "skips items added since the cutoff", items: []service.Item{added, never}, limit: 6, want: []string{"Never"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, names(service.NotWornSince(tt.items, lastWorn, cutoff, tt.limit)))
		})
	}
}

func TestUnitNotWornItems(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	never := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Never"}
	old := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Old"}
	recent := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Recent"}
	summer := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Summer", Seasons: []string{service.SeasonSummer}}
	washing := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Washing", InWash: true}
	repair := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Repair", AtRepair: true}
	lastWorn := map[uuid.UUID]time.Time{
		old.ID:    today.AddDate(0, 0, -45),
		recent.ID: today.AddDate(0, 0, -3),
	}
	all := []service.Item{recent, old, never, summer, washing, repair}

	tests := []struct {
		name    string
		season  string
		exclude []service.Item
		limit   int
		want    []service.NotWornItem
	}{
		{
			name:  "never worn first then days since worn, skipping washing and repair",
			limit: 8,
			want:  []service.NotWornItem{{Item: never, Never: true}, {Item: summer, Never: true}, {Item: old, Days: 45}},
		},
		{
			name:   "drops out of season items",
			season: service.SeasonWinter,
			limit:  8,
			want:   []service.NotWornItem{{Item: never, Never: true}, {Item: old, Days: 45}},
		},
		{
			name:    "skips excluded items",
			exclude: []service.Item{never, summer},
			limit:   8,
			want:    []service.NotWornItem{{Item: old, Days: 45}},
		},
		{
			name:  "capped at limit",
			limit: 1,
			want:  []service.NotWornItem{{Item: never, Never: true}},
		},
		{
			name:    "empty when everything is excluded",
			exclude: all,
			limit:   8,
			want:    []service.NotWornItem{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.NotWornItems(service.NotWornItemsInput{Items: all, LastWorn: lastWorn, Season: tt.season, Today: today, Exclude: tt.exclude, Limit: tt.limit})

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitInSeason(t *testing.T) {
	t.Parallel()

	untagged := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Untagged"}
	winter := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Winter", Seasons: []string{service.SeasonWinter}}
	summer := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Summer", Seasons: []string{service.SeasonSummer}}
	draft := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Draft", IsDraft: true}
	draftWinter := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "DraftWinter", Seasons: []string{service.SeasonWinter}, IsDraft: true}
	items := []service.Item{untagged, winter, summer, draft, draftWinter}

	tests := []struct {
		name   string
		season string
		want   []string
	}{
		{name: "empty season keeps all non-drafts", season: "", want: []string{"Untagged", "Winter", "Summer"}},
		{name: "keeps untagged and matching season, drops drafts", season: service.SeasonWinter, want: []string{"Untagged", "Winter"}},
		{name: "summer keeps untagged and summer", season: service.SeasonSummer, want: []string{"Untagged", "Summer"}},
		{name: "spring keeps only untagged", season: service.SeasonSpring, want: []string{"Untagged"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, names(service.InSeason(items, tt.season)))
		})
	}
}

func TestUnitRainReady(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		items []service.Item
		want  bool
	}{
		{name: "outerwear", items: []service.Item{outfitItem("Raincoat", "Outerwear")}, want: true},
		{name: "boots", items: []service.Item{outfitItem("Desert Boots", "Shoes")}, want: true},
		{name: "boots case insensitive", items: []service.Item{outfitItem("rubber BOOTS", "Shoes")}, want: true},
		{name: "boots in other category", items: []service.Item{outfitItem("Boot tee", "Tops")}, want: false},
		{name: "runners without outerwear", items: []service.Item{outfitItem("Runners", "Shoes"), outfitItem("Tee", "Tops")}, want: false},
		{name: "no items", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.RainReady(service.Outfit{Items: tt.items}))
		})
	}
}

func TestUnitHomeAlternatives(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	never := service.Outfit{Name: "Never", Items: []service.Item{outfitItem("Tee", "Tops")}}
	old := service.Outfit{Name: "Old", LastWorn: today.AddDate(0, 0, -44)}
	olderBoots := bootsOutfit("OlderBoots", today.AddDate(0, 0, -20))
	newerBoots := bootsOutfit("NewerBoots", today.AddDate(0, 0, -4))
	outer := outerOutfit("Outer", today.AddDate(0, 0, -30))
	both := service.Outfit{Name: "Both", LastWorn: today.AddDate(0, 0, -35), Items: []service.Item{outfitItem("Raincoat", "Outerwear"), outfitItem("Desert Boots", "Shoes")}}
	partial := service.Outfit{Name: "Partial", LastWorn: today.Add(-44*24*time.Hour - 5*time.Hour)}

	tests := []struct {
		name         string
		outfits      []service.Outfit
		precipChance int
		limit        int
		want         []altWant
	}{
		{
			name:         "promotes oldest rain-ready outfit in rain",
			outfits:      []service.Outfit{never, old, olderBoots, newerBoots},
			precipChance: 45,
			limit:        3,
			want: []altWant{
				{name: "OlderBoots", reason: "Has boots, for rain"},
				{name: "Never", reason: "Never worn"},
				{name: "Old", reason: "Last worn 44 days ago"},
			},
		},
		{
			name:         "oldest rain-ready wins over newer rain-ready",
			outfits:      []service.Outfit{never, newerBoots, outer, olderBoots},
			precipChance: 45,
			limit:        6,
			want: []altWant{
				{name: "Outer", reason: "Has an outer layer, for rain"},
				{name: "Never", reason: "Never worn"},
				{name: "OlderBoots", reason: "Last worn 20 days ago"},
				{name: "NewerBoots", reason: "Last worn 4 days ago"},
			},
		},
		{
			name:         "boots take precedence over outer layer",
			outfits:      []service.Outfit{outer, both},
			precipChance: 45,
			limit:        6,
			want: []altWant{
				{name: "Both", reason: "Has boots, for rain"},
				{name: "Outer", reason: "Last worn 30 days ago"},
			},
		},
		{
			name:         "outer layer reason for rain",
			outfits:      []service.Outfit{never, outer},
			precipChance: 45,
			limit:        6,
			want: []altWant{
				{name: "Outer", reason: "Has an outer layer, for rain"},
				{name: "Never", reason: "Never worn"},
			},
		},
		{
			name:         "rain threshold met but nothing rain-ready",
			outfits:      []service.Outfit{never, old},
			precipChance: 45,
			limit:        6,
			want: []altWant{
				{name: "Never", reason: "Never worn"},
				{name: "Old", reason: "Last worn 44 days ago"},
			},
		},
		{
			name:         "below rain threshold keeps wear reasons",
			outfits:      []service.Outfit{newerBoots, never, old, olderBoots},
			precipChance: 39,
			limit:        6,
			want: []altWant{
				{name: "Never", reason: "Never worn"},
				{name: "Old", reason: "Last worn 44 days ago"},
				{name: "OlderBoots", reason: "Last worn 20 days ago"},
				{name: "NewerBoots", reason: "Last worn 4 days ago"},
			},
		},
		{
			name:         "no rain keeps wear reasons",
			outfits:      []service.Outfit{newerBoots, never, old, olderBoots},
			precipChance: 0,
			limit:        6,
			want: []altWant{
				{name: "Never", reason: "Never worn"},
				{name: "Old", reason: "Last worn 44 days ago"},
				{name: "OlderBoots", reason: "Last worn 20 days ago"},
				{name: "NewerBoots", reason: "Last worn 4 days ago"},
			},
		},
		{
			name:         "day count truncates partial days",
			outfits:      []service.Outfit{partial},
			precipChance: 0,
			limit:        6,
			want:         []altWant{{name: "Partial", reason: "Last worn 44 days ago"}},
		},
		{
			name:         "truncated to limit",
			outfits:      []service.Outfit{never, old, outer, olderBoots},
			precipChance: 45,
			limit:        2,
			want: []altWant{
				{name: "Outer", reason: "Has an outer layer, for rain"},
				{name: "Never", reason: "Never worn"},
			},
		},
		{name: "no outfits", precipChance: 45, limit: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := altWants(service.HomeAlternatives(tt.outfits, today, tt.precipChance, tt.limit))
			assert.Equal(t, tt.want, got)
		})
	}
}

type altWant struct {
	name   string
	reason string
}

func altWants(alts []service.HomeAlternative) []altWant {
	var out []altWant
	for _, a := range alts {
		out = append(out, altWant{name: a.Outfit.Name, reason: a.Reason})
	}
	return out
}

func outfitItem(name, category string) service.Item {
	return service.Item{Name: name, Category: category}
}

func bootsOutfit(name string, lastWorn time.Time) service.Outfit {
	return service.Outfit{Name: name, LastWorn: lastWorn, Items: []service.Item{outfitItem("Desert Boots", "Shoes")}}
}

func outerOutfit(name string, lastWorn time.Time) service.Outfit {
	return service.Outfit{Name: name, LastWorn: lastWorn, Items: []service.Item{outfitItem("Raincoat", "Outerwear")}}
}

func laundryItem(name string, wears, threshold int) service.Item {
	return service.Item{Name: name, Laundry: service.Laundry{WearsSinceWash: wears, Threshold: threshold}}
}

func names(items []service.Item) []string {
	var out []string
	for _, i := range items {
		out = append(out, i.Name)
	}
	return out
}

func inWash(item service.Item) service.Item {
	item.InWash = true
	return item
}
