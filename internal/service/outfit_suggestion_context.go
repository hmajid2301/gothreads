package service

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service/ai"
	"gothreads/internal/store/db"
)

type outfitSuggestionWeather struct{ Summary, Season string }

func (s *OutfitService) suggestionWeather(ctx context.Context) outfitSuggestionWeather {
	if s.weather == nil {
		return outfitSuggestionWeather{}
	}
	report, err := s.weather.Today(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "weather for outfit suggestion unavailable", slog.Any("error", err))
		return outfitSuggestionWeather{}
	}
	return suggestionWeather(report, clock.Today(ctx))
}

func suggestionWeather(report WeatherReport, today time.Time) outfitSuggestionWeather {
	if report.Location == nil {
		return outfitSuggestionWeather{}
	}
	out := outfitSuggestionWeather{Season: CurrentSeason(today, report.Location.Latitude)}
	if report.Weather != nil {
		out.Summary = fmt.Sprintf("%s: %s", report.Location.Name, report.Weather.Summary())
	}
	return out
}

func preferSuggestionSeason(items []ai.ItemSummary, season string) {
	if season == "" {
		return
	}
	rank := func(item ai.ItemSummary) int {
		if len(item.Seasons) == 0 || slices.Contains(item.Seasons, season) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(items, func(a, b ai.ItemSummary) int { return cmp.Compare(rank(a), rank(b)) })
}

func (s *OutfitService) savedSuggestionLooks(ctx context.Context, in db.ListSuggestionLooksParams) []ai.SavedLook {
	if in.Owner == uuid.Nil || len(in.AllowedItemIds) == 0 {
		return nil
	}
	rows, err := s.queries.ListSuggestionLooks(ctx, in)
	if err != nil {
		s.logger.WarnContext(ctx, "saved looks for outfit suggestion unavailable")
		return nil
	}
	looks := make([]ai.SavedLook, 0, len(rows))
	for _, row := range rows {
		look := ai.SavedLook{Name: row.Name, ItemIDs: make([]string, 0, len(row.ItemIds))}
		for _, id := range row.ItemIds {
			look.ItemIDs = append(look.ItemIDs, id.String())
		}
		looks = append(looks, look)
	}
	return looks
}

type suggestionCandidates struct {
	Items map[string]Item
	One   bool
}

func resolveSuggestedItems(suggested []ai.SuggestedItem, in suggestionCandidates) []ai.SuggestedItem {
	var out []ai.SuggestedItem
	seen := make(map[string]bool, len(suggested))
	for _, pick := range suggested {
		item, ok := in.Items[pick.ID]
		if !ok || seen[pick.ID] {
			continue
		}
		seen[pick.ID] = true
		out = append(out, ai.SuggestedItem{ID: pick.ID, Name: item.Name, Category: item.Category, ImageURL: item.ImageURL, Reason: pick.Reason})
		if in.One {
			break
		}
	}
	return out
}
