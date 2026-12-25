package pages

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
)

type BuilderTrip struct {
	TripID            uuid.UUID
	Destination       string
	Day               time.Time
	Version           int64
	Weather           *service.Weather
	Days              []service.TripDay
	BagItemIDs        []uuid.UUID
	WearForecast      map[uuid.UUID]int
	BagShoes, ShoeCap int
}

func (t BuilderTrip) dayURL(day time.Time, action string) string {
	return fmt.Sprintf("/trips/%s/days/%s/%s", t.TripID, day.Format(time.DateOnly), action)
}

func (t BuilderTrip) buildURL() string { return t.dayURL(t.Day, "build") }

func (t BuilderTrip) backURL() string {
	return fmt.Sprintf("%s#%s", TripURL(t.TripID), TripDayAnchor(t.Day))
}

func (t BuilderTrip) inBag(id uuid.UUID) bool { return slices.Contains(t.BagItemIDs, id) }

func (t BuilderTrip) submitLabel(mobile bool) string {
	if mobile {
		return fmt.Sprintf("Save & plan %s", t.Day.Format("Mon 2"))
	}
	return fmt.Sprintf("Save outfit & plan %s", t.Day.Format("Mon 2"))
}

func (t BuilderTrip) eyebrow() string {
	return fmt.Sprintf("%s · %s", t.Destination, t.Day.Format("Mon 2 Jan"))
}

func builderTripDayKind(day service.TripDay) string {
	switch {
	case day.Proposed:
		return "proposed"
	case day.OutfitID != uuid.Nil:
		return "planned"
	default:
		return "empty"
	}
}

func builderTripDayClass(day service.TripDay, current bool) string {
	switch {
	case current:
		return "bg-primary text-ink border-border"
	case day.Proposed:
		return "bg-highlight text-ink border-border border-dashed"
	case day.OutfitID != uuid.Nil:
		return "bg-card text-foreground border-border"
	default:
		return "bg-transparent text-muted-foreground border-border-soft border-dashed"
	}
}

func builderTripDayMark(day service.TripDay) string {
	switch {
	case day.Proposed:
		return "✨"
	case day.OutfitID != uuid.Nil:
		return "✓"
	default:
		return ""
	}
}

type builderTripWarning struct {
	ItemID uuid.UUID
	Text   string
}

func builderTripWarnings(items []service.Item, trip *BuilderTrip) []builderTripWarning {
	var warnings []builderTripWarning
	for _, item := range items {
		limit := item.Laundry.Threshold
		if wears := trip.WearForecast[item.ID]; limit > 0 && wears > limit {
			warnings = append(warnings, builderTripWarning{ItemID: item.ID, Text: fmt.Sprintf("%s: this makes %d wears, over limit %d", item.Name, wears, limit)})
		}
	}
	return warnings
}

func builderItemDueWash(item service.Item) bool {
	return item.Laundry.Threshold > 0 && item.Laundry.WearsSinceWash >= item.Laundry.Threshold
}

func builderTripState(in OutfitBuilderInput) string {
	trip := in.Trip
	if trip == nil {
		return ""
	}
	bag := make([]string, len(trip.BagItemIDs))
	for i, id := range trip.BagItemIDs {
		bag[i] = id.String()
	}
	over := []string{}
	for _, warning := range builderTripWarnings(in.Items, trip) {
		over = append(over, warning.ItemID.String())
	}
	bagJSON, _ := json.Marshal(bag)
	overJSON, _ := json.Marshal(over)
	return fmt.Sprintf(`, bagIds: %s, overIds: %s, bagShoes: %d, bagOnly: %t, tripGo: '', %s, get bagAfter() { return new Set([...this.bagIds, ...this.selectedItems.map(i => i.id)]).size }, get overCount() { return this.selectedItems.filter(i => this.overIds.includes(i.id)).length }, get shoesAfter() { return this.bagShoes + this.selectedItems.filter(i => i.category === 'Shoes' && !this.bagIds.includes(i.id)).length }`,
		bagJSON, overJSON, trip.BagShoes, len(bag) > 0, builderTripLeave(in.mode()))
}

func builderTripLeave(mode builderMode) string {
	if mode == builderModeEdit {
		return "tripLeave(url) { if (this.dirty) this.leaveTo = url; else location.href = url }"
	}
	return "tripLeave(url) { if (!this.dirty) { location.href = url; return } this.tripGo = url; this.$dispatch('trip-flush') }"
}

const builderTripArrived = "if ($event.detail.requestConfig?.triggeringEvent?.type === 'trip-flush' && tripGo) { const go = tripGo; tripGo = ''; if ($event.detail.successful) location.href = go }"

func TripDays(trip service.Trip) []service.TripDay {
	return TripView{Trip: trip}.days()
}

func (t BuilderTrip) railItems(items []service.Item, day service.TripDay) []service.Item {
	var out []service.Item
	for _, item := range items {
		if slices.Contains(day.ItemIDs, item.ID) && len(out) < 2 {
			out = append(out, item)
		}
	}
	return out
}

func (t BuilderTrip) awayOn(ctx context.Context, items []service.Item, day service.TripDay) []service.Item {
	if day.Status == service.OutfitDayWorn {
		return nil
	}
	var inDay []service.Item
	for _, item := range items {
		if slices.Contains(day.ItemIDs, item.ID) {
			inDay = append(inDay, item)
		}
	}
	return service.AwayItems(inDay, day.Date, clock.Today(ctx))
}

func repairWarningTitle(items []service.Item) string {
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.Name
	}
	return fmt.Sprintf("%s at repair", strings.Join(names, ", "))
}

func builderSuggestURL(trip *BuilderTrip) string {
	if trip == nil {
		return "/outfits/suggest"
	}
	return trip.dayURL(trip.Day, "suggest")
}

func builderSuggestFields(trip *BuilderTrip) string {
	if trip == nil {
		return builderSuggestInclude
	}
	return fmt.Sprintf("%s, #trip-bag-only", builderSuggestInclude)
}

func builderItemShow(trip *BuilderTrip) string {
	const collection = " && (!onlyCollection || $el.dataset.collectionMember === 'true')"
	if trip == nil {
		return "matches($el, q)" + collection
	}
	return "matches($el, q) && (!bagOnly || $el.dataset.inBag === 'true')" + collection
}

func builderSubmitID(mobile bool) string {
	if mobile {
		return "builder-submit-mobile"
	}
	return "builder-submit"
}
