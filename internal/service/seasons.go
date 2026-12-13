package service

import (
	"slices"
	"strings"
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
