package pages

import (
	"fmt"
	"time"

	"gothreads/internal/service"
)

const planAheadLimit = 3

type CalendarPlanAheadInput struct {
	Today       time.Time
	Week        time.Time
	Days        []service.OutfitDay
	Tries       map[string]service.OutfitSuggestion
	Trips       []service.TripSpan
	Unavailable bool
	OOB         bool
}

func (in CalendarPlanAheadInput) dates() []time.Time {
	taken := make(map[string]bool, len(in.Days))
	for _, d := range in.Days {
		taken[d.Day.Format(time.DateOnly)] = true
	}
	var dates []time.Time
	for i := 0; i < service.ForecastDays && len(dates) < planAheadLimit; i++ {
		day := in.Today.AddDate(0, 0, i)
		if !taken[day.Format(time.DateOnly)] {
			dates = append(dates, day)
		}
	}
	return dates
}

func (in CalendarPlanAheadInput) tryOn(day time.Time) *service.OutfitSuggestion {
	if try, ok := in.Tries[day.Format(time.DateOnly)]; ok {
		return &try
	}
	return nil
}

func (in CalendarPlanAheadInput) horizon() time.Time {
	return in.Today.AddDate(0, 0, service.ForecastDays-1)
}

func (in CalendarPlanAheadInput) oobSwap() string {
	return fmt.Sprintf("outerHTML:#calendar-page[data-calendar-week='%s'] #calendar-plan-ahead", in.Week.Format(time.DateOnly))
}

func (v CalendarView) planAhead(oob bool) CalendarPlanAheadInput {
	in := v.PlanAhead
	in.Week, in.OOB = v.Grid[0], oob
	return in
}
