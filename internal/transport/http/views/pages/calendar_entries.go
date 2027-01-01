package pages

import (
	"fmt"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
)

func paneQuery(week, panel bool) string {
	switch {
	case week && panel:
		return "?panel=1&view=week"
	case week:
		return "?view=week"
	case panel:
		return "?panel=1"
	default:
		return ""
	}
}

func CalendarDayEditorURL(day time.Time, week bool) string {
	return fmt.Sprintf("/calendar/days/%s/edit%s", day.Format(time.DateOnly), paneQuery(week, true))
}

func PanelSwapItemsURL(entryID uuid.UUID, week bool) string {
	return fmt.Sprintf("%s%s", SwapItemsURL(entryID), paneQuery(week, true))
}

// The pane query keeps panel=1 so undo can refresh the editor even for a change made from the rail preview.
func UndoEntryURL(day time.Time, week bool, id uuid.UUID, suffix string) string {
	return fmt.Sprintf("/calendar/days/%s/entries/%s%s%s&undo=1", day.Format(time.DateOnly), id, suffix, paneQuery(week, true))
}

func CalendarDayLink(day time.Time) string {
	return fmt.Sprintf("/calendar?day=%s", day.Format(time.DateOnly))
}

func calendarSelectionURL(anchor, day time.Time) string {
	return fmt.Sprintf("%s&day=%s", CalendarWeekLink(anchor), day.Format(time.DateOnly))
}

func calendarSelectionAttrs(href string) templ.Attributes {
	// Initialize the new page's Fill listeners in the same turn that removes the old page.
	return templ.Attributes{
		"hx-get": href, "hx-select": "#calendar-page", "hx-target": "#calendar-page",
		"hx-swap": "outerHTML settle:0ms", "hx-push-url": "true", "hx-sync": "#calendar-page:replace",
	}
}

func dayEditorOOBSwap(in DayPaneInput) string {
	if !in.Week {
		return "innerHTML"
	}
	return fmt.Sprintf(`innerHTML:#day-editor[data-calendar-editor='%s']`, in.Day.Format(time.DateOnly))
}

func entryMutationURL(day time.Time, week bool, id uuid.UUID, suffix string) string {
	if id == uuid.Nil {
		return dayURL(day, suffix, week)
	}
	return dayURL(day, fmt.Sprintf("/entries/%s%s", id, suffix), week)
}

func (in DayPaneInput) query() string {
	if in.PlanAhead {
		return "?plan_ahead=1"
	}
	return paneQuery(in.Week, in.Panel)
}

func PlanAheadUndoURL(undo string) string {
	return fmt.Sprintf("%s&plan_ahead=1", undo)
}

func planAheadPickerURL(day time.Time, try uuid.UUID) string {
	u := fmt.Sprintf("/calendar/days/%s/outfits?plan_ahead=1", day.Format(time.DateOnly))
	if try == uuid.Nil {
		return u
	}
	return fmt.Sprintf("%s&try=%s", u, try)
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
