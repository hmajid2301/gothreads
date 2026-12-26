package pages

import (
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
)

func calendarDayEditorURL(day time.Time, week bool) string {
	return dayURL(day, "/edit", week)
}

func DayPanelURL(day time.Time) string {
	return fmt.Sprintf("/calendar/days/%s/edit?panel=1", day.Format(time.DateOnly))
}

func PanelSwapItemsURL(entryID uuid.UUID) string {
	return fmt.Sprintf("%s?panel=1", SwapItemsURL(entryID))
}

func dayPushURL(day time.Time) string {
	return fmt.Sprintf("/calendar?day=%s", day.Format(time.DateOnly))
}

func entryMutationURL(day time.Time, week bool, id uuid.UUID, suffix string) string {
	if id == uuid.Nil {
		return dayURL(day, suffix, week)
	}
	return dayURL(day, fmt.Sprintf("/entries/%s%s", id, suffix), week)
}

func (in DayPaneInput) query() string {
	switch {
	case in.Week:
		return "?view=week"
	case in.Panel:
		return "?panel=1"
	default:
		return ""
	}
}

func (in DayPaneInput) entryURL(id uuid.UUID, suffix string) string {
	if id == uuid.Nil {
		return fmt.Sprintf("/calendar/days/%s%s%s", in.Day.Format(time.DateOnly), suffix, in.query())
	}
	return fmt.Sprintf("/calendar/days/%s/entries/%s%s%s", in.Day.Format(time.DateOnly), id, suffix, in.query())
}

func (in DayPaneInput) entriesURL() string {
	return fmt.Sprintf("/calendar/entries%s", in.query())
}

func calendarCover(entry service.OutfitDay) string {
	if entry.Cover != "" {
		return entry.Cover
	}
	return entry.OutfitCover
}
