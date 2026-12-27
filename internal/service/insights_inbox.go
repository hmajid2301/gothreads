package service

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
)

const cpwDeltaDays = 30

type BuildInboxInput struct {
	Today           time.Time
	Location        *time.Location
	Items           []Item
	ItemWears       []ItemWear
	OutfitWears     []OutfitWear
	Planned         []OutfitDay
	Archived        []Item
	Repairs         []Repair
	Forecast        map[string]Weather
	ColdWear        *ColdWearMatch
	Suppressed      map[string]bool
	Cleared         []InsightState
	ClearedLastWeek int
}

type InboxStrip struct {
	LoggedThisWeek   int
	WornThisMonth    int
	TotalItems       int
	Streak           int
	Washing          int
	AtRepair         int
	CostPerWear      *Money
	CostPerWearDelta *Money
}

type ClearedInsight struct {
	Key   string
	Label string
}

type InboxView struct {
	Today           time.Time
	Cards           []Insight
	Strip           InboxStrip
	Cleared         []ClearedInsight
	ClearedLastWeek int
	HasWears        bool
	Review          ReviewLink
}

func BuildInbox(in BuildInboxInput) InboxView {
	items := activeItems(in.Items)
	all := runRules(in.ruleInput(items))
	return InboxView{
		Today:           in.Today,
		Cards:           capInsights(all, in.Suppressed),
		Strip:           inboxStrip(in, items),
		Cleared:         clearedInsights(in, all),
		ClearedLastWeek: in.ClearedLastWeek,
		HasWears:        len(in.ItemWears)+len(in.OutfitWears) > 0,
		Review:          reviewLink(in.Today, in.ItemWears, in.OutfitWears),
	}
}

func inboxWithoutCards(data wardrobeData) InboxView {
	in := BuildInboxInput{Today: data.Today, Location: data.Location, Items: data.Items, ItemWears: data.ItemWears, OutfitWears: data.OutfitWears}
	return InboxView{
		Today:    in.Today,
		Strip:    inboxStrip(in, activeItems(in.Items)),
		HasWears: len(in.ItemWears)+len(in.OutfitWears) > 0,
		Review:   reviewLink(in.Today, in.ItemWears, in.OutfitWears),
	}
}

func FindInsight(in BuildInboxInput, key string) (Insight, bool) {
	for _, c := range runRules(in.ruleInput(activeItems(in.Items))) {
		if c.Key == key {
			return c, true
		}
	}
	return Insight{}, false
}

func (in BuildInboxInput) ruleInput(items []Item) RuleInput {
	return RuleInput{
		Today: in.Today, Location: in.Location, Items: items, ItemWears: in.ItemWears, Planned: in.Planned,
		Archived: in.Archived, Repairs: in.Repairs, Forecast: in.Forecast, ColdWear: in.ColdWear,
	}
}

func inboxStrip(in BuildInboxInput, items []Item) InboxStrip {
	byID := make(map[uuid.UUID]bool, len(items))
	for _, item := range items {
		byID[item.ID] = true
	}
	var wears []ItemWear
	for _, w := range in.ItemWears {
		if byID[w.ItemID] {
			wears = append(wears, w)
		}
	}

	strip := InboxStrip{TotalItems: len(items)}
	days := dressedDays(wears, in.OutfitWears)
	for d := range daysPerWeek {
		if days[in.Today.AddDate(0, 0, -d)] {
			strip.LoggedThisWeek++
		}
	}
	monthStart := time.Date(in.Today.Year(), in.Today.Month(), 1, 0, 0, 0, 0, time.UTC)
	worn := map[uuid.UUID]bool{}
	for _, w := range itemWearsBetween(wears, monthStart, in.Today.AddDate(0, 0, 1)) {
		worn[w.ItemID] = true
	}
	strip.WornThisMonth = len(worn)
	strip.Streak, _ = streaks(days, in.Today)
	for _, item := range items {
		if item.InWash {
			strip.Washing++
		}
		if item.AtRepair {
			strip.AtRepair++
		}
	}
	strip.CostPerWear, strip.CostPerWearDelta = costPerWearDelta(in, activeWears{Items: items, Wears: wears})
	return strip
}

type activeWears struct {
	Items []Item
	Wears []ItemWear
}

func costPerWearDelta(in BuildInboxInput, active activeWears) (*Money, *Money) {
	items, wears := active.Items, active.Wears
	spend, _ := dominantSpend(items, SummarizeWardrobe(SummarizeWardrobeInput{Active: items}))
	if spend == nil {
		return nil, nil
	}
	now, ok := spend.PerWear()
	if !ok {
		return nil, nil
	}

	cutoff := in.Today.AddDate(0, 0, -cpwDeltaDays)
	since := map[uuid.UUID]int{}
	for _, w := range wears {
		if w.WornOn.After(cutoff) {
			since[w.ItemID]++
		}
	}
	var past []Item
	for _, item := range items {
		if ownedSince(item, in.location()).After(cutoff) {
			continue
		}
		item.WearCount = max(item.WearCount-since[item.ID], 0)
		past = append(past, item)
	}
	for _, s := range SummarizeWardrobe(SummarizeWardrobeInput{Active: past}).Spend {
		if s.Total.Currency != now.Currency {
			continue
		}
		if then, ok := s.PerWear(); ok && then.Minor != now.Minor {
			return &now, &Money{Minor: now.Minor - then.Minor, Currency: now.Currency}
		}
	}
	return &now, nil
}

func clearedInsights(in BuildInboxInput, all []Insight) []ClearedInsight {
	headlines := make(map[string]string, len(all))
	for _, c := range all {
		headlines[c.Key] = c.Headline
	}
	names := make(map[uuid.UUID]string, len(in.Items))
	for _, item := range in.Items {
		names[item.ID] = item.Name
	}
	out := make([]ClearedInsight, 0, len(in.Cleared))
	for _, st := range in.Cleared {
		out = append(out, ClearedInsight{Key: st.Key, Label: clearedLabel(st, clearedSubject{Headline: headlines[st.Key], Name: subjectName(st.Key, names)})})
	}
	return out
}

type clearedSubject struct {
	Headline string
	Name     string
}

func subjectName(key string, names map[uuid.UUID]string) string {
	_, rest, _ := strings.Cut(key, ":")
	subject, _, _ := strings.Cut(rest, ":")
	if id, err := uuid.FromString(subject); err == nil {
		return names[id]
	}
	return ""
}

func clearedLabel(st InsightState, subject clearedSubject) string {
	headline, name := subject.Headline, subject.Name
	switch {
	case st.Action == "marked_washed":
		return "Marked the wash done"
	case st.Action == "styled" && name != "":
		return fmt.Sprintf("Styled the %s", name)
	case st.Action == "planned" && name != "":
		return fmt.Sprintf("Planned the %s", name)
	case st.Action == "logged_repair" && name != "":
		return fmt.Sprintf("Logged a repair on the %s", name)
	case headline != "":
		return headline
	case name != "":
		return fmt.Sprintf("%s: %s", InsightRuleLabel(st.Rule), name)
	default:
		return InsightRuleLabel(st.Rule)
	}
}

func (in BuildInboxInput) location() *time.Location {
	if in.Location == nil {
		return time.UTC
	}
	return in.Location
}

func (s *InsightsService) Inbox(ctx context.Context) (InboxView, error) {
	data, err := s.loadWardrobe(ctx)
	if err != nil {
		return InboxView{}, err
	}
	return s.inbox(ctx, data)
}

func (s *InsightsService) inbox(ctx context.Context, data wardrobeData) (InboxView, error) {
	in, err := s.inboxInput(ctx, data)
	if err != nil {
		return InboxView{}, err
	}
	if in.Suppressed, err = s.states.Suppressed(ctx, in.Today); err != nil {
		return InboxView{}, fmt.Errorf("failed to load suppressed insights: %w", err)
	}
	monthStart := time.Date(in.Today.Year(), in.Today.Month(), 1, 0, 0, 0, 0, time.UTC)
	if in.Cleared, err = s.states.ClearedSince(ctx, monthStart); err != nil {
		return InboxView{}, fmt.Errorf("failed to load cleared insights: %w", err)
	}
	lastWeek, err := s.states.ClearedSince(ctx, in.Today.AddDate(0, 0, -daysPerWeek))
	if err != nil {
		return InboxView{}, fmt.Errorf("failed to load last week's cleared insights: %w", err)
	}
	in.ClearedLastWeek = len(lastWeek)
	in.ColdWear = s.latestColdWear(ctx, in)
	return BuildInbox(in), nil
}

func (s *InsightsService) Card(ctx context.Context, key string) (Insight, error) {
	rule, err := InsightRule(key)
	if err != nil {
		return Insight{}, err
	}
	data, err := s.loadWardrobe(ctx)
	if err != nil {
		return Insight{}, err
	}
	in, err := s.inboxInput(ctx, data)
	if err != nil {
		return Insight{}, err
	}
	if rule == RuleColdSnap {
		in.ColdWear = s.latestColdWear(ctx, in)
	}
	card, ok := FindInsight(in, key)
	if !ok {
		return Insight{}, fmt.Errorf("%w: %q", ErrInsightNotFound, key)
	}
	return card, nil
}

func (s *InsightsService) inboxInput(ctx context.Context, data wardrobeData) (BuildInboxInput, error) {
	in := BuildInboxInput{
		Today: data.Today, Location: data.Location, Items: data.Items, ItemWears: data.ItemWears, OutfitWears: data.OutfitWears,
		Archived: data.Archived,
		Repairs:  slices.DeleteFunc(slices.Clone(data.Repairs), func(r Repair) bool { return r.ItemArchived }),
	}
	var err error
	if in.Planned, err = s.calendar.ListOutfitDays(ctx, in.Today, in.Today.AddDate(0, 0, planAheadDays-1)); err != nil {
		return in, fmt.Errorf("failed to list planned days: %w", err)
	}
	if s.weather != nil {
		if in.Forecast, err = s.weather.Forecast(ctx); err != nil {
			return in, fmt.Errorf("failed to load the forecast: %w", err)
		}
	}
	return in, nil
}

func (s *InsightsService) latestColdWear(ctx context.Context, in BuildInboxInput) *ColdWearMatch {
	if s.history == nil || len(in.ItemWears) == 0 {
		return nil
	}
	cold, coldest := coldForecast(in.Today, in.Forecast)
	if len(cold) == 0 {
		return nil
	}
	match, err := s.history.LatestColdWear(ctx, ColdWearInput{
		UserID: identity.GetFromContext(ctx).UserID, Today: in.Today, TargetLowC: coldest.weather.TempMin,
	})
	if err != nil {
		s.logger.WarnContext(ctx, "failed to load cold snap weather history", slog.Any("error", err))
		return nil
	}
	return match
}
