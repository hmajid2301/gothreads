package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitBuildHomeSentence_Header(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	london := &service.Location{Name: "London, England, United Kingdom", Latitude: 51.5}

	tests := []struct {
		name         string
		report       service.WeatherReport
		wantLocation string
		wantWeather  *service.SentenceWeather
	}{
		{
			name:   "no location drops the place and the weather",
			report: service.WeatherReport{},
		},
		{
			name:         "forecast unavailable keeps the place only",
			report:       service.WeatherReport{Location: london},
			wantLocation: "London",
		},
		{
			name:         "forecast gives a range and a phrase",
			report:       service.WeatherReport{Location: london, Weather: &service.Weather{Code: 3, TempMin: 11.6, TempMax: 14.2, PrecipChance: 10}},
			wantLocation: "London",
			wantWeather:  &service.SentenceWeather{Chip: "☁️ 12–14°C", Phrase: "grey out"},
		},
		{
			name:         "unknown code keeps the temperature without a phrase",
			report:       service.WeatherReport{Location: london, Weather: &service.Weather{Code: 42, TempMin: 3, TempMax: 5}},
			wantLocation: "London",
			wantWeather:  &service.SentenceWeather{Chip: "🌡️ 3–5°C"},
		},
		{
			name:         "imperial units show fahrenheit",
			report:       service.WeatherReport{Location: london, Weather: &service.Weather{Code: 3, TempMin: 11.6, TempMax: 14.2, Units: service.UnitsImperial}},
			wantLocation: "London",
			wantWeather:  &service.SentenceWeather{Chip: "☁️ 53–58°F", Phrase: "grey out"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildHomeSentence(service.HomeSentenceInput{Today: today, Weather: tt.report})

			assert.Equal(t, today, got.Today)
			assert.Equal(t, tt.wantLocation, got.Location)
			assert.Equal(t, tt.wantWeather, got.Weather)
		})
	}
}

func TestUnitBuildHomeSentence_Outfit(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	outfitID := uuid.Must(uuid.NewV7())
	entryID := uuid.Must(uuid.NewV7())
	bomber := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Rust Bomber Jacket"}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee"}
	long := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Uniqlo Supima Cotton Crew Neck T-Shirt"}
	seven := make([]service.Item, 7)
	for i := range seven {
		seven[i] = service.Item{ID: uuid.Must(uuid.NewV7()), Name: string(rune('A' + i))}
	}

	tests := []struct {
		name       string
		day        *service.OutfitDay
		hasOutfits bool
		want       service.SentenceOutfit
	}{
		{
			name: "no outfits yet",
			want: service.SentenceOutfit{State: service.SentenceNoOutfits},
		},
		{
			name:       "nothing planned today",
			hasOutfits: true,
			want:       service.SentenceOutfit{State: service.SentenceNothingPlanned},
		},
		{
			name:       "planned names its pieces lower-cased",
			hasOutfits: true,
			day:        &service.OutfitDay{ID: entryID, OutfitID: outfitID, OutfitName: "City Commute", Status: service.OutfitDayPlanned, Items: []service.Item{bomber, tee}},
			want: service.SentenceOutfit{
				State: service.SentencePlanned, EntryID: entryID, OutfitID: outfitID, Name: "City Commute",
				Pieces: []service.SentencePiece{{Item: bomber, Label: "rust bomber jacket"}, {Item: tee, Label: "white crew tee"}},
			},
		},
		{
			name:       "worn today",
			hasOutfits: true,
			day:        &service.OutfitDay{ID: entryID, OutfitID: outfitID, OutfitName: "City Commute", Status: service.OutfitDayWorn, Items: []service.Item{tee}},
			want: service.SentenceOutfit{
				State: service.SentenceWorn, EntryID: entryID, OutfitID: outfitID, Name: "City Commute",
				Pieces: []service.SentencePiece{{Item: tee, Label: "white crew tee"}},
			},
		},
		{
			name:       "long names are truncated",
			hasOutfits: true,
			day:        &service.OutfitDay{ID: entryID, OutfitID: outfitID, OutfitName: "Basics", Status: service.OutfitDayWorn, Items: []service.Item{long}},
			want: service.SentenceOutfit{
				State: service.SentenceWorn, EntryID: entryID, OutfitID: outfitID, Name: "Basics",
				Pieces: []service.SentencePiece{{Item: long, Label: "uniqlo supima cotton crew…"}},
			},
		},
		{
			name:       "more than five pieces lists five and counts the rest",
			hasOutfits: true,
			day:        &service.OutfitDay{ID: entryID, OutfitID: outfitID, OutfitName: "Layers", Status: service.OutfitDayPlanned, Items: seven},
			want: service.SentenceOutfit{
				State: service.SentencePlanned, EntryID: entryID, OutfitID: outfitID, Name: "Layers", More: 2,
				Pieces: []service.SentencePiece{
					{Item: seven[0], Label: "a"}, {Item: seven[1], Label: "b"}, {Item: seven[2], Label: "c"}, {Item: seven[3], Label: "d"}, {Item: seven[4], Label: "e"},
				},
			},
		},
		{
			name:       "an entry without items falls back to the outfit name",
			hasOutfits: true,
			day:        &service.OutfitDay{ID: entryID, OutfitID: outfitID, OutfitName: "Gig Night", Status: service.OutfitDayPlanned},
			want:       service.SentenceOutfit{State: service.SentencePlanned, EntryID: entryID, OutfitID: outfitID, Name: "Gig Night"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildHomeSentence(service.HomeSentenceInput{Today: today, Day: tt.day, HasOutfits: tt.hasOutfits})

			assert.Equal(t, tt.want, got.Outfit)
		})
	}
}

func TestUnitBuildHomeSentence_Wash(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	tee := laundryItem("Grey Tee", 4, 3)
	jeans := laundryItem("Dark Jeans", 9, 3)
	shirt := laundryItem("Oxford Shirt", 3, 3)
	fresh := laundryItem("Fresh Knit", 1, 3)
	washing := inWash(laundryItem("Washing Hoodie", 20, 3))
	never := laundryItem("Wool Coat", 30, service.NeverWashThreshold)
	draft := laundryItem("Draft Tee", 9, 3)
	draft.IsDraft = true

	tests := []struct {
		name  string
		items []service.Item
		want  *service.SentenceWash
	}{
		{name: "nothing over its limit", items: []service.Item{fresh, never}},
		{name: "one item over its limit", items: []service.Item{fresh, tee}, want: &service.SentenceWash{Piece: service.SentencePiece{Item: tee, Label: "grey tee"}}},
		{
			name:  "names the one most over its limit and counts the others",
			items: []service.Item{tee, jeans, shirt},
			want:  &service.SentenceWash{Piece: service.SentencePiece{Item: jeans, Label: "dark jeans"}, Others: 2},
		},
		{name: "skips items already in the wash and drafts", items: []service.Item{washing, draft}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildHomeSentence(service.HomeSentenceInput{Today: today, Items: tt.items})

			assert.Equal(t, tt.want, got.Wash)
		})
	}
}

func TestUnitBuildHomeSentence_NotWorn(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	longAgo := today.AddDate(-1, 0, 0)
	group := uuid.Must(uuid.NewV7())
	never := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Chambray Shirt", CreatedAt: longAgo}
	old := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Leather Jacket", CreatedAt: longAgo}
	older := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Linen Trousers", CreatedAt: longAgo}
	recent := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Grey Tee", CreatedAt: longAgo}
	added := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "New Scarf", CreatedAt: today.AddDate(0, 0, -2)}
	copyA := service.Item{ID: group, GroupID: &group, Name: "Black Socks", CreatedAt: longAgo}
	copyB := service.Item{ID: uuid.Must(uuid.NewV7()), GroupID: &group, Name: "Black Socks", CreatedAt: longAgo}
	lastWorn := map[uuid.UUID]time.Time{
		old.ID:    today.AddDate(0, 0, -40),
		older.ID:  today.AddDate(0, 0, -90),
		recent.ID: today.AddDate(0, 0, -3),
		copyA.ID:  today.AddDate(0, 0, -60),
		copyB.ID:  today.AddDate(0, 0, -60),
	}

	tests := []struct {
		name  string
		items []service.Item
		want  *service.SentenceNotWorn
	}{
		{name: "everything worn lately", items: []service.Item{recent, added}},
		{
			name:  "counts them and names the two unworn longest",
			items: []service.Item{recent, old, never, older, added},
			want: &service.SentenceNotWorn{Count: 3, Examples: []service.SentencePiece{
				{Item: never, Label: "chambray shirt"}, {Item: older, Label: "linen trousers"},
			}},
		},
		{
			name:  "one item gives one example",
			items: []service.Item{recent, old},
			want:  &service.SentenceNotWorn{Count: 1, Examples: []service.SentencePiece{{Item: old, Label: "leather jacket"}}},
		},
		{
			name:  "copies count once, like the wardrobe page",
			items: []service.Item{copyA, copyB, old},
			want: &service.SentenceNotWorn{Count: 2, Examples: []service.SentencePiece{
				{Item: withCopies(copyA, 2), Label: "black socks"}, {Item: old, Label: "leather jacket"},
			}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildHomeSentence(service.HomeSentenceInput{Today: today, Items: tt.items, LastWorn: lastWorn})

			assert.Equal(t, tt.want, got.NotWorn)
		})
	}
}

func TestUnitListSep(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		n    int
		want []string
	}{
		{name: "one", n: 1, want: []string{""}},
		{name: "two", n: 2, want: []string{" and ", ""}},
		{name: "four", n: 4, want: []string{", ", ", ", " and ", ""}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := make([]string, tt.n)
			for i := range got {
				got[i] = service.ListSep(i, tt.n)
			}

			assert.Equal(t, tt.want, got)
		})
	}
}

func withCopies(item service.Item, n int) service.Item {
	item.CopyCount = n
	return item
}
