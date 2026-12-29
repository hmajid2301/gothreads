package service

import (
	"slices"
	"strings"
	"time"
)

const (
	SeasonSpring = "spring"
	SeasonSummer = "summer"
	SeasonAutumn = "autumn"
	SeasonWinter = "winter"
)

// Seasons lists the season tags in calendar order. Untagged means "not specified",
// not "unsuitable".
var Seasons = []string{SeasonSpring, SeasonSummer, SeasonAutumn, SeasonWinter}

func ParseSeason(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "fall" {
		value = SeasonAutumn
	}
	return value, slices.Contains(Seasons, value)
}

// NormalizeSeasons returns the known seasons in calendar order without duplicates.
func NormalizeSeasons(values []string) []string {
	out := []string{}
	for _, season := range Seasons {
		if slices.ContainsFunc(values, func(v string) bool {
			parsed, ok := ParseSeason(v)
			return ok && parsed == season
		}) {
			out = append(out, season)
		}
	}
	return out
}

// MatchesSeason reports whether tags satisfy a season filter. An empty filter matches everything.
func MatchesSeason(tags []string, season string) bool {
	return season == "" || slices.Contains(tags, season)
}

func SeasonLabel(season string) string {
	if season == "" {
		return ""
	}
	return strings.ToUpper(season[:1]) + season[1:]
}

func CurrentSeason(t time.Time, latitude float64) string {
	seasons := []string{SeasonWinter, SeasonSpring, SeasonSummer, SeasonAutumn}
	index := (int(t.Month()) % 12) / 3
	if latitude < 0 {
		index = (index + 2) % 4
	}
	return seasons[index]
}

func SeasonAt(day time.Time, home *Location) string {
	if home == nil {
		return ""
	}
	return CurrentSeason(day, home.Latitude)
}

func inSeason(o Outfit, season string) bool {
	return len(o.Seasons) == 0 || MatchesSeason(o.Seasons, season)
}
