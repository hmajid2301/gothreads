package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	workTag    = "work"
	weekendTag = "weekend"
)

type WeekTriesInput struct {
	Days     []time.Time
	Today    time.Time
	Entries  []OutfitDay
	Outfits  []Outfit
	Forecast map[string]Weather
	Location *Location
}

func (s *OutfitService) WeekTries(ctx context.Context, in WeekTriesInput) (map[string]OutfitSuggestion, error) {
	outfits, err := s.FilterOutfits(ctx, OutfitFilter{})
	if err != nil {
		return nil, fmt.Errorf("failed to suggest outfits for the week: %w", err)
	}
	minimum := s.minimumFit(ctx)
	in.Outfits = slices.DeleteFunc(outfits, func(o Outfit) bool { return OutfitBelowMinFit(o.Items, minimum) })
	in.Location = s.homeLocation(ctx)
	return PlanWeekTries(in), nil
}

// PlanWeekTries walks the week in order so each free day can avoid the top and bottoms of the day before, including a try.
func PlanWeekTries(in WeekTriesInput) map[string]OutfitSuggestion {
	tries := map[string]OutfitSuggestion{}
	if len(in.Days) == 0 {
		return tries
	}
	byDay := map[time.Time][]Item{}
	planned := map[time.Time]bool{}
	used := map[uuid.UUID]bool{}
	for _, e := range in.Entries {
		day := dateOnly(e.Day)
		byDay[day] = append(byDay[day], e.Items...)
		planned[day] = true
		if !day.Before(dateOnly(in.Days[0])) {
			used[e.OutfitID] = true
		}
	}

	for _, day := range in.Days {
		day = dateOnly(day)
		if planned[day] || !day.After(in.Today) {
			continue
		}
		var forecast *Weather
		if w, ok := in.Forecast[day.Format(time.DateOnly)]; ok {
			forecast = &w
		}
		try, ok := weekTry(weekTryInput{day: day, today: in.Today, season: SeasonAt(day, in.Location), outfits: in.Outfits, used: used, before: byDay[day.AddDate(0, 0, -1)], forecast: forecast})
		if !ok {
			continue
		}
		tries[day.Format(time.DateOnly)] = try
		used[try.Outfit.ID] = true
		byDay[day] = try.Outfit.Items
	}
	return tries
}

type weekTryInput struct {
	day, today time.Time
	season     string
	outfits    []Outfit
	used       map[uuid.UUID]bool
	before     []Item
	forecast   *Weather
}

func weekTry(in weekTryInput) (OutfitSuggestion, bool) {
	weekend := in.day.Weekday() == time.Saturday || in.day.Weekday() == time.Sunday
	var preferred, rest []Outfit
	for _, o := range in.outfits {
		if !tryFits(o, in) || (weekend && hasTag(o, workTag)) {
			continue
		}
		if hasTag(o, weekendTag) == weekend {
			preferred = append(preferred, o)
		} else {
			rest = append(rest, o)
		}
	}
	precip := 0
	if in.forecast != nil {
		precip = in.forecast.PrecipChance
	}
	for _, group := range [][]Outfit{preferred, rest} {
		if picked := SuggestOutfits(SuggestOutfitsInput{Outfits: group, Day: in.day, Season: in.season, PrecipChance: precip, Limit: 1}); len(picked) > 0 {
			return picked[0], true
		}
	}
	return OutfitSuggestion{}, false
}

func tryFits(o Outfit, in weekTryInput) bool {
	if o.IsDraft || o.Archived || len(o.Items) == 0 || in.used[o.ID] || OutfitUnavailable(o.Items, in.day, in.today) {
		return false
	}
	if _, cold := coldWarning(OutfitDay{Items: o.Items}, in.forecast); cold {
		return false
	}
	return !slices.ContainsFunc(o.Items, func(item Item) bool {
		return (item.Category == "Tops" || item.Category == "Bottoms") && slices.ContainsFunc(in.before, func(b Item) bool { return b.ID == item.ID })
	})
}

func hasTag(o Outfit, tag string) bool {
	return slices.ContainsFunc(o.Tags, func(t string) bool { return strings.EqualFold(t, tag) })
}
