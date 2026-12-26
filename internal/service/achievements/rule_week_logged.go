package achievements

import (
	"context"
	"time"
)

const KindWeekLogged Kind = "week_logged"

const weekDays = 7

func init() { register(weekLogged{}) }

type weekLogged struct{}

func (weekLogged) Kind() Kind { return KindWeekLogged }

// Evaluate awards every seventh day of a run of logged days, so a 14-day run earns two. Counting restarts after an
// already-awarded week, so backfilling a day before a rewarded streak does not award the same days again.
func (weekLogged) Evaluate(_ context.Context, snap Snapshot) ([]Award, error) {
	var awards []Award
	for _, run := range loggedRuns(snap) {
		ends, _ := weekEnds(run, snap.WeeksLogged)
		for _, i := range ends {
			awards = append(awards, Award{
				Kind: KindWeekLogged, RefKey: dayKey(run[i]),
				Payload:  map[string]any{"from": dayKey(run[i-weekDays+1])},
				EarnedOn: run[i],
			})
		}
	}
	return awards, nil
}

func (weekLogged) Progress(_ context.Context, snap Snapshot) []Progress {
	runs := loggedRuns(snap)
	if len(runs) == 0 {
		return nil
	}
	last := runs[len(runs)-1]
	if snap.Today.Sub(last[len(last)-1]).Hours() > 24 {
		return nil
	}
	_, next := weekEnds(last, snap.WeeksLogged)
	return []Progress{{Kind: KindWeekLogged, Label: "Days logged in a row", Current: len(last) - next, Target: weekDays}}
}

// weekEnds returns the run indexes that close a new week, skipping any window that overlaps an earned week,
// and the index where the next week would start counting.
func weekEnds(run, earned []time.Time) ([]int, int) {
	var ends []int
	start := 0
	for start+weekDays <= len(run) {
		end := start + weekDays - 1
		if last, ok := lastOverlap(earned, run[start], run[end]); ok {
			start = int(last.Sub(run[0]).Hours()/24) + 1
			continue
		}
		ends = append(ends, end)
		start = end + 1
	}
	return ends, min(start, len(run))
}

func lastOverlap(earned []time.Time, from, to time.Time) (time.Time, bool) {
	var last time.Time
	found := false
	for _, e := range earned {
		if !e.Before(from) && !e.AddDate(0, 0, 1-weekDays).After(to) {
			last, found = e, true
		}
	}
	return last, found
}

func loggedRuns(snap Snapshot) [][]time.Time {
	var runs [][]time.Time
	for _, e := range snap.Entries {
		if len(runs) == 0 {
			runs = append(runs, []time.Time{e.WornOn})
			continue
		}
		run := runs[len(runs)-1]
		last := run[len(run)-1]
		switch {
		case e.WornOn.Equal(last):
		case e.WornOn.Equal(last.AddDate(0, 0, 1)):
			runs[len(runs)-1] = append(run, e.WornOn)
		default:
			runs = append(runs, []time.Time{e.WornOn})
		}
	}
	return runs
}
