package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/identity"
	"gothreads/internal/service"
)

func (t *tools) registerCalendar(srv *mcp.Server, write func(string, bool) *mcp.ToolAnnotations) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_calendar_main", Annotations: write("Set main outfit for a day", true),
		Description: "Make an outfit that is already on a calendar day the day's main outfit, the one the calendar shows first, like the make main button on the web calendar. " +
			"The other outfits stay on the day. Use it after set_calendar_day added an outfit that should lead the day. " +
			"Returns all of the day's outfits with is_main. Requires write access.",
	}, t.setCalendarMain)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_calendar_entry_items", Annotations: write("Change a calendar outfit's items", true),
		Description: "Change the pieces of one outfit on a calendar day (1-30 item IDs), like swapping pieces in the web calendar's day pane. Every calendar day is exactly one saved outfit, so the day " +
			"moves to the saved outfit with exactly those items, or to a new outfit (named after its pieces, and listed in outfits) when none exists. The original outfit doesn't change. " +
			"On a worn day, added items get a wear and removed items lose that day's wear, so wear counts and wears since wash follow. " +
			"Returns the day's entry with its new outfit_id and items. Requires write access.",
	}, t.setCalendarEntryItems)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "add_calendar_pieces", Annotations: write("Add loose pieces to a day", true),
		Description: "Put a few pieces on a calendar day without building a saved outfit first, like pyjamas, gym kit or a quick change (1-30 item IDs). " +
			"The day gets an extra outfit made of exactly those pieces: an outfit you already have with the same pieces is reused, otherwise a new unsaved outfit is made " +
			"(named after its pieces, listed with include_unsaved, and save_outfit keeps it). Future days are planned, today or earlier are logged as worn. " +
			"The day's main outfit stays main. occasions are names, for example sleep or lounge; missing ones are created. " +
			"Sleep and lounge outfits skip the cold and rain warnings. Returns the new entry. Requires write access.",
	}, t.addCalendarPieces)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_calendar_entry_occasions", Annotations: write("Set a calendar outfit's occasions", true),
		Description: "Replace the occasions of one outfit on a calendar day, like the occasion chips in the web calendar's day pane. " +
			"occasions are names, for example sleep, lounge or office; missing ones are created and an empty list clears them. " +
			"Returns the day's entry. Requires write access.",
	}, t.setCalendarEntryOccasions)
}

type addCalendarPiecesInput struct {
	Date      string   `json:"date" jsonschema:"YYYY-MM-DD"`
	ItemIDs   []string `json:"item_ids" jsonschema:"UUIDs of the pieces, 1-30"`
	Occasions []string `json:"occasions,omitempty" jsonschema:"occasion names for this outfit, e.g. sleep"`
}

func (t *tools) addCalendarPieces(ctx context.Context, _ *mcp.CallToolRequest, in addCalendarPiecesInput) (*mcp.CallToolResult, calendarDay, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, calendarDay{}, err
	}
	day, err := parseDate(in.Date)
	if err != nil {
		return nil, calendarDay{}, err
	}
	ids, err := t.outfitItemIDs(ctx, "add_calendar_pieces", in.ItemIDs)
	if err != nil {
		return nil, calendarDay{}, err
	}
	occasions, err := t.ensureOccasions(ctx, "add_calendar_pieces", in.Occasions)
	if err != nil {
		return nil, calendarDay{}, err
	}
	od, err := t.calendar.AddPieces(ctx, service.AddPiecesInput{
		Owner: identity.MustGetFromContext(ctx).UserID, Day: day, Today: t.today(ctx), ItemIDs: ids, Occasions: occasions,
	})
	if err != nil {
		return nil, calendarDay{}, t.toolError(ctx, "add_calendar_pieces", err)
	}
	return t.calendarDayEntry(ctx, "add_calendar_pieces", service.EntryRef{Day: day, ID: od.ID})
}

type setCalendarEntryOccasionsInput struct {
	Date      string   `json:"date" jsonschema:"YYYY-MM-DD"`
	OutfitID  string   `json:"outfit_id" jsonschema:"UUID of an outfit already on that day"`
	Occasions []string `json:"occasions" jsonschema:"occasion names; an empty list clears them"`
}

func (t *tools) setCalendarEntryOccasions(ctx context.Context, _ *mcp.CallToolRequest, in setCalendarEntryOccasionsInput) (*mcp.CallToolResult, calendarDay, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, calendarDay{}, err
	}
	day, outfitID, err := parseCalendarEntry(calendarEntryInput{Date: in.Date, OutfitID: in.OutfitID})
	if err != nil {
		return nil, calendarDay{}, err
	}
	occasions, err := t.ensureOccasions(ctx, "set_calendar_entry_occasions", in.Occasions)
	if err != nil {
		return nil, calendarDay{}, err
	}
	entry, err := t.calendarEntry(ctx, day, outfitID)
	if err != nil {
		return nil, calendarDay{}, t.toolError(ctx, "set_calendar_entry_occasions", err)
	}
	ids := make([]uuid.UUID, len(occasions))
	for i, o := range occasions {
		ids[i] = o.ID
	}
	ref := service.EntryRef{Day: day, ID: entry.ID}
	if _, err := t.calendar.SetEntryOccasions(ctx, service.SetCalendarEntryOccasionsInput{Ref: ref, OccasionIDs: ids}); err != nil {
		return nil, calendarDay{}, t.toolError(ctx, "set_calendar_entry_occasions", err)
	}
	return t.calendarDayEntry(ctx, "set_calendar_entry_occasions", ref)
}

const maxEntryOccasions = 10

func (t *tools) ensureOccasions(ctx context.Context, tool string, names []string) ([]service.Occasion, error) {
	if len(names) > maxEntryOccasions {
		return nil, fmt.Errorf("%w: at most %d occasions", errInvalidInput, maxEntryOccasions)
	}
	out := make([]service.Occasion, 0, len(names))
	for _, name := range names {
		if strings.TrimSpace(name) == "" {
			continue
		}
		o, err := t.occasions.Ensure(ctx, name)
		if err != nil {
			return nil, t.toolError(ctx, tool, err)
		}
		out = append(out, o)
	}
	return out, nil
}

func (t *tools) calendarDayEntry(ctx context.Context, tool string, ref service.EntryRef) (*mcp.CallToolResult, calendarDay, error) {
	entries, err := t.calendar.ListRange(ctx, ref.Day, ref.Day)
	if err != nil {
		return nil, calendarDay{}, t.toolError(ctx, tool, err)
	}
	for _, e := range entries {
		if e.ID == ref.ID {
			return nil, toCalendarDay(e), nil
		}
	}
	return nil, calendarDay{}, t.toolError(ctx, tool, service.ErrOutfitDayNotFound)
}

type calendarEntryInput struct {
	Date     string `json:"date" jsonschema:"YYYY-MM-DD"`
	OutfitID string `json:"outfit_id" jsonschema:"UUID of an outfit already on that day"`
}

func (t *tools) setCalendarMain(ctx context.Context, _ *mcp.CallToolRequest, in calendarEntryInput) (*mcp.CallToolResult, calendarOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, calendarOutput{}, err
	}
	day, outfitID, err := parseCalendarEntry(in)
	if err != nil {
		return nil, calendarOutput{}, err
	}
	entry, err := t.calendarEntry(ctx, day, outfitID)
	if err != nil {
		return nil, calendarOutput{}, t.toolError(ctx, "set_calendar_main", err)
	}
	if err := t.calendar.MakeMain(ctx, service.EntryRef{Day: day, ID: entry.ID}); err != nil {
		return nil, calendarOutput{}, t.toolError(ctx, "set_calendar_main", err)
	}
	entries, err := t.calendar.ListRange(ctx, day, day)
	if err != nil {
		return nil, calendarOutput{}, t.toolError(ctx, "set_calendar_main", err)
	}
	out := calendarOutput{Days: make([]calendarDay, len(entries))}
	for i, e := range entries {
		out.Days[i] = toCalendarDay(e)
	}
	return nil, out, nil
}

type setCalendarEntryItemsInput struct {
	Date     string   `json:"date" jsonschema:"YYYY-MM-DD"`
	OutfitID string   `json:"outfit_id" jsonschema:"UUID of an outfit already on that day"`
	ItemIDs  []string `json:"item_ids" jsonschema:"UUIDs of the items the day's outfit should have, 1-30"`
}

func (t *tools) setCalendarEntryItems(ctx context.Context, _ *mcp.CallToolRequest, in setCalendarEntryItemsInput) (*mcp.CallToolResult, calendarDay, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, calendarDay{}, err
	}
	day, outfitID, err := parseCalendarEntry(calendarEntryInput{Date: in.Date, OutfitID: in.OutfitID})
	if err != nil {
		return nil, calendarDay{}, err
	}
	ids, err := t.outfitItemIDs(ctx, "set_calendar_entry_items", in.ItemIDs)
	if err != nil {
		return nil, calendarDay{}, err
	}
	entry, err := t.calendarEntry(ctx, day, outfitID)
	if err != nil {
		return nil, calendarDay{}, t.toolError(ctx, "set_calendar_entry_items", err)
	}
	ref := service.EntryRef{Day: day, ID: entry.ID}
	od, err := t.calendar.SetEntryPieces(ctx, service.SetEntryPiecesInput{Ref: ref, ItemIDs: ids})
	if err != nil {
		return nil, calendarDay{}, t.toolError(ctx, "set_calendar_entry_items", err)
	}
	entries, err := t.calendar.ListRange(ctx, day, day)
	if err != nil {
		return nil, calendarDay{}, t.toolError(ctx, "set_calendar_entry_items", err)
	}
	for _, e := range entries {
		if e.ID == od.ID {
			return nil, toCalendarDay(e), nil
		}
	}
	return nil, calendarDay{}, t.toolError(ctx, "set_calendar_entry_items", service.ErrOutfitDayNotFound)
}

func parseCalendarEntry(in calendarEntryInput) (time.Time, uuid.UUID, error) {
	day, err := parseDate(in.Date)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	id, err := parseID(in.OutfitID)
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	return day, id, nil
}

func (t *tools) calendarEntry(ctx context.Context, day time.Time, outfitID uuid.UUID) (service.OutfitDay, error) {
	entries, err := t.calendar.ListRange(ctx, day, day)
	if err != nil {
		return service.OutfitDay{}, err
	}
	for _, e := range entries {
		if e.OutfitID == outfitID {
			return e, nil
		}
	}
	return service.OutfitDay{}, fmt.Errorf("outfit %s is not on %s: %w", outfitID, day.Format(time.DateOnly), service.ErrOutfitDayNotFound)
}
