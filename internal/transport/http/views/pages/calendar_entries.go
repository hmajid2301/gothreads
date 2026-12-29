package pages

import (
	"fmt"
	"time"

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

// The pane query keeps panel=1 because an undo re-renders the drawer, even when the change came from the board.
func UndoEntryURL(day time.Time, week bool, id uuid.UUID, suffix string) string {
	return fmt.Sprintf("/calendar/days/%s/entries/%s%s%s&undo=1", day.Format(time.DateOnly), id, suffix, paneQuery(week, true))
}

func CalendarDayLink(day time.Time, week bool) string {
	if week {
		return fmt.Sprintf("/calendar?view=week&day=%s", day.Format(time.DateOnly))
	}
	return fmt.Sprintf("/calendar?day=%s", day.Format(time.DateOnly))
}

func entryMutationURL(day time.Time, week bool, id uuid.UUID, suffix string) string {
	if id == uuid.Nil {
		return dayURL(day, suffix, week)
	}
	return dayURL(day, fmt.Sprintf("/entries/%s%s", id, suffix), week)
}

func (in DayPaneInput) query() string {
	return paneQuery(in.Week, in.Panel)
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
