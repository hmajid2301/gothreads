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
			name:       "more than five pieces lists five and keeps the rest as extras",
			hasOutfits: true,
			day:        &service.OutfitDay{ID: entryID, OutfitID: outfitID, OutfitName: "Layers", Status: service.OutfitDayPlanned, Items: seven},
			want: service.SentenceOutfit{
				State: service.SentencePlanned, EntryID: entryID, OutfitID: outfitID, Name: "Layers",
				Pieces: []service.SentencePiece{
					{Item: seven[0], Label: "a"}, {Item: seven[1], Label: "b"}, {Item: seven[2], Label: "c"}, {Item: seven[3], Label: "d"}, {Item: seven[4], Label: "e"},
				},
				Extra: []service.SentencePiece{{Item: seven[5], Label: "f"}, {Item: seven[6], Label: "g"}},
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

func TestUnitBuildHomeSentence_NextOccasion(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	work := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Work"}
	date := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Date"}
	old := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Old Job", Archived: true}
	entry := func(daysAhead int, occasions ...service.Occasion) service.OutfitDay {
		return service.OutfitDay{Day: today.AddDate(0, 0, daysAhead), OutfitName: "Fit", Occasions: occasions}
	}

	tests := []struct {
		name     string
		upcoming []service.OutfitDay
		want     *service.UpcomingOccasion
	}{
		{name: "no entries"},
		{name: "entries without occasions", upcoming: []service.OutfitDay{entry(1), entry(2)}},
		{
			name:     "first future entry with an occasion wins",
			upcoming: []service.OutfitDay{entry(5, date), entry(1), entry(3, work, date)},
			want:     &service.UpcomingOccasion{Day: today.AddDate(0, 0, 3), Name: "Work"},
		},
		{
			name:     "today and past entries are skipped",
			upcoming: []service.OutfitDay{entry(-2, work), entry(0, work), entry(4, date)},
			want:     &service.UpcomingOccasion{Day: today.AddDate(0, 0, 4), Name: "Date"},
		},
		{
			name:     "archived occasions are skipped",
			upcoming: []service.OutfitDay{entry(1, old), entry(2, old, date)},
			want:     &service.UpcomingOccasion{Day: today.AddDate(0, 0, 2), Name: "Date"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildHomeSentence(service.HomeSentenceInput{Today: today, Upcoming: tt.upcoming})

			assert.Equal(t, tt.want, got.NextOccasion)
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
