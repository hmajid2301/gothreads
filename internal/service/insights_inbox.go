package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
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
		Archived: in.Archived, Repairs: in.Repairs, Forecast: in.Forecast,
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
	in, err := s.inboxInput(ctx)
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
	return BuildInbox(in), nil
}

func (s *InsightsService) Card(ctx context.Context, key string) (Insight, error) {
	if _, err := InsightRule(key); err != nil {
		return Insight{}, err
	}
	in, err := s.inboxInput(ctx)
	if err != nil {
		return Insight{}, err
	}
	card, ok := FindInsight(in, key)
	if !ok {
		return Insight{}, fmt.Errorf("%w: %q", ErrInsightNotFound, key)
	}
	return card, nil
}

func (s *InsightsService) inboxInput(ctx context.Context) (BuildInboxInput, error) {
	loc := clock.Location(ctx)
	in := BuildInboxInput{Today: clock.TodayAt(s.now(), loc), Location: loc}
	items, err := s.items.ListItems(ctx)
	if err != nil {
		return in, fmt.Errorf("failed to list items: %w", err)
	}
	if s.costs != nil {
		if items, err = s.costs.AttachRepairCosts(ctx, items); err != nil {
			return in, fmt.Errorf("failed to attach repair costs: %w", err)
		}
	}
	in.Items = items
	if in.ItemWears, err = s.store.ListItemWearsSince(ctx, time.Time{}); err != nil {
		return in, fmt.Errorf("failed to list item wears: %w", err)
	}
	if in.OutfitWears, err = s.store.ListOutfitWearsSince(ctx, time.Time{}); err != nil {
		return in, fmt.Errorf("failed to list outfit wears: %w", err)
	}
	if in.Planned, err = s.calendar.ListOutfitDays(ctx, in.Today, in.Today.AddDate(0, 0, planAheadDays-1)); err != nil {
		return in, fmt.Errorf("failed to list planned days: %w", err)
	}
	return s.loadRuleExtras(ctx, in)
}

func (s *InsightsService) loadRuleExtras(ctx context.Context, in BuildInboxInput) (BuildInboxInput, error) {
	var err error
	if s.archived != nil {
		if in.Archived, err = s.archived.ListArchivedItems(ctx); err != nil {
			return in, fmt.Errorf("failed to list archived items: %w", err)
		}
	}
	if s.repairs != nil {
		if in.Repairs, err = s.repairs.ListRepairs(ctx, RepairFilter{}); err != nil {
			return in, fmt.Errorf("failed to list repairs: %w", err)
		}
	}
	if s.weather != nil {
		if in.Forecast, err = s.weather.Forecast(ctx); err != nil {
			return in, fmt.Errorf("failed to load the forecast: %w", err)
		}
	}
	return in, nil
}
