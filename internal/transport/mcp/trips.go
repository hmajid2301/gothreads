package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/identity"
	"gothreads/internal/service"
)

type TripService interface {
	List(ctx context.Context, owner uuid.UUID) ([]service.Trip, error)
	Get(ctx context.Context, owner, tripID uuid.UUID) (service.Trip, error)
	Create(ctx context.Context, owner uuid.UUID, settings service.TripSettings) (service.Trip, error)
	UpdateSettings(ctx context.Context, owner, tripID uuid.UUID, expectedVersion int64, settings service.TripSettings, allowDrop bool) (service.Trip, error)
	Delete(ctx context.Context, owner, tripID uuid.UUID) error
	SetLookFromOutfit(ctx context.Context, input service.SetTripOutfitInput) (service.Trip, error)
	ClearTripDay(ctx context.Context, input service.ClearTripDayInput) (service.Trip, error)
	AddTripExtras(ctx context.Context, input service.AddTripExtrasInput) (service.Trip, error)
	SetExtra(ctx context.Context, owner, tripID uuid.UUID, version int64, itemID uuid.UUID, extra bool) (service.Trip, error)
	SetPacking(ctx context.Context, owner, tripID, itemID uuid.UUID, worn, packed bool) (service.Trip, error)
	SetPacked(ctx context.Context, input service.SetTripPackedInput) (service.Trip, error)
}

const (
	maxTripDays        = 14
	maxTripDestination = 200
	maxTripPrompt      = 2000
)

var tripBags = []string{string(service.TripBagPersonalItem), string(service.TripBagCarryOn), string(service.TripBagChecked)}

type trip struct {
	ID          string `json:"id"`
	Destination string `json:"destination"`
	Depart      string `json:"depart"`
	Return      string `json:"return"`
	Bag         string `json:"bag"`
	ShoeCap     int    `json:"shoe_cap"`
	Prompt      string `json:"prompt,omitempty"`
	DayCount    int    `json:"day_count"`
	PlannedDays int    `json:"planned_days"`
}

type tripItem struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Category string `json:"category,omitempty"`
}

type tripDay struct {
	Date     string     `json:"date"`
	Status   string     `json:"status"`
	OutfitID string     `json:"outfit_id,omitempty"`
	Name     string     `json:"name,omitempty"`
	Items    []tripItem `json:"items"`
}

type tripPackingRow struct {
	tripItem
	Uses   int      `json:"uses"`
	Days   []string `json:"days,omitempty"`
	Extra  bool     `json:"extra"`
	Worn   bool     `json:"worn"`
	Packed bool     `json:"packed"`
}

type tripPacking struct {
	Items       []tripPackingRow `json:"items"`
	ToPack      int              `json:"to_pack"`
	Packed      int              `json:"packed"`
	Worn        int              `json:"worn"`
	Shoes       int              `json:"shoes"`
	OverShoeCap bool             `json:"over_shoe_cap"`
}

type tripDetail struct {
	trip
	OverlapsWith string      `json:"overlaps_with,omitempty"`
	Days         []tripDay   `json:"days"`
	Packing      tripPacking `json:"packing"`
}

type tripsOutput struct {
	Trips []trip `json:"trips"`
}

type tripIDInput struct {
	TripID string `json:"trip_id" jsonschema:"trip UUID"`
}

type createTripInput struct {
	Destination string `json:"destination" jsonschema:"where the trip goes, up to 200 chars"`
	Depart      string `json:"depart" jsonschema:"YYYY-MM-DD"`
	Return      string `json:"return" jsonschema:"YYYY-MM-DD, on or after depart; a trip lasts at most 14 days"`
	Bag         string `json:"bag,omitempty" jsonschema:"personal_item, carry_on or checked; defaults to carry_on"`
	ShoeCap     *int   `json:"shoe_cap,omitempty" jsonschema:"most pairs of shoes to bring; defaults to 1 for personal_item and 2 otherwise"`
	Prompt      string `json:"prompt,omitempty" jsonschema:"notes for the trip plan, up to 2000 chars"`
}

type updateTripInput struct {
	TripID      string  `json:"trip_id" jsonschema:"trip UUID"`
	Destination *string `json:"destination,omitempty" jsonschema:"up to 200 chars; cannot be empty"`
	Depart      *string `json:"depart,omitempty" jsonschema:"YYYY-MM-DD"`
	Return      *string `json:"return,omitempty" jsonschema:"YYYY-MM-DD"`
	Bag         *string `json:"bag,omitempty" jsonschema:"personal_item, carry_on or checked"`
	ShoeCap     *int    `json:"shoe_cap,omitempty" jsonschema:"most pairs of shoes to bring; 0 goes back to the bag's default"`
	Prompt      *string `json:"prompt,omitempty" jsonschema:"up to 2000 chars; empty string clears"`
	DropLooks   bool    `json:"drop_looks,omitempty" jsonschema:"allow new dates that delete proposed looks outside the trip"`
}

func (in updateTripInput) empty() bool {
	return in.Destination == nil && in.Depart == nil && in.Return == nil && in.Bag == nil && in.ShoeCap == nil && in.Prompt == nil
}

type tripDayInput struct {
	TripID   string `json:"trip_id" jsonschema:"trip UUID"`
	Date     string `json:"date" jsonschema:"YYYY-MM-DD, within the trip"`
	OutfitID string `json:"outfit_id" jsonschema:"UUID of a saved outfit"`
}

type clearTripDayInput struct {
	TripID string `json:"trip_id" jsonschema:"trip UUID"`
	Date   string `json:"date" jsonschema:"YYYY-MM-DD, within the trip"`
}

type addTripExtrasInput struct {
	TripID  string   `json:"trip_id" jsonschema:"trip UUID"`
	ItemIDs []string `json:"item_ids" jsonschema:"item UUIDs to bring"`
	Packed  bool     `json:"packed,omitempty" jsonschema:"mark them as already packed"`
}

type setTripPackingInput struct {
	TripID  string   `json:"trip_id" jsonschema:"trip UUID"`
	ItemIDs []string `json:"item_ids" jsonschema:"UUIDs of items on the trip's packing list"`
	Worn    *bool    `json:"worn,omitempty" jsonschema:"worn while travelling, so not packed"`
	Packed  *bool    `json:"packed,omitempty" jsonschema:"in the bag; a worn piece can't be packed unless worn is false"`
}

type removeTripExtraInput struct {
	TripID string `json:"trip_id" jsonschema:"trip UUID"`
	ItemID string `json:"item_id" jsonschema:"item UUID"`
}

func (t *tools) registerTrips(srv *mcp.Server, readOnly *mcp.ToolAnnotations, write func(string, bool) *mcp.ToolAnnotations) {
	if t.trips == nil {
		return
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_trips", Annotations: readOnly,
		Description: "List the user's trips with their dates, bag, and how many of their days have an outfit.",
	}, t.listTrips)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_trip", Annotations: readOnly,
		Description: "Get one trip with its planned days and packing list. A trip day is the calendar day: a planned or worn day shows the day's calendar outfits, " +
			"and a proposed day is an AI-suggested look that isn't on the calendar yet. The packing list has every item used on a day or added as an extra, " +
			"with uses, extra, packed and worn (worn while travelling, so not packed).",
	}, t.getTrip)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "create_trip", Annotations: write("Create trip", false),
		Description: "Create a trip from a destination and departure and return dates (at most 14 days, not overlapping another trip). Returns the trip. Requires write access.",
	}, t.createTrip)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "update_trip", Annotations: write("Update trip", true),
		Description: "Edit a trip's destination, dates, bag, shoe cap or prompt. Only the fields you send change. New dates that leave proposed looks outside the trip " +
			"fail unless drop_looks is true, which deletes those looks. Calendar outfits on days outside the new dates stay on the calendar. Returns the updated trip. Requires write access.",
	}, t.updateTrip)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "delete_trip",
		Annotations: &mcp.ToolAnnotations{
			Title: "Delete trip", IdempotentHint: true, DestructiveHint: new(true), OpenWorldHint: new(false),
		},
		Description: "Permanently delete a trip, its proposed looks and packing list. Outfits planned or worn on its days stay on the calendar. Requires write access.",
	}, t.deleteTrip)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_trip_day", Annotations: write("Plan outfit for a trip day", true),
		Description: "Put a saved outfit on a trip day. A trip day is the calendar day, so this sets the day's main calendar outfit, like set_calendar_day but replacing the main outfit: " +
			"future days are planned, today or earlier are marked worn. Any proposed look for the day goes. Returns the updated trip. Requires write access.",
	}, t.setTripDay)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "clear_trip_day", Annotations: write("Clear trip day", true),
		Description: "Clear a trip day: the day's main calendar outfit comes off the calendar and any proposed look for the day goes. Other outfits on the day stay. " +
			"Returns the updated trip. Requires write access.",
	}, t.clearTripDay)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "add_trip_extras", Annotations: write("Add trip extras", true),
		Description: "Add items to a trip's packing list as extras, pieces to bring that no planned day uses. Items already on the list become extras. Returns the updated trip. Requires write access.",
	}, t.addTripExtras)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "remove_trip_extra", Annotations: write("Remove trip extra", true),
		Description: "Stop bringing an item as an extra. It stays on the packing list while a planned day uses it. Returns the updated trip. Requires write access.",
	}, t.removeTripExtra)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_trip_packing", Annotations: write("Set trip packing", true),
		Description: "Mark packing-list items as worn while travelling or packed. Only the flags you send change; a worn piece isn't packed. " +
			"Items must already be on the list. Returns the updated trip. Requires write access.",
	}, t.setTripPacking)
}

func (t *tools) listTrips(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, tripsOutput, error) {
	found, err := t.trips.List(ctx, identity.MustGetFromContext(ctx).UserID)
	if err != nil {
		return nil, tripsOutput{}, t.toolError(ctx, "list_trips", err)
	}
	out := tripsOutput{Trips: make([]trip, len(found))}
	for i, tr := range found {
		out.Trips[i] = toTrip(tr)
	}
	return nil, out, nil
}

func (t *tools) getTrip(ctx context.Context, _ *mcp.CallToolRequest, in tripIDInput) (*mcp.CallToolResult, tripDetail, error) {
	id, err := parseID(in.TripID)
	if err != nil {
		return nil, tripDetail{}, err
	}
	found, err := t.trips.Get(ctx, identity.MustGetFromContext(ctx).UserID, id)
	if err != nil {
		return nil, tripDetail{}, t.toolError(ctx, "get_trip", err)
	}
	return nil, toTripDetail(found), nil
}

func (t *tools) createTrip(ctx context.Context, _ *mcp.CallToolRequest, in createTripInput) (*mcp.CallToolResult, tripDetail, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, tripDetail{}, err
	}
	settings := service.TripSettings{Destination: in.Destination, Bag: service.TripBag(in.Bag), ShoeCap: in.ShoeCap, Prompt: in.Prompt}
	if settings.Bag == "" {
		settings.Bag = service.TripBagCarryOn
	}
	var err error
	if settings.Depart, err = parseDate(in.Depart); err != nil {
		return nil, tripDetail{}, err
	}
	if settings.Return, err = parseDate(in.Return); err != nil {
		return nil, tripDetail{}, err
	}
	if settings, err = validTripSettings(settings); err != nil {
		return nil, tripDetail{}, err
	}
	created, err := t.trips.Create(ctx, identity.MustGetFromContext(ctx).UserID, settings)
	if err != nil {
		return nil, tripDetail{}, t.toolError(ctx, "create_trip", err)
	}
	return nil, toTripDetail(created), nil
}

func (t *tools) updateTrip(ctx context.Context, _ *mcp.CallToolRequest, in updateTripInput) (*mcp.CallToolResult, tripDetail, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, tripDetail{}, err
	}
	if in.empty() {
		return nil, tripDetail{}, fmt.Errorf("%w: send at least one field to change", errInvalidInput)
	}
	current, err := t.currentTrip(ctx, "update_trip", in.TripID)
	if err != nil {
		return nil, tripDetail{}, err
	}
	settings := current.Settings
	if in.Destination != nil {
		settings.Destination = *in.Destination
	}
	if in.Depart != nil {
		if settings.Depart, err = parseDate(*in.Depart); err != nil {
			return nil, tripDetail{}, err
		}
	}
	if in.Return != nil {
		if settings.Return, err = parseDate(*in.Return); err != nil {
			return nil, tripDetail{}, err
		}
	}
	if in.Bag != nil {
		settings.Bag = service.TripBag(*in.Bag)
	}
	if in.ShoeCap != nil {
		settings.ShoeCap = in.ShoeCap
		if *in.ShoeCap == 0 {
			settings.ShoeCap = nil
		}
	}
	if in.Prompt != nil {
		settings.Prompt = *in.Prompt
	}
	if settings, err = validTripSettings(settings); err != nil {
		return nil, tripDetail{}, err
	}
	owner := identity.MustGetFromContext(ctx).UserID
	updated, err := t.trips.UpdateSettings(ctx, owner, current.ID, current.PlanVersion, settings, in.DropLooks)
	if err != nil {
		return nil, tripDetail{}, t.toolError(ctx, "update_trip", err)
	}
	return nil, toTripDetail(updated), nil
}

func (t *tools) deleteTrip(ctx context.Context, _ *mcp.CallToolRequest, in tripIDInput) (*mcp.CallToolResult, okOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, okOutput{}, err
	}
	id, err := parseID(in.TripID)
	if err != nil {
		return nil, okOutput{}, err
	}
	if err := t.trips.Delete(ctx, identity.MustGetFromContext(ctx).UserID, id); err != nil {
		return nil, okOutput{}, t.toolError(ctx, "delete_trip", err)
	}
	return nil, okOutput{OK: true}, nil
}

func (t *tools) setTripDay(ctx context.Context, _ *mcp.CallToolRequest, in tripDayInput) (*mcp.CallToolResult, tripDetail, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, tripDetail{}, err
	}
	day, err := parseDate(in.Date)
	if err != nil {
		return nil, tripDetail{}, err
	}
	outfitID, err := parseID(in.OutfitID)
	if err != nil {
		return nil, tripDetail{}, err
	}
	edit, err := t.tripDayEdit(ctx, "set_trip_day", in.TripID, day)
	if err != nil {
		return nil, tripDetail{}, err
	}
	updated, err := t.trips.SetLookFromOutfit(ctx, service.SetTripOutfitInput{TripPlanEdit: edit, Day: day, Today: t.today(ctx), OutfitID: outfitID})
	if err != nil {
		return nil, tripDetail{}, t.toolError(ctx, "set_trip_day", err)
	}
	return nil, toTripDetail(updated), nil
}

func (t *tools) clearTripDay(ctx context.Context, _ *mcp.CallToolRequest, in clearTripDayInput) (*mcp.CallToolResult, tripDetail, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, tripDetail{}, err
	}
	day, err := parseDate(in.Date)
	if err != nil {
		return nil, tripDetail{}, err
	}
	edit, err := t.tripDayEdit(ctx, "clear_trip_day", in.TripID, day)
	if err != nil {
		return nil, tripDetail{}, err
	}
	updated, err := t.trips.ClearTripDay(ctx, service.ClearTripDayInput{TripPlanEdit: edit, Day: day})
	if err != nil {
		return nil, tripDetail{}, t.toolError(ctx, "clear_trip_day", err)
	}
	return nil, toTripDetail(updated), nil
}

func (t *tools) addTripExtras(ctx context.Context, _ *mcp.CallToolRequest, in addTripExtrasInput) (*mcp.CallToolResult, tripDetail, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, tripDetail{}, err
	}
	ids, err := parseIDs(in.ItemIDs)
	if err != nil {
		return nil, tripDetail{}, err
	}
	if len(ids) == 0 || len(ids) > service.MaxBulkItems {
		return nil, tripDetail{}, fmt.Errorf("%w: item_ids needs 1 to %d ids", errInvalidInput, service.MaxBulkItems)
	}
	current, err := t.currentTrip(ctx, "add_trip_extras", in.TripID)
	if err != nil {
		return nil, tripDetail{}, err
	}
	updated, err := t.trips.AddTripExtras(ctx, service.AddTripExtrasInput{TripPlanEdit: planEdit(ctx, current), ItemIDs: ids, Packed: in.Packed})
	if err != nil {
		return nil, tripDetail{}, t.toolError(ctx, "add_trip_extras", err)
	}
	return nil, toTripDetail(updated), nil
}

func (t *tools) removeTripExtra(ctx context.Context, _ *mcp.CallToolRequest, in removeTripExtraInput) (*mcp.CallToolResult, tripDetail, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, tripDetail{}, err
	}
	itemID, err := parseID(in.ItemID)
	if err != nil {
		return nil, tripDetail{}, err
	}
	current, err := t.currentTrip(ctx, "remove_trip_extra", in.TripID)
	if err != nil {
		return nil, tripDetail{}, err
	}
	edit := planEdit(ctx, current)
	updated, err := t.trips.SetExtra(ctx, edit.Owner, edit.TripID, edit.ExpectedVersion, itemID, false)
	if err != nil {
		return nil, tripDetail{}, t.toolError(ctx, "remove_trip_extra", err)
	}
	return nil, toTripDetail(updated), nil
}

func (t *tools) setTripPacking(ctx context.Context, _ *mcp.CallToolRequest, in setTripPackingInput) (*mcp.CallToolResult, tripDetail, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, tripDetail{}, err
	}
	if in.Worn == nil && in.Packed == nil {
		return nil, tripDetail{}, fmt.Errorf("%w: send worn, packed or both", errInvalidInput)
	}
	if in.Worn != nil && *in.Worn && in.Packed != nil && *in.Packed {
		return nil, tripDetail{}, fmt.Errorf("%w: a worn piece isn't packed", errInvalidInput)
	}
	ids, err := parseIDs(in.ItemIDs)
	if err != nil {
		return nil, tripDetail{}, err
	}
	if len(ids) == 0 || len(ids) > service.MaxBulkItems {
		return nil, tripDetail{}, fmt.Errorf("%w: item_ids needs 1 to %d ids", errInvalidInput, service.MaxBulkItems)
	}
	current, err := t.currentTrip(ctx, "set_trip_packing", in.TripID)
	if err != nil {
		return nil, tripDetail{}, err
	}
	pieces := make(map[uuid.UUID]service.TripPiece)
	for _, row := range service.BuildPacking(current).Rows {
		pieces[row.Piece.Item.ID] = row.Piece
	}
	for _, id := range ids {
		piece, ok := pieces[id]
		switch {
		case !ok:
			return nil, tripDetail{}, fmt.Errorf("%w: item %s isn't on the trip's packing list; plan it on a day or add it as an extra first", errInvalidInput, id)
		case in.Worn == nil && piece.Worn && *in.Packed:
			return nil, tripDetail{}, fmt.Errorf("%w: item %s is worn while travelling; send worn false to pack it", errInvalidInput, id)
		}
	}
	owner := identity.MustGetFromContext(ctx).UserID
	updated := current
	done := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		piece := pieces[id]
		if done[id] || (in.Worn == nil && piece.Worn) {
			continue
		}
		done[id] = true
		if in.Worn != nil {
			packed := piece.Packed && !*in.Worn
			if in.Packed != nil {
				packed = *in.Packed
			}
			updated, err = t.trips.SetPacking(ctx, owner, current.ID, id, *in.Worn, packed)
		} else {
			updated, err = t.trips.SetPacked(ctx, service.SetTripPackedInput{Owner: owner, TripID: current.ID, ItemID: id, Packed: *in.Packed})
		}
		if err != nil {
			return nil, tripDetail{}, t.toolError(ctx, "set_trip_packing", err)
		}
	}
	return nil, toTripDetail(updated), nil
}

func (t *tools) currentTrip(ctx context.Context, tool, rawID string) (service.Trip, error) {
	id, err := parseID(rawID)
	if err != nil {
		return service.Trip{}, err
	}
	current, err := t.trips.Get(ctx, identity.MustGetFromContext(ctx).UserID, id)
	if err != nil {
		return service.Trip{}, t.toolError(ctx, tool, err)
	}
	return current, nil
}

func (t *tools) tripDayEdit(ctx context.Context, tool, rawID string, day time.Time) (service.TripPlanEdit, error) {
	current, err := t.currentTrip(ctx, tool, rawID)
	if err != nil {
		return service.TripPlanEdit{}, err
	}
	if s := current.Settings; day.Before(s.Depart) || day.After(s.Return) {
		return service.TripPlanEdit{}, fmt.Errorf("%w: date must be between %s and %s", errInvalidInput, s.Depart.Format(time.DateOnly), s.Return.Format(time.DateOnly))
	}
	return planEdit(ctx, current), nil
}

func planEdit(ctx context.Context, current service.Trip) service.TripPlanEdit {
	return service.TripPlanEdit{Owner: identity.MustGetFromContext(ctx).UserID, TripID: current.ID, ExpectedVersion: current.PlanVersion}
}

func validTripSettings(s service.TripSettings) (service.TripSettings, error) {
	s.Destination = strings.TrimSpace(s.Destination)
	switch {
	case s.Destination == "":
		return s, fmt.Errorf("%w: destination can't be empty", errInvalidInput)
	case utf8.RuneCountInString(s.Destination) > maxTripDestination:
		return s, fmt.Errorf("%w: destination must be at most %d characters", errInvalidInput, maxTripDestination)
	case utf8.RuneCountInString(s.Prompt) > maxTripPrompt:
		return s, fmt.Errorf("%w: prompt must be at most %d characters", errInvalidInput, maxTripPrompt)
	case s.Return.Before(s.Depart):
		return s, fmt.Errorf("%w: return can't be before depart", errInvalidInput)
	case s.Return.After(s.Depart.AddDate(0, 0, maxTripDays-1)):
		return s, fmt.Errorf("%w: a trip lasts at most %d days", errInvalidInput, maxTripDays)
	case s.ShoeCap != nil && *s.ShoeCap <= 0:
		return s, fmt.Errorf("%w: shoe_cap must be at least 1", errInvalidInput)
	}
	for _, bag := range tripBags {
		if string(s.Bag) == bag {
			return s, nil
		}
	}
	return s, fmt.Errorf("%w: bag must be one of: %s", errInvalidInput, strings.Join(tripBags, ", "))
}

func toTrip(tr service.Trip) trip {
	s := tr.Settings
	return trip{
		ID: tr.ID.String(), Destination: s.Destination, Depart: s.Depart.Format(time.DateOnly), Return: s.Return.Format(time.DateOnly),
		Bag: string(s.Bag), ShoeCap: s.EffectiveShoeCap(), Prompt: s.Prompt,
		DayCount: int(s.Return.Sub(s.Depart).Hours()/24) + 1, PlannedDays: len(tr.Days),
	}
}

func toTripDetail(tr service.Trip) tripDetail {
	items := make(map[uuid.UUID]service.Item, len(tr.Pieces))
	for _, p := range tr.Pieces {
		items[p.Item.ID] = p.Item
	}
	out := tripDetail{trip: toTrip(tr), OverlapsWith: tr.OverlapWith, Days: make([]tripDay, len(tr.Days))}
	for i, d := range tr.Days {
		day := tripDay{Date: d.Date.Format(time.DateOnly), Status: string(d.Status), Name: d.Title, Items: make([]tripItem, len(d.ItemIDs))}
		if d.Proposed {
			day.Status = "proposed"
		}
		if d.OutfitID != uuid.Nil {
			day.OutfitID = d.OutfitID.String()
		}
		for j, id := range d.ItemIDs {
			day.Items[j] = toTripItem(id, items[id])
		}
		out.Days[i] = day
	}
	packing := service.BuildPacking(tr)
	out.Packing = tripPacking{
		Items:  make([]tripPackingRow, len(packing.Rows)),
		ToPack: packing.ToPack, Packed: packing.Packed, Worn: packing.Worn, Shoes: packing.Shoes, OverShoeCap: packing.OverShoeCap,
	}
	for i, row := range packing.Rows {
		p := row.Piece
		r := tripPackingRow{tripItem: toTripItem(p.Item.ID, p.Item), Uses: row.Uses, Extra: p.Extra, Worn: p.Worn, Packed: p.Packed}
		for _, d := range row.Days {
			r.Days = append(r.Days, d.Format(time.DateOnly))
		}
		out.Packing.Items[i] = r
	}
	return out
}

func toTripItem(id uuid.UUID, it service.Item) tripItem {
	return tripItem{ID: id.String(), Name: it.Name, Category: it.Category}
}
