package service

import (
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
)

const summaryIdleExamples = 2

type HomeSummaryInput struct {
	Items    []Item
	LastWorn map[uuid.UUID]time.Time
	Repairs  []Repair
	Today    time.Time
	Location *time.Location
}

type HomeSummary struct {
	Repairs *SummaryRepairs
	Laundry *SummaryLaundry
	Idle    *SummaryIdle
	Drafts  int
}

type SummaryRepairs struct {
	Open    []Repair
	Overdue int
}

type SummaryLaundry struct {
	Count        int
	Example      Item
	OldestInWash *time.Time
}

type SummaryIdle struct {
	Count    int
	Examples []Item
}

func (s HomeSummary) Empty() bool {
	return s.Repairs == nil && s.Laundry == nil && s.Idle == nil && s.Drafts == 0
}

// Counts follow the wardrobe filters each row links to (?due=1, ?notworn=1),
// so Home and the destination never disagree.
func BuildHomeSummary(in HomeSummaryInput) HomeSummary {
	s := HomeSummary{
		Repairs: SummarizeRepairs(in.Repairs, in.Today),
		Laundry: SummarizeLaundry(SummarizeLaundryInput{Items: in.Items, Today: in.Today, Location: in.Location}),
		Idle:    summaryIdle(in.Items, in.LastWorn, in.Today),
	}
	for _, item := range in.Items {
		if item.IsDraft {
			s.Drafts++
		}
	}
	return s
}

func SummarizeRepairs(repairs []Repair, today time.Time) *SummaryRepairs {
	var open []Repair
	for _, r := range repairs {
		if r.Open() {
			open = append(open, r)
		}
	}
	if len(open) == 0 {
		return nil
	}
	slices.SortStableFunc(open, func(a, b Repair) int {
		switch {
		case a.DueOn == nil && b.DueOn == nil:
			return 0
		case a.DueOn == nil:
			return 1
		case b.DueOn == nil:
			return -1
		}
		return a.DueOn.Compare(*b.DueOn)
	})
	out := &SummaryRepairs{Open: open}
	for _, r := range open {
		if r.Overdue(today) {
			out.Overdue++
		}
	}
	return out
}

type SummarizeLaundryInput struct {
	Items    []Item
	Today    time.Time
	Location *time.Location
}

func SummarizeLaundry(in SummarizeLaundryInput) *SummaryLaundry {
	due := DueForWash(in.Items, in.Today)
	if len(due) == 0 {
		return nil
	}
	out := &SummaryLaundry{Count: len(GroupCopies(due)), Example: due[0]}
	if i := slices.IndexFunc(due, func(item Item) bool { return !item.InWash }); i >= 0 {
		out.Example = due[i]
	}
	for _, item := range due {
		if !item.InWash || item.InWashSince == nil {
			continue
		}
		if out.OldestInWash == nil || item.InWashSince.Before(*out.OldestInWash) {
			out.OldestInWash = item.InWashSince
		}
	}
	if out.OldestInWash != nil && in.Location != nil {
		day := clock.TodayAt(*out.OldestInWash, in.Location)
		out.OldestInWash = &day
	}
	return out
}

func summaryIdle(items []Item, lastWorn map[uuid.UUID]time.Time, today time.Time) *SummaryIdle {
	idle := GroupCopies(NotWornSince(items, lastWorn, today.AddDate(0, 0, -NotWornDays), len(items)))
	if len(idle) == 0 {
		return nil
	}
	return &SummaryIdle{Count: len(idle), Examples: idle[:min(len(idle), summaryIdleExamples)]}
}
