package pages

import (
	"fmt"
	"strings"
	"time"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

type ItemSentenceInput struct {
	WearCount int
	FirstWorn time.Time
	LastWorn  time.Time
	Net       *service.NetCost
	Today     time.Time
	Retired   bool
}

func ItemSentenceFor(item service.Item, wears []service.WearEvent, today time.Time) ItemSentenceInput {
	in := ItemSentenceInput{WearCount: item.WearCount, Net: netCost(item), Today: today, Retired: item.Archived}
	for _, wear := range wears {
		if in.FirstWorn.IsZero() || wear.WornOn.Before(in.FirstWorn) {
			in.FirstWorn = wear.WornOn
		}
		if wear.WornOn.After(in.LastWorn) {
			in.LastWorn = wear.WornOn
		}
	}
	return in
}

func itemSentence(in ItemSentenceInput) string {
	lead, count, tail := wearClause(in)
	return strings.TrimSpace(fmt.Sprintf("%s%s%s %s", lead, count, tail, costClause(in)))
}

func wearClause(in ItemSentenceInput) (lead, count, tail string) {
	switch in.WearCount {
	case 0:
		return "Not worn yet.", "", ""
	case 1:
		count = "once"
	case 2:
		count = "twice"
	default:
		count = fmt.Sprintf("%d times", in.WearCount)
	}
	switch {
	case in.LastWorn.IsZero():
		tail = "."
	case in.WearCount == 1:
		tail = fmt.Sprintf(", %s.", wornWhen(in.LastWorn, in.Today))
	default:
		tail = fmt.Sprintf(" since %s, most recently %s.", in.FirstWorn.Format("January 2006"), wornWhen(in.LastWorn, in.Today))
	}
	return "Worn ", count, tail
}

func wornWhen(day, today time.Time) string {
	days := int(calendarDay(today).Sub(calendarDay(day)).Hours() / 24)
	switch {
	case days <= 0:
		return "today"
	case days < 7:
		return fmt.Sprintf("on %s", day.Weekday())
	}
	return fmt.Sprintf("on %s", shortDate(day, today))
}

func calendarDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func costClause(in ItemSentenceInput) string {
	if in.Net == nil {
		return ""
	}
	perWear, ok := in.Net.PerWear(in.WearCount)
	if !ok {
		return ""
	}
	amount := components.MoneyPerWear(perWear)
	if in.Net.PaidOff(in.WearCount) {
		return fmt.Sprintf("%s a wear, and it's paid itself off.", amount)
	}
	if in.Retired {
		return fmt.Sprintf("%s a wear.", amount)
	}
	return fmt.Sprintf("%s a wear, so %s more and it's paid itself off.", amount, smallNumber(in.Net.WearsToPayOff(in.WearCount)))
}

var numberWords = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}

func smallNumber(n int) string {
	if n >= 0 && n < len(numberWords) {
		return numberWords[n]
	}
	return fmt.Sprintf("%d", n)
}
