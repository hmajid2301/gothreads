package service

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	HomeListLimit       = 6
	NotWornDays         = 30
	rainPrecipThreshold = 40
)

func RecentOutfits(days []OutfitDay, limit int) []Outfit {
	seen := make(map[uuid.UUID]bool, limit)
	var out []Outfit
	for i := len(days) - 1; i >= 0 && len(out) < limit; i-- {
		d := days[i]
		if seen[d.OutfitID] {
			continue
		}
		seen[d.OutfitID] = true
		out = append(out, Outfit{ID: d.OutfitID, Name: d.OutfitName})
	}
	return out
}

func DueForWash(items []Item, limit int) []Item {
	var due []Item
	for _, item := range items {
		l := item.Laundry
		if item.InWash || (l.Threshold > NeverWashThreshold && l.WearsSinceWash >= l.Threshold) {
			due = append(due, item)
		}
	}
	slices.SortStableFunc(due, func(a, b Item) int {
		switch {
		case a.InWash && b.InWash:
			return 0
		case a.InWash:
			return -1
		case b.InWash:
			return 1
		}
		return cmp.Compare(b.Laundry.WearsSinceWash-b.Laundry.Threshold, a.Laundry.WearsSinceWash-a.Laundry.Threshold)
	})
	return due[:min(len(due), limit)]
}

type HomeAlternative struct {
	Outfit Outfit
	Reason string
}

func RainReady(outfit Outfit) bool {
	_, ok := rainReason(outfit)
	return ok
}

func HomeAlternatives(outfits []Outfit, today time.Time, precipChance int, limit int) []HomeAlternative {
	if limit <= 0 {
		return nil
	}

	sorted := slices.Clone(outfits)
	slices.SortStableFunc(sorted, func(a, b Outfit) int {
		switch {
		case a.LastWorn.IsZero() && b.LastWorn.IsZero():
			return 0
		case a.LastWorn.IsZero():
			return -1
		case b.LastWorn.IsZero():
			return 1
		default:
			return a.LastWorn.Compare(b.LastWorn)
		}
	})

	alts := make([]HomeAlternative, 0, len(sorted))
	promoted := -1
	if precipChance >= rainPrecipThreshold {
		for i, outfit := range sorted {
			if reason, ok := rainReason(outfit); ok {
				promoted = i
				alts = append(alts, HomeAlternative{Outfit: outfit, Reason: reason})
				break
			}
		}
	}

	for i, outfit := range sorted {
		if i == promoted {
			continue
		}
		alts = append(alts, HomeAlternative{Outfit: outfit, Reason: wearReason(outfit, today)})
	}

	return alts[:min(len(alts), limit)]
}

func rainReason(outfit Outfit) (string, bool) {
	var boots, outer bool
	for _, item := range outfit.Items {
		switch {
		case item.Category == "Outerwear":
			outer = true
		case isBoots(item):
			boots = true
		}
	}
	switch {
	case boots:
		return "Has boots, for rain", true
	case outer:
		return "Has an outer layer, for rain", true
	default:
		return "", false
	}
}

func isBoots(item Item) bool {
	return item.Category == "Shoes" && strings.Contains(strings.ToLower(item.Name), "boot")
}

func wearReason(outfit Outfit, today time.Time) string {
	if outfit.LastWorn.IsZero() {
		return "Never worn"
	}
	days := int(today.Sub(outfit.LastWorn) / (24 * time.Hour))
	return fmt.Sprintf("Last worn %d days ago", days)
}

func InSeason(items []Item, season string) []Item {
	var out []Item
	for _, item := range items {
		if item.IsDraft {
			continue
		}
		if len(item.Seasons) == 0 || MatchesSeason(item.Seasons, season) {
			out = append(out, item)
		}
	}
	return out
}

type NotWornItem struct {
	Item  Item
	Days  int
	Never bool
}

type NotWornItemsInput struct {
	Items    []Item
	LastWorn map[uuid.UUID]time.Time
	Season   string
	Today    time.Time
	Exclude  []Item
	Limit    int
}

func NotWornItems(in NotWornItemsInput) []NotWornItem {
	skip := make(map[uuid.UUID]bool, len(in.Exclude))
	for _, item := range in.Exclude {
		skip[item.ID] = true
	}
	candidates := slices.DeleteFunc(slices.Clone(in.Items), func(item Item) bool {
		return skip[item.ID] || item.InWash || item.AtRepair
	})
	stale := NotWornSince(InSeason(candidates, in.Season), in.LastWorn, in.Today.AddDate(0, 0, -NotWornDays), in.Limit)
	out := make([]NotWornItem, len(stale))
	for i, item := range stale {
		last, worn := in.LastWorn[item.ID]
		out[i] = NotWornItem{Item: item, Never: !worn}
		if worn {
			out[i].Days = int(in.Today.Sub(last) / (24 * time.Hour))
		}
	}
	return out
}

func NotWornSince(items []Item, lastWorn map[uuid.UUID]time.Time, cutoff time.Time, limit int) []Item {
	var out []Item
	for _, item := range items {
		if item.CreatedAt.After(cutoff) {
			continue
		}
		if last, ok := lastWorn[item.ID]; !ok || last.Before(cutoff) {
			out = append(out, item)
		}
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		return lastWorn[a.ID].Compare(lastWorn[b.ID])
	})
	return out[:min(len(out), limit)]
}

type WeekDay struct {
	Day     time.Time
	Entries []OutfitDay
}

func WeekStart(today time.Time) time.Time {
	offset := (int(today.Weekday()) + 6) % 7
	return today.AddDate(0, 0, -offset)
}

func WeekOf(today time.Time, entries []OutfitDay) []WeekDay {
	start := WeekStart(today)
	week := make([]WeekDay, 7)
	for i := range week {
		week[i].Day = start.AddDate(0, 0, i)
	}
	for _, e := range entries {
		i := int(e.Day.Sub(start).Hours() / 24)
		if i < 0 || i >= len(week) {
			continue
		}
		week[i].Entries = append(week[i].Entries, e)
	}
	return week
}

const layerTemp = 15

var hintHours = []int{8, 12, 15, 18, 21}

type HourHint struct {
	Hour HourWeather
	Hint string
	Rain bool
}

func HourHints(hours []HourWeather, items []Item) []HourHint {
	var layer string
	for _, item := range items {
		if hintLayer(item) {
			layer = layerWord(item)
			break
		}
	}

	var hints []HourHint
	for _, h := range hours {
		if !slices.Contains(hintHours, h.Time.Hour()) {
			continue
		}
		hint := HourHint{Hour: h}
		switch {
		case h.PrecipChance >= rainPrecipThreshold:
			hint.Rain = true
			hint.Hint = "rain likely"
		case h.Temp < layerTemp && layer != "":
			hint.Hint = fmt.Sprintf("%s on", layer)
		case h.Temp < layerTemp:
			hint.Hint = "add a layer"
		case layer != "":
			hint.Hint = fmt.Sprintf("%s off", layer)
		default:
			hint.Hint = "no layer needed"
		}
		hints = append(hints, hint)
	}
	return hints
}

func hintLayer(item Item) bool {
	if item.Category == "Outerwear" && item.OuterwearType == "" && item.OutdoorLayer == nil {
		return true
	}
	return IsOutdoorLayer(item)
}

func layerWord(item Item) string {
	switch {
	case item.OuterwearType != "":
		return strings.ToLower(item.OuterwearType)
	case item.AccessoryType != "":
		return strings.ToLower(item.AccessoryType)
	}
	words := strings.Fields(item.Name)
	if len(words) == 0 {
		return "layer"
	}
	return strings.ToLower(words[len(words)-1])
}

const (
	sentencePieceLimit   = 5
	sentenceExampleLimit = 2
	sentenceLabelLimit   = 28
)

type SentenceOutfitState int

const (
	SentenceNoOutfits SentenceOutfitState = iota
	SentenceNothingPlanned
	SentencePlanned
	SentenceWorn
)

type HomeSentenceInput struct {
	Today      time.Time
	Weather    WeatherReport
	Day        *OutfitDay
	HasOutfits bool
	Items      []Item
	LastWorn   map[uuid.UUID]time.Time
}

type SentencePiece struct {
	Item  Item
	Label string
}

type SentenceWeather struct {
	Chip   string
	Phrase string
}

type SentenceOutfit struct {
	State    SentenceOutfitState
	EntryID  uuid.UUID
	OutfitID uuid.UUID
	Name     string
	Pieces   []SentencePiece
	More     int
}

type SentenceWash struct {
	Piece  SentencePiece
	Others int
}

type SentenceNotWorn struct {
	Count    int
	Examples []SentencePiece
}

type HomeSentence struct {
	Today    time.Time
	Location string
	Weather  *SentenceWeather
	Outfit   SentenceOutfit
	Wash     *SentenceWash
	NotWorn  *SentenceNotWorn
}

func BuildHomeSentence(in HomeSentenceInput) HomeSentence {
	s := HomeSentence{
		Today:   in.Today,
		Outfit:  sentenceOutfit(in.Day, in.HasOutfits),
		Wash:    sentenceWash(in.Items),
		NotWorn: sentenceNotWorn(in.Items, in.LastWorn, in.Today),
	}
	if loc := in.Weather.Location; loc != nil {
		short, _, _ := strings.Cut(loc.Name, ",")
		s.Location = strings.TrimSpace(short)
	}
	if w := in.Weather.Weather; w != nil {
		emoji, _ := w.Condition()
		s.Weather = &SentenceWeather{Chip: fmt.Sprintf("%s %s", emoji, w.Range()), Phrase: w.Phrase()}
	}
	return s
}

func ListSep(i, n int) string {
	switch {
	case i >= n-1:
		return ""
	case i == n-2:
		return " and "
	default:
		return ", "
	}
}

func sentenceOutfit(day *OutfitDay, hasOutfits bool) SentenceOutfit {
	if day == nil {
		if hasOutfits {
			return SentenceOutfit{State: SentenceNothingPlanned}
		}
		return SentenceOutfit{State: SentenceNoOutfits}
	}
	out := SentenceOutfit{State: SentencePlanned, EntryID: day.ID, OutfitID: day.OutfitID, Name: day.OutfitName}
	if day.Status == OutfitDayWorn {
		out.State = SentenceWorn
	}
	shown := day.Items[:min(len(day.Items), sentencePieceLimit)]
	for _, item := range shown {
		out.Pieces = append(out.Pieces, sentencePiece(item))
	}
	out.More = len(day.Items) - len(shown)
	return out
}

func sentenceWash(items []Item) *SentenceWash {
	var due []Item
	for _, item := range items {
		l := item.Laundry
		if !item.InWash && !item.IsDraft && l.Threshold > NeverWashThreshold && l.WearsSinceWash >= l.Threshold {
			due = append(due, item)
		}
	}
	if len(due) == 0 {
		return nil
	}
	slices.SortStableFunc(due, func(a, b Item) int {
		return cmp.Compare(b.Laundry.WearsSinceWash-b.Laundry.Threshold, a.Laundry.WearsSinceWash-a.Laundry.Threshold)
	})
	return &SentenceWash{Piece: sentencePiece(due[0]), Others: len(due) - 1}
}

func sentenceNotWorn(items []Item, lastWorn map[uuid.UUID]time.Time, today time.Time) *SentenceNotWorn {
	stale := GroupCopies(NotWornSince(items, lastWorn, today.AddDate(0, 0, -NotWornDays), len(items)))
	if len(stale) == 0 {
		return nil
	}
	out := &SentenceNotWorn{Count: len(stale)}
	for _, item := range stale[:min(len(stale), sentenceExampleLimit)] {
		out.Examples = append(out.Examples, sentencePiece(item))
	}
	return out
}

func sentencePiece(item Item) SentencePiece {
	label := strings.ToLower(strings.TrimSpace(item.Name))
	if runes := []rune(label); len(runes) > sentenceLabelLimit {
		cut := string(runes[:sentenceLabelLimit-1])
		if i := strings.LastIndex(cut, " "); i > 0 {
			cut = cut[:i]
		}
		label = fmt.Sprintf("%s…", strings.TrimRight(cut, " ,-"))
	}
	return SentencePiece{Item: item, Label: label}
}
