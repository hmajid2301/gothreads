package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitPlanWeekTries(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	week := make([]time.Time, 7)
	for i := range week {
		week[i] = today.AddDate(0, 0, i)
	}
	tue, fri, sat, sun := week[1], week[4], week[5], week[6]
	tee := warnItem("White Crew Tee", "Tops")
	oxford := warnItem("Blue Oxford Shirt", "Tops")
	polo := warnItem("Navy Polo", "Tops")
	jeans := warnItem("Dark Straight Jeans", "Bottoms")
	chinos := warnItem("Stone Chinos", "Bottoms")
	boots := warnItem("Brown Work Boots", "Shoes")
	coat := warnItem("Navy Overcoat", "Outerwear")
	washing := oxford
	washing.InWash = true
	outfit := func(name string, lastWorn int, tags []string, items ...service.Item) service.Outfit {
		return service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: name, Tags: tags, Items: items, LastWorn: today.AddDate(0, 0, -lastWorn)}
	}
	office := outfit("Office Tuesday", 40, []string{"work"}, oxford, chinos, boots)
	market := outfit("Saturday Market", 10, []string{"weekend"}, tee, jeans, boots)
	pub := outfit("Pub Mix", 30, nil, polo, jeans, boots)
	planned := func(day time.Time, o service.Outfit) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitID: o.ID, OutfitName: o.Name, Status: service.OutfitDayPlanned, Items: o.Items}
	}
	plannedExcept := func(free ...time.Time) []service.OutfitDay {
		var entries []service.OutfitDay
		for _, d := range week {
			if !containsDay(free, d) {
				entries = append(entries, planned(d, service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Placeholder"}))
			}
		}
		return entries
	}

	tests := []struct {
		name     string
		entries  []service.OutfitDay
		outfits  []service.Outfit
		forecast map[string]service.Weather
		location *service.Location
		want     map[time.Time]string
	}{
		{
			name:    "a free weekday gets the least recently worn outfit",
			entries: plannedExcept(fri),
			outfits: []service.Outfit{market, pub, office},
			want:    map[time.Time]string{fri: "Office Tuesday"},
		},
		{
			name:    "work outfits drop out at the weekend",
			entries: plannedExcept(sat),
			outfits: []service.Outfit{office, pub},
			want:    map[time.Time]string{sat: "Pub Mix"},
		},
		{
			name:    "weekend outfits rise at the weekend",
			entries: plannedExcept(sun),
			outfits: []service.Outfit{office, pub, market},
			want:    map[time.Time]string{sun: "Saturday Market"},
		},
		{
			name:    "weekend outfits sink on weekdays",
			entries: plannedExcept(fri),
			outfits: []service.Outfit{market, pub},
			want:    map[time.Time]string{fri: "Pub Mix"},
		},
		{
			name:    "no two free days share an outfit",
			entries: plannedExcept(fri, sat),
			outfits: []service.Outfit{pub, outfit("Gig Night", 5, nil, tee, chinos, boots)},
			want:    map[time.Time]string{fri: "Pub Mix", sat: "Gig Night"},
		},
		{
			name:    "outfits already on the week are skipped",
			entries: append(plannedExcept(fri, sat), planned(sat.AddDate(0, 0, 1), pub)),
			outfits: []service.Outfit{pub, outfit("Gig Night", 5, nil, tee, chinos, boots)},
			want:    map[time.Time]string{fri: "Gig Night"},
		},
		{
			name:    "the day before's top is not repeated",
			entries: append(plannedExcept(sat), planned(fri, outfit("Friday", 2, nil, polo, chinos))),
			outfits: []service.Outfit{pub, market},
			want:    map[time.Time]string{sat: "Saturday Market"},
		},
		{
			name:    "the day before's bottoms are not repeated, even from a try",
			entries: plannedExcept(fri, sat),
			outfits: []service.Outfit{pub, outfit("Denim Again", 1, nil, oxford, jeans)},
			want:    map[time.Time]string{fri: "Pub Mix"},
		},
		{
			name:    "pieces in the wash keep an outfit out tomorrow",
			entries: plannedExcept(tue),
			outfits: []service.Outfit{outfit("Washing", 90, nil, washing, chinos), pub},
			want:    map[time.Time]string{tue: "Pub Mix"},
		},
		{
			name:     "a cold day needs a layer",
			entries:  plannedExcept(fri),
			outfits:  []service.Outfit{pub, outfit("Coat Day", 5, nil, coat, tee, chinos, boots)},
			forecast: map[string]service.Weather{fri.Format(time.DateOnly): {TempMax: 3}},
			want:     map[time.Time]string{fri: "Coat Day"},
		},
		{
			name:    "today and past days get no try",
			entries: plannedExcept(today, today.AddDate(0, 0, -1)),
			outfits: []service.Outfit{pub},
			want:    map[time.Time]string{},
		},
		{
			name:     "outfits for another season at home are skipped",
			entries:  plannedExcept(fri),
			outfits:  []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Surf Tee & Easies", Seasons: []string{service.SeasonSummer}, Items: []service.Item{tee}, LastWorn: today.AddDate(0, 0, -90)}, pub},
			location: &service.Location{Name: "London", Latitude: 51.5},
			want:     map[time.Time]string{fri: "Pub Mix"},
		},
		{
			name:     "the home hemisphere decides the season",
			entries:  plannedExcept(fri),
			outfits:  []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Surf Tee & Easies", Seasons: []string{service.SeasonSummer}, Items: []service.Item{tee}, LastWorn: today.AddDate(0, 0, -90)}, pub},
			location: &service.Location{Name: "Sydney", Latitude: -33.9},
			want:     map[time.Time]string{fri: "Surf Tee & Easies"},
		},
		{
			name:    "drafts and archived outfits are skipped",
			entries: plannedExcept(fri),
			outfits: []service.Outfit{{ID: uuid.Must(uuid.NewV7()), Name: "Draft", IsDraft: true, Items: []service.Item{tee}}, {ID: uuid.Must(uuid.NewV7()), Name: "Old", Archived: true, Items: []service.Item{tee}}},
			want:    map[time.Time]string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tries := service.PlanWeekTries(service.WeekTriesInput{Days: week, Today: today, Entries: tt.entries, Outfits: tt.outfits, Forecast: tt.forecast, Location: tt.location})

			got := map[time.Time]string{}
			for date, s := range tries {
				day, _ := time.Parse(time.DateOnly, date)
				got[day] = s.Outfit.Name
				assert.NotEmpty(t, s.Reason)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func containsDay(days []time.Time, day time.Time) bool {
	for _, d := range days {
		if d.Equal(day) {
			return true
		}
	}
	return false
}
