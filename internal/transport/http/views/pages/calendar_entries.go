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

func entryMutationURL(day time.Time, week bool, id uuid.UUID, suffix string) string {
	if id == uuid.Nil {
		return dayURL(day, suffix, week)
	}
	return dayURL(day, fmt.Sprintf("/entries/%s%s", id, suffix), week)
}

func calendarCover(entry service.OutfitDay) string {
	if entry.Cover != "" {
		return entry.Cover
	}
	return entry.OutfitCover
}
