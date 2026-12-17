package service

import (
	"context"
	"slices"
)

type FitLevel int

const (
	FitNone      FitLevel = 0
	FitDoesntFit FitLevel = 1
	FitBadly     FitLevel = 2
	FitWearable  FitLevel = 3
	FitWell      FitLevel = 4
	FitPerfect   FitLevel = 5
)

var FitLevels = []FitLevel{FitDoesntFit, FitBadly, FitWearable, FitWell, FitPerfect}

func (l FitLevel) Valid() bool {
	return l >= FitDoesntFit && l <= FitPerfect
}

func (l FitLevel) Label() string {
	switch l {
	case FitDoesntFit:
		return "Doesn't fit"
	case FitBadly:
		return "Fits badly"
	case FitWearable:
		return "Wearable"
	case FitWell:
		return "Fits well"
	case FitPerfect:
		return "Fits perfectly"
	}
	return ""
}

func (l FitLevel) Badge() string {
	switch l {
	case FitDoesntFit, FitBadly:
		return "bg-accent text-ink ring-ink"
	case FitWearable:
		return "bg-highlight text-ink ring-ink"
	case FitWell, FitPerfect:
		return "bg-secondary text-ink ring-ink"
	}
	return "bg-surface text-text ring-border"
}

type FitPose string

const (
	FitPoseFront   FitPose = "front"
	FitPoseBack    FitPose = "back"
	FitPoseSide    FitPose = "side"
	FitPoseArmsUp  FitPose = "arms_up"
	FitPoseSitting FitPose = "sitting"
)

var FitPoses = []FitPose{FitPoseFront, FitPoseBack, FitPoseSide, FitPoseArmsUp, FitPoseSitting}

func (p FitPose) Label() string {
	switch p {
	case FitPoseFront:
		return "Front"
	case FitPoseBack:
		return "Back"
	case FitPoseSide:
		return "Side"
	case FitPoseArmsUp:
		return "Arms up"
	case FitPoseSitting:
		return "Sitting"
	}
	return ""
}

func ParseFitPose(s string) (FitPose, bool) {
	for _, p := range FitPoses {
		if string(p) == s {
			return p, true
		}
	}
	return "", false
}

type FitSetBy string

const (
	FitSetByAI  FitSetBy = "ai"
	FitSetByYou FitSetBy = "you"
)

var MinFitChoices = []FitLevel{FitNone, FitBadly, FitWearable, FitWell, FitPerfect}

func MinFitLabel(l FitLevel) string {
	if l == FitNone {
		return "Any fit"
	}
	return l.Label()
}

func IsMainFitCategory(category string) bool {
	switch category {
	case "Tops", "Bottoms", "Outerwear", "Dresses", "Shoes":
		return true
	}
	return false
}

func OutfitFit(items []Item) FitLevel {
	fit := FitNone
	for _, item := range items {
		if !IsMainFitCategory(item.Category) || !item.Fit.Level.Valid() {
			continue
		}
		if fit == FitNone || item.Fit.Level < fit {
			fit = item.Fit.Level
		}
	}
	return fit
}

func ItemBelowMinFit(item Item, minimum FitLevel) bool {
	return minimum != FitNone && IsMainFitCategory(item.Category) && item.Fit.Level.Valid() && item.Fit.Level < minimum
}

func OutfitBelowMinFit(items []Item, minimum FitLevel) bool {
	fit := OutfitFit(items)
	return minimum != FitNone && fit != FitNone && fit < minimum
}

type MinFitReader interface {
	MinFit(ctx context.Context) (FitLevel, error)
}

type FitFilter string

const (
	FitFilterGood  FitFilter = "good"
	FitFilterPoor  FitFilter = "poor"
	FitFilterUnset FitFilter = "unset"
)

var FitFilters = []FitFilter{FitFilterGood, FitFilterPoor, FitFilterUnset}

func ParseFitFilter(s string) (FitFilter, bool) {
	f := FitFilter(s)
	if slices.Contains(FitFilters, f) {
		return f, true
	}
	return "", false
}

func (f FitFilter) Label() string {
	switch f {
	case FitFilterGood:
		return "Fits well+"
	case FitFilterPoor:
		return "Fits badly or worse"
	case FitFilterUnset:
		return "Not checked"
	}
	return ""
}

func (f FitFilter) Matches(level FitLevel) bool {
	switch f {
	case FitFilterGood:
		return level >= FitWell
	case FitFilterPoor:
		return level.Valid() && level <= FitBadly
	case FitFilterUnset:
		return !level.Valid()
	}
	return false
}

func FitFilterCounts(items []Item) map[FitFilter]int {
	counts := map[FitFilter]int{}
	for _, item := range items {
		for _, f := range FitFilters {
			if f.Matches(item.Fit.Level) {
				counts[f]++
			}
		}
	}
	return counts
}
