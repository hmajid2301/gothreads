package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/clock"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/colours"
)

var errInvalidInput = errors.New("invalid input")

const (
	defaultLimit    = 50
	maxLimit        = 200
	maxCalendarDays = 92
)

type item struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Category    string          `json:"category"`
	Brand       string          `json:"brand,omitempty"`
	Color       string          `json:"color,omitempty"`
	ColorSwatch string          `json:"color_swatch,omitempty"`
	Outerwear   string          `json:"outerwear_type,omitempty"`
	Formality   string          `json:"formality,omitempty"`
	Pattern     string          `json:"pattern,omitempty"`
	Size        string          `json:"size,omitempty"`
	Seasons     []string        `json:"seasons,omitempty"`
	Favourite   bool            `json:"favourite,omitempty"`
	Archived    bool            `json:"archived,omitempty"`
	AtRepair    bool            `json:"at_repair,omitempty"`
	InWash      bool            `json:"in_wash,omitempty"`
	WearCount   int             `json:"wear_count"`
	CopyCount   int             `json:"copy_count,omitempty" jsonschema:"how many of this you own: the active items in its copy group"`
	Copies      []itemCopy      `json:"copies,omitempty" jsonschema:"the other items in its copy group, each with its own wears and wash state"`
	ImageURL    string          `json:"image_url,omitempty"`
	Photos      []itemPhoto     `json:"photos,omitempty" jsonschema:"the cover first (no id), then the other photos; not listed in search results"`
	Description string          `json:"description,omitempty"`
	Materials   []materialInput `json:"materials,omitempty" jsonschema:"send back with update_item to edit; keep part so per-part percentages still add up"`
	Washing     string          `json:"washing,omitempty"`
	Price       *price          `json:"price,omitempty"`
	Retailer    string          `json:"retailer,omitempty"`
	SourceURL   string          `json:"source_url,omitempty"`
	Accessory   string          `json:"accessory_type,omitempty"`
	AcquiredOn  string          `json:"acquired_on,omitempty"`
	Laundry     *int            `json:"laundry_threshold,omitempty" jsonschema:"the item's own wears-per-wash override"`
	Outdoor     *bool           `json:"outdoor_layer,omitempty" jsonschema:"the item's own outdoor layer override"`
	Draft       bool            `json:"draft,omitempty"`
	Archive     *archive        `json:"archive,omitempty"`
	Repairs     []repair        `json:"repairs,omitempty"`
	NetCost     *netCost        `json:"net_cost,omitempty"`
	Match       string          `json:"match,omitempty" jsonschema:"keyword or looks_like when visual search is on"`
	Score       *float32        `json:"score,omitempty" jsonschema:"cosine similarity for visual hits"`
}

type itemPhoto struct {
	ID    string `json:"id,omitempty" jsonschema:"empty for the cover"`
	URL   string `json:"url"`
	Cover bool   `json:"cover,omitempty"`
}

type price struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

type netCost struct {
	Price     string   `json:"price"`
	Repairs   string   `json:"repairs"`
	Recovered string   `json:"recovered"`
	Net       string   `json:"net"`
	Currency  string   `json:"currency"`
	PerWear   string   `json:"per_wear,omitempty"`
	Profit    bool     `json:"profit"`
	Excluded  []string `json:"excluded,omitempty"`
}

type archive struct {
	Destination string `json:"destination,omitempty"`
	Why         string `json:"why,omitempty"`
	Amount      string `json:"amount,omitempty"`
	Currency    string `json:"currency,omitempty"`
	LeftOn      string `json:"left_on,omitempty"`
	Note        string `json:"note,omitempty"`
}

type outfit struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Seasons     []string `json:"seasons,omitempty"`
	Favourite   bool     `json:"favourite,omitempty"`
	Saved       bool     `json:"saved"`
	WornCount   int      `json:"worn_count"`
	LastWorn    string   `json:"last_worn,omitempty"`
	Items       []item   `json:"items"`
	Reused      bool     `json:"reused,omitempty"`
	Message     string   `json:"message,omitempty"`
}

type calendarDay struct {
	Date       string            `json:"date"`
	EntryID    string            `json:"entry_id,omitempty" jsonschema:"the outfit's entry on this day"`
	Status     string            `json:"status"`
	OutfitID   string            `json:"outfit_id,omitempty"`
	OutfitName string            `json:"outfit_name,omitempty"`
	Items      []item            `json:"items,omitempty"`
	Occasions  []string          `json:"occasions,omitempty"`
	IsMain     bool              `json:"is_main"`
	Warnings   []calendarWarning `json:"warnings,omitempty" jsonschema:"problems with a planned outfit from today on, the same ones the web calendar shows"`
}

type calendarWarning struct {
	Kind     string   `json:"kind" jsonschema:"in_wash, at_repair, cold, wash_due, rain or streak"`
	Message  string   `json:"message"`
	ItemIDs  []string `json:"item_ids,omitempty" jsonschema:"the items involved; empty for cold, which is about a missing outer layer"`
	Blocking bool     `json:"blocking,omitempty" jsonschema:"true when the outfit can't be worn as planned (in_wash, at_repair, cold)"`
}

type want struct {
	ID                   string   `json:"id"`
	Kind                 string   `json:"kind"`
	Name                 string   `json:"name"`
	Notes                string   `json:"notes,omitempty"`
	Brand                string   `json:"brand,omitempty"`
	Category             string   `json:"category,omitempty"`
	Swatch               string   `json:"swatch,omitempty"`
	Formality            string   `json:"formality,omitempty"`
	Size                 string   `json:"size,omitempty"`
	Links                []string `json:"links,omitempty"`
	NewOutfits           *int     `json:"new_outfits,omitempty"`
	NewOutfitsUpperBound bool     `json:"new_outfits_upper_bound,omitempty"`
}

type searchItemsInput struct {
	Query        string   `json:"query,omitempty" jsonschema:"free text matched against name, brand, colour and notes"`
	Category     string   `json:"category,omitempty" jsonschema:"category e.g. tops, bottoms, shoes, outerwear, accessories"`
	Brand        string   `json:"brand,omitempty"`
	Color        string   `json:"color,omitempty" jsonschema:"exact free-text colour as written on the item; prefer swatch"`
	Swatch       string   `json:"swatch,omitempty" jsonschema:"colour swatch: Beige, Black, Blue, Brown, Burgundy, Green, Grey, Light blue, Navy, Orange, Pattern, Pink, Purple, Red, Stripes, White or Yellow"`
	Pattern      string   `json:"pattern,omitempty" jsonschema:"fabric pattern: none, stripes, pinstripe, check, gingham, houndstooth, herringbone, polka_dot, floral, camo, leopard, paisley, knit or other; none for items without a pattern"`
	Season       string   `json:"season,omitempty" jsonschema:"one of spring, summer, autumn, winter"`
	Formality    string   `json:"formality,omitempty" jsonschema:"casual, smart_casual, smart or formal; none for items without a formality"`
	Favourite    bool     `json:"favourite,omitempty" jsonschema:"only favourites"`
	Archived     bool     `json:"archived,omitempty" jsonschema:"search archived items instead of active ones"`
	Destination  string   `json:"destination,omitempty" jsonschema:"with archived: sold, donated, gave_away, recycled, binned, lost, returned, other, or none for no destination"`
	ExpandCopies bool     `json:"expand_copies,omitempty" jsonschema:"list every copy of a copy group instead of one result per group"`
	Missing      []string `json:"missing,omitempty" jsonschema:"only items lacking ALL of these: size (no size set), photo (no photos at all; one still processing doesn't count), materials (no material composition)"`
	Limit        int      `json:"limit,omitempty" jsonschema:"max results, default 50, max 200"`
}

type itemsOutput struct {
	Items []item `json:"items"`
	Total int    `json:"total"`
}

func (t *tools) searchItems(ctx context.Context, _ *mcp.CallToolRequest, in searchItemsInput) (*mcp.CallToolResult, itemsOutput, error) {
	season, err := optionalSeason(in.Season)
	if err != nil {
		return nil, itemsOutput{}, err
	}
	swatch, err := optionalSwatch(in.Swatch)
	if err != nil {
		return nil, itemsOutput{}, err
	}
	if in.Destination != "" && in.Destination != service.ArchiveNone && service.ArchiveDestinationLabel(in.Destination) == "" {
		return nil, itemsOutput{}, fmt.Errorf("%w: destination must be one of: %s, none", errInvalidInput, archiveValues(service.ArchiveDestinations))
	}
	formality, err := optionalFormality(in.Formality, true)
	if err != nil {
		return nil, itemsOutput{}, err
	}
	pattern, err := optionalPattern(in.Pattern, true)
	if err != nil {
		return nil, itemsOutput{}, err
	}
	missing, err := service.ParseMissingFields(in.Missing)
	if err != nil {
		return nil, itemsOutput{}, fmt.Errorf("%w: %w; missing takes %s", errInvalidInput, err, missingValues())
	}
	found, err := t.items.SearchItems(ctx, service.ItemFilter{
		Query: in.Query, Category: in.Category, Brand: in.Brand, Color: in.Color, Swatch: swatch,
		Season: season, Favourite: in.Favourite, Archived: in.Archived, Destination: in.Destination, Formality: formality, Pattern: pattern,
		Missing: missing,
	})
	if err != nil {
		return nil, itemsOutput{}, t.toolError(ctx, "search_items", err)
	}
	limit := clampLimit(in.Limit)
	counts, err := t.groupCopyCounts(ctx, found)
	if err != nil {
		return nil, itemsOutput{}, t.toolError(ctx, "search_items", err)
	}
	listed := found
	if !in.ExpandCopies {
		listed = service.GroupCopies(found)
	}
	limited := listed[:min(len(listed), limit)]
	out := itemsOutput{Items: make([]item, len(limited)), Total: len(listed)}
	for i, it := range limited {
		out.Items[i] = toItem(it, false)
		out.Items[i].CopyCount = searchCopyCount(it, counts)
		if t.visual != nil {
			out.Items[i].Match = matchKeyword
		}
	}
	semantic := t.looksLike(ctx, in, found, limit-len(limited))
	out.Items = append(out.Items, semantic...)
	out.Total += len(semantic)
	return nil, out, nil
}

type idInput struct {
	ID string `json:"id" jsonschema:"UUID"`
}

func (t *tools) getItem(ctx context.Context, _ *mcp.CallToolRequest, in idInput) (*mcp.CallToolResult, item, error) {
	id, err := parseID(in.ID)
	if err != nil {
		return nil, item{}, err
	}
	return t.itemDetail(ctx, "get_item", id)
}

func (t *tools) itemDetail(ctx context.Context, tool string, id uuid.UUID) (*mcp.CallToolResult, item, error) {
	it, err := t.items.GetItem(ctx, id)
	if err != nil {
		return nil, item{}, t.toolError(ctx, tool, err)
	}
	out := toItem(it, true)
	out.Photos = toItemPhotos(it)
	if err := t.attachCopies(ctx, &out, it); err != nil {
		return nil, item{}, t.toolError(ctx, tool, err)
	}
	if out.Repairs, err = t.itemRepairs(ctx, it); err != nil {
		return nil, item{}, err
	}
	out.NetCost = toNetCost(it)
	return nil, out, nil
}

func toItemPhotos(it service.Item) []itemPhoto {
	var out []itemPhoto
	if it.ImageURL != "" {
		out = append(out, itemPhoto{URL: it.ImageURL, Cover: true})
	}
	for _, p := range it.Photos {
		out = append(out, itemPhoto{ID: p.ID.String(), URL: p.ImageURL})
	}
	return out
}

func toNetCost(it service.Item) *netCost {
	net, ok := service.ItemNetCost(it)
	if !ok {
		return nil
	}
	out := &netCost{
		Price: net.Price.Decimal(), Repairs: net.Repairs.Decimal(), Recovered: net.Recovered.Decimal(),
		Net: net.Net.Decimal(), Currency: net.Net.Currency, Profit: net.Profit(),
	}
	if perWear, ok := net.PerWear(it.WearCount); ok {
		out.PerWear = perWear.Decimal()
	}
	for _, e := range net.Excluded {
		out.Excluded = append(out.Excluded, e.String())
	}
	return out
}

type listOutfitsInput struct {
	Tag       string `json:"tag,omitempty"`
	Season    string `json:"season,omitempty" jsonschema:"one of spring, summer, autumn, winter"`
	Favourite      bool   `json:"favourite,omitempty"`
	IncludeUnsaved bool   `json:"include_unsaved,omitempty" jsonschema:"also list unsaved outfits made from a day's pieces"`
	Limit          int    `json:"limit,omitempty" jsonschema:"max results, default 50, max 200"`
}

type outfitsOutput struct {
	Outfits []outfit `json:"outfits"`
	Total   int      `json:"total"`
}

func (t *tools) listOutfits(ctx context.Context, _ *mcp.CallToolRequest, in listOutfitsInput) (*mcp.CallToolResult, outfitsOutput, error) {
	season, err := optionalSeason(in.Season)
	if err != nil {
		return nil, outfitsOutput{}, err
	}
	filter := service.OutfitFilter{Season: season, Favourite: in.Favourite}
	if in.IncludeUnsaved {
		filter.Saved = service.OutfitsSavedAndUnsaved
	}
	if in.Tag != "" {
		filter.Tags = []string{in.Tag}
	}
	found, err := t.outfits.FilterOutfits(ctx, filter)
	if err != nil {
		return nil, outfitsOutput{}, t.toolError(ctx, "list_outfits", err)
	}
	limited := found[:min(len(found), clampLimit(in.Limit))]
	out := outfitsOutput{Outfits: make([]outfit, len(limited)), Total: len(found)}
	for i, o := range limited {
		out.Outfits[i] = toOutfit(o)
	}
	return nil, out, nil
}

func (t *tools) getOutfit(ctx context.Context, _ *mcp.CallToolRequest, in idInput) (*mcp.CallToolResult, outfit, error) {
	id, err := parseID(in.ID)
	if err != nil {
		return nil, outfit{}, err
	}
	o, err := t.outfits.GetOutfit(ctx, id)
	if err != nil {
		return nil, outfit{}, t.toolError(ctx, "get_outfit", err)
	}
	return nil, toOutfit(o), nil
}

type calendarInput struct {
	From string `json:"from" jsonschema:"start date YYYY-MM-DD"`
	To   string `json:"to" jsonschema:"end date YYYY-MM-DD, inclusive"`
}

type calendarOutput struct {
	Days []calendarDay `json:"days"`
}

func (t *tools) getCalendar(ctx context.Context, _ *mcp.CallToolRequest, in calendarInput) (*mcp.CallToolResult, calendarOutput, error) {
	from, err := parseDate(in.From)
	if err != nil {
		return nil, calendarOutput{}, err
	}
	to, err := parseDate(in.To)
	if err != nil {
		return nil, calendarOutput{}, err
	}
	if to.Before(from) || to.Sub(from) > maxCalendarDays*24*time.Hour {
		return nil, calendarOutput{}, fmt.Errorf("%w: range must be forwards and at most %d days", errInvalidInput, maxCalendarDays)
	}
	days, err := t.calendar.ListRange(ctx, from.AddDate(0, 0, -service.DayWarningLookbackDays), to)
	if err != nil {
		return nil, calendarOutput{}, t.toolError(ctx, "get_calendar", err)
	}
	warnings := t.calendarWarnings(ctx, service.RangeWarningsInput{Days: days, From: from, To: to, Today: t.today(ctx)})
	out := calendarOutput{Days: []calendarDay{}}
	for _, d := range days {
		if d.Day.Before(from) {
			continue
		}
		day := toCalendarDay(d)
		day.Warnings = warnings[d.ID]
		out.Days = append(out.Days, day)
	}
	return nil, out, nil
}

func (t *tools) calendarWarnings(ctx context.Context, in service.RangeWarningsInput) map[uuid.UUID][]calendarWarning {
	if t.weather != nil {
		forecast, err := t.weather.Forecast(ctx)
		if err != nil {
			t.logger.WarnContext(ctx, "mcp forecast unavailable for calendar warnings", slog.Any("error", err))
		}
		in.Forecast = forecast
	}
	out := map[uuid.UUID][]calendarWarning{}
	for _, day := range service.RangeWarnings(in) {
		for _, w := range day.Warnings {
			warning := calendarWarning{Kind: string(w.Kind), Message: w.Note(), Blocking: w.Blocking()}
			if w.Item.ID != uuid.Nil {
				warning.ItemIDs = []string{w.Item.ID.String()}
			}
			out[w.Entry.ID] = append(out[w.Entry.ID], warning)
		}
	}
	return out
}

type suggestInput struct {
	Date         string `json:"date,omitempty" jsonschema:"YYYY-MM-DD, defaults to today"`
	Limit        int    `json:"limit,omitempty" jsonschema:"max suggestions, default 3, max 10"`
	CollectionID string `json:"collection_id,omitempty" jsonschema:"collection UUID; only rank saved outfits made from its items"`
}

type suggestion struct {
	Outfit outfit `json:"outfit"`
	Reason string `json:"reason"`
}

type suggestOutput struct {
	Date         string       `json:"date"`
	PrecipChance *int         `json:"precip_chance,omitempty"`
	Suggestions  []suggestion `json:"suggestions"`
}

func (t *tools) suggestOutfits(ctx context.Context, _ *mcp.CallToolRequest, in suggestInput) (*mcp.CallToolResult, suggestOutput, error) {
	day := t.today(ctx)
	if in.Date != "" {
		var err error
		if day, err = parseDate(in.Date); err != nil {
			return nil, suggestOutput{}, err
		}
	}
	limit := 3
	if in.Limit > 0 {
		limit = min(in.Limit, 10)
	}
	var collectionID *uuid.UUID
	if in.CollectionID != "" {
		id, err := parseID(in.CollectionID)
		if err != nil {
			return nil, suggestOutput{}, err
		}
		collectionID = &id
	}

	out := suggestOutput{Date: day.Format(time.DateOnly)}
	precip := 0
	if t.weather != nil {
		forecast, err := t.weather.Forecast(ctx)
		if err != nil {
			t.logger.WarnContext(ctx, "mcp forecast unavailable", "error", err)
		}
		if w, ok := forecast[out.Date]; ok {
			precip = w.PrecipChance
			out.PrecipChance = &w.PrecipChance
		}
	}

	found, err := t.outfits.SuggestSavedForDay(ctx, service.SuggestForDayInput{Day: day, PrecipChance: precip, Limit: limit, CollectionID: collectionID})
	if err != nil {
		return nil, suggestOutput{}, t.toolError(ctx, "suggest_outfits_for_day", err)
	}
	out.Suggestions = make([]suggestion, len(found))
	for i, s := range found {
		out.Suggestions[i] = suggestion{Outfit: toOutfit(s.Outfit), Reason: s.Reason}
	}
	return nil, out, nil
}

type emptyInput struct{}

type wishlistOutput struct {
	Wants []want `json:"wants"`
}

func (t *tools) listWishlist(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, wishlistOutput, error) {
	wants, err := t.wantsR.ListWants(ctx)
	if err != nil {
		return nil, wishlistOutput{}, t.toolError(ctx, "list_wishlist", err)
	}
	out := wishlistOutput{Wants: make([]want, len(wants))}
	for i, w := range wants {
		out.Wants[i] = toWant(w)
		if err := t.wantOutfits(ctx, &out.Wants[i], w); err != nil {
			return nil, wishlistOutput{}, t.toolError(ctx, "list_wishlist", err)
		}
	}
	return nil, out, nil
}

type logWearInput struct {
	ItemID string `json:"item_id" jsonschema:"UUID of the item"`
	Date   string `json:"date,omitempty" jsonschema:"YYYY-MM-DD, defaults to today; cannot be in the future"`
}

type logWearOutput struct {
	WearID         string `json:"wear_id"`
	ItemID         string `json:"item_id"`
	WornOn         string `json:"worn_on"`
	WearCount      int    `json:"wear_count"`
	WearsSinceWash int    `json:"wears_since_wash"`
}

func (t *tools) logWear(ctx context.Context, _ *mcp.CallToolRequest, in logWearInput) (*mcp.CallToolResult, logWearOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, logWearOutput{}, err
	}
	id, err := parseID(in.ItemID)
	if err != nil {
		return nil, logWearOutput{}, err
	}
	today := t.today(ctx)
	day := today
	if in.Date != "" {
		if day, err = parseDate(in.Date); err != nil {
			return nil, logWearOutput{}, err
		}
	}
	if day.After(today) {
		return nil, logWearOutput{}, fmt.Errorf("%w: date can't be in the future", errInvalidInput)
	}
	event, err := t.wear.LogWear(ctx, service.CreateWearEventInput{ItemID: id, WornOn: day, Source: service.WearSourceManual})
	if err != nil {
		return nil, logWearOutput{}, t.toolError(ctx, "log_wear", err)
	}
	return nil, logWearOutput{
		WearID: event.ID.String(), ItemID: id.String(), WornOn: day.Format(time.DateOnly),
		WearCount: event.WearCount, WearsSinceWash: event.Laundry.WearsSinceWash,
	}, nil
}

type createOutfitInput struct {
	Name        string   `json:"name,omitempty" jsonschema:"defaults to a name built from the items"`
	Description string   `json:"description,omitempty"`
	ItemIDs     []string `json:"item_ids" jsonschema:"UUIDs of items in the outfit"`
	Tags        []string `json:"tags,omitempty"`
	Seasons     []string `json:"seasons,omitempty" jsonschema:"subset of spring, summer, autumn, winter"`
}

func (t *tools) createOutfit(ctx context.Context, _ *mcp.CallToolRequest, in createOutfitInput) (*mcp.CallToolResult, outfit, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, outfit{}, err
	}
	seasons, err := parseSeasons(in.Seasons)
	if err != nil {
		return nil, outfit{}, err
	}
	ids, err := t.outfitItemIDs(ctx, "create_outfit", in.ItemIDs)
	if err != nil {
		return nil, outfit{}, err
	}
	user := identity.MustGetFromContext(ctx)
	created, err := t.outfits.CreateOutfit(ctx, user.UserID, service.CreateOutfitInput{
		Name: in.Name, Description: in.Description, Tags: in.Tags, Seasons: seasons, ItemIDs: ids,
	})
	if err != nil {
		return nil, outfit{}, t.toolError(ctx, "create_outfit", err)
	}
	result := toOutfit(created)
	if created.Reused {
		result.Reused = true
		result.Message = fmt.Sprintf("Used your existing outfit %q", created.Name)
	}
	return nil, result, nil
}

type setCalendarDayInput struct {
	Date     string `json:"date" jsonschema:"YYYY-MM-DD"`
	OutfitID string `json:"outfit_id" jsonschema:"UUID of the outfit"`
}

func (t *tools) setCalendarDay(ctx context.Context, _ *mcp.CallToolRequest, in setCalendarDayInput) (*mcp.CallToolResult, calendarDay, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, calendarDay{}, err
	}
	day, err := parseDate(in.Date)
	if err != nil {
		return nil, calendarDay{}, err
	}
	id, err := parseID(in.OutfitID)
	if err != nil {
		return nil, calendarDay{}, err
	}
	od, err := t.calendar.SetOutfitDay(ctx, day, t.today(ctx), id)
	if err != nil {
		return nil, calendarDay{}, t.toolError(ctx, "set_calendar_day", err)
	}
	return nil, toCalendarDay(od), nil
}

type okOutput struct {
	OK bool `json:"ok"`
}

type clearCalendarDayInput struct {
	Date     string `json:"date" jsonschema:"YYYY-MM-DD"`
	OutfitID string `json:"outfit_id,omitempty" jsonschema:"UUID of the outfit to remove; defaults to the day's main outfit"`
}

func (t *tools) clearCalendarDay(ctx context.Context, _ *mcp.CallToolRequest, in clearCalendarDayInput) (*mcp.CallToolResult, okOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, okOutput{}, err
	}
	day, err := parseDate(in.Date)
	if err != nil {
		return nil, okOutput{}, err
	}
	if in.OutfitID == "" {
		err = t.calendar.ClearOutfitDay(ctx, day)
	} else {
		var id uuid.UUID
		if id, err = parseID(in.OutfitID); err != nil {
			return nil, okOutput{}, err
		}
		err = t.calendar.ClearOutfitFromDay(ctx, day, id)
	}
	if err != nil {
		return nil, okOutput{}, t.toolError(ctx, "clear_calendar_day", err)
	}
	return nil, okOutput{OK: true}, nil
}

type addToWishlistInput struct {
	Kind      string `json:"kind" jsonschema:"style or product"`
	Name      string `json:"name,omitempty"`
	Notes     string `json:"notes,omitempty"`
	URL       string `json:"url,omitempty" jsonschema:"shop link, required for kind=product"`
	Brand     string `json:"brand,omitempty" jsonschema:"≤100 chars"`
	Category  string `json:"category,omitempty" jsonschema:"Tops, Bottoms, Shoes, Outerwear, Accessories or Dresses"`
	Swatch    string `json:"swatch,omitempty" jsonschema:"colour swatch: Beige, Black, Blue, Brown, Burgundy, Green, Grey, Light blue, Navy, Orange, Pattern, Pink, Purple, Red, Stripes, White or Yellow"`
	Formality string `json:"formality,omitempty" jsonschema:"casual, smart_casual, smart or formal"`
}

func (t *tools) addToWishlist(ctx context.Context, _ *mcp.CallToolRequest, in addToWishlistInput) (*mcp.CallToolResult, want, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, want{}, err
	}
	kind := service.WantKind(in.Kind)
	switch {
	case kind != service.WantStyle && kind != service.WantProduct:
		return nil, want{}, fmt.Errorf("%w: kind must be style or product", errInvalidInput)
	case kind == service.WantProduct && in.URL == "":
		return nil, want{}, fmt.Errorf("%w: a product needs a url", errInvalidInput)
	case kind == service.WantStyle && in.Name == "":
		return nil, want{}, fmt.Errorf("%w: a style needs a name", errInvalidInput)
	case len(in.Name) > 200 || len(in.Notes) > 2000 || len(in.URL) > 2000 || len(in.Brand) > 100:
		return nil, want{}, fmt.Errorf("%w: field too long", errInvalidInput)
	}
	category, err := optionalCategory(in.Category)
	if err != nil {
		return nil, want{}, err
	}
	swatch, err := optionalSwatch(in.Swatch)
	if err != nil {
		return nil, want{}, err
	}
	level, err := optionalFormality(in.Formality, false)
	if err != nil {
		return nil, want{}, err
	}
	created, err := t.wantsW.CreateWant(ctx, service.CreateWantInput{
		Kind: kind, Name: in.Name, Notes: in.Notes, URL: in.URL, Brand: in.Brand, Category: category,
		Swatch: swatch, Formality: level,
	})
	if err != nil {
		return nil, want{}, t.toolError(ctx, "add_to_wishlist", err)
	}
	return nil, toWant(created), nil
}

type setFavouriteInput struct {
	Kind      string `json:"kind" jsonschema:"item or outfit"`
	ID        string `json:"id" jsonschema:"UUID"`
	Favourite bool   `json:"favourite"`
}

func (t *tools) setFavourite(ctx context.Context, _ *mcp.CallToolRequest, in setFavouriteInput) (*mcp.CallToolResult, okOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, okOutput{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, okOutput{}, err
	}
	switch in.Kind {
	case "item":
		_, err = t.items.SetItemFavourite(ctx, id, in.Favourite)
	case "outfit":
		_, err = t.outfits.SetFavourite(ctx, id, in.Favourite)
	default:
		return nil, okOutput{}, fmt.Errorf("%w: kind must be item or outfit", errInvalidInput)
	}
	if err != nil {
		return nil, okOutput{}, t.toolError(ctx, "set_favourite", err)
	}
	return nil, okOutput{OK: true}, nil
}

type archiveItemInput struct {
	ID          string  `json:"id" jsonschema:"UUID"`
	Note        *string `json:"note,omitempty" jsonschema:"≤200 chars; empty string clears"`
	Destination *string `json:"destination,omitempty" jsonschema:"sold, donated, gave_away, recycled, binned, lost, returned, other; empty clears"`
	Why         *string `json:"why,omitempty" jsonschema:"worn_out, doesnt_fit, not_my_style, upgraded, damaged, other; empty clears"`
	Amount      *string `json:"amount,omitempty" jsonschema:"decimal like 35.00, only for sold or returned; empty clears"`
	Currency    *string `json:"currency,omitempty" jsonschema:"ISO 4217; defaults to the stored archive currency, then the item's price currency"`
	LeftOn      *string `json:"left_on,omitempty" jsonschema:"YYYY-MM-DD; defaults to today"`
}

func (t *tools) archiveItem(ctx context.Context, _ *mcp.CallToolRequest, in archiveItemInput) (*mcp.CallToolResult, okOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, okOutput{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, okOutput{}, err
	}
	if in.Note != nil && len(strings.TrimSpace(*in.Note)) > 200 {
		return nil, okOutput{}, fmt.Errorf("%w: note must be at most 200 characters", errInvalidInput)
	}
	if in.Destination != nil && *in.Destination != "" && service.ArchiveDestinationLabel(*in.Destination) == "" {
		return nil, okOutput{}, fmt.Errorf("%w: destination must be one of: %s", errInvalidInput, archiveValues(service.ArchiveDestinations))
	}
	if in.Why != nil && *in.Why != "" && service.ArchiveWhyLabel(*in.Why) == "" {
		return nil, okOutput{}, fmt.Errorf("%w: why must be one of: %s", errInvalidInput, archiveValues(service.ArchiveWhys))
	}
	if in.Amount != nil && *in.Amount != "" {
		if _, err := service.ParseMoney(*in.Amount, ""); err != nil {
			return nil, okOutput{}, fmt.Errorf("%w: amount must be a positive amount like 35.00", errInvalidInput)
		}
		if in.Destination != nil && !service.ArchiveTakesAmount(*in.Destination) {
			return nil, okOutput{}, fmt.Errorf("%w: only sold or returned items have an amount", errInvalidInput)
		}
	}
	if in.LeftOn != nil {
		if _, err := parseDate(*in.LeftOn); err != nil {
			return nil, okOutput{}, err
		}
	}
	if in.Currency != nil {
		upper := strings.ToUpper(strings.TrimSpace(*in.Currency))
		in.Currency = &upper
	}
	_, err = t.items.UpdateArchiveDetails(ctx, service.UpdateArchiveDetailsInput{
		ItemID: id, Note: in.Note, Destination: in.Destination, Why: in.Why, Amount: in.Amount, Currency: in.Currency, LeftOn: in.LeftOn,
	})
	if err != nil {
		return nil, okOutput{}, t.toolError(ctx, "archive_item", err)
	}
	return nil, okOutput{OK: true}, nil
}

func archiveValues(options []service.ArchiveOption) string {
	values := make([]string, len(options))
	for i, o := range options {
		values[i] = o.Value
	}
	return strings.Join(values, ", ")
}

func missingValues() string {
	values := make([]string, len(service.MissingFields))
	for i, f := range service.MissingFields {
		values[i] = string(f)
	}
	return strings.Join(values, ", ")
}

type unarchiveItemInput struct {
	ID string `json:"id" jsonschema:"UUID"`
}

func (t *tools) unarchiveItem(ctx context.Context, _ *mcp.CallToolRequest, in unarchiveItemInput) (*mcp.CallToolResult, okOutput, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, okOutput{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, okOutput{}, err
	}
	if _, err := t.items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: id}); err != nil {
		return nil, okOutput{}, t.toolError(ctx, "unarchive_item", err)
	}
	return nil, okOutput{OK: true}, nil
}

type setItemFormalityInput struct {
	ID        string `json:"id" jsonschema:"UUID"`
	Formality string `json:"formality" jsonschema:"casual, smart_casual, smart or formal; empty string clears"`
}

func (t *tools) setItemFormality(ctx context.Context, _ *mcp.CallToolRequest, in setItemFormalityInput) (*mcp.CallToolResult, item, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, item{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, item{}, err
	}
	formality, err := optionalFormality(in.Formality, false)
	if err != nil {
		return nil, item{}, err
	}
	it, err := t.items.SetItemFormality(ctx, id, formality)
	if err != nil {
		return nil, item{}, t.toolError(ctx, "set_item_formality", err)
	}
	return nil, toItem(it, true), nil
}

type setItemPatternInput struct {
	ID      string `json:"id" jsonschema:"UUID"`
	Pattern string `json:"pattern" jsonschema:"none, stripes, pinstripe, check, gingham, houndstooth, herringbone, polka_dot, floral, camo, leopard, paisley, knit or other; empty string clears"`
}

func (t *tools) setItemPattern(ctx context.Context, _ *mcp.CallToolRequest, in setItemPatternInput) (*mcp.CallToolResult, item, error) {
	if err := t.writeAllowed(ctx); err != nil {
		return nil, item{}, err
	}
	id, err := parseID(in.ID)
	if err != nil {
		return nil, item{}, err
	}
	pattern, err := optionalPattern(in.Pattern, false)
	if err != nil {
		return nil, item{}, err
	}
	it, err := t.items.SetItemPattern(ctx, id, pattern)
	if err != nil {
		return nil, item{}, t.toolError(ctx, "set_item_pattern", err)
	}
	return nil, toItem(it, true), nil
}

func optionalPattern(raw string, allowNone bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if allowNone && strings.EqualFold(raw, "none") {
		return "none", nil
	}
	if v, ok := service.ParsePattern(raw); ok {
		return v, nil
	}
	values := make([]string, len(service.Patterns))
	for i, p := range service.Patterns {
		values[i] = p.Value
	}
	if allowNone {
		values = append(values, "none")
	}
	return "", fmt.Errorf("%w: pattern must be one of: %s", errInvalidInput, strings.Join(values, ", "))
}

func optionalFormality(raw string, allowNone bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if allowNone && strings.EqualFold(raw, "none") {
		return "none", nil
	}
	if v, ok := service.ParseFormality(raw); ok {
		return v, nil
	}
	values := make([]string, len(service.Formalities))
	for i, f := range service.Formalities {
		values[i] = f.Value
	}
	if allowNone {
		values = append(values, "none")
	}
	return "", fmt.Errorf("%w: formality must be one of: %s", errInvalidInput, strings.Join(values, ", "))
}

func (t *tools) today(ctx context.Context) time.Time {
	return clock.TodayAt(t.now(), t.location(ctx))
}

func (t *tools) location(ctx context.Context) *time.Location {
	if t.timezones == nil {
		return time.UTC
	}
	tz, err := t.timezones.LocationTimezone(ctx)
	if err != nil {
		t.logger.WarnContext(ctx, "failed to get location timezone", slog.Any("error", err))
	}
	return clock.Resolve(tz)
}

func parseID(raw string) (uuid.UUID, error) {
	id, err := uuid.FromString(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: %q is not a valid id", errInvalidInput, raw)
	}
	return id, nil
}

func parseDate(raw string) (time.Time, error) {
	d, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %q is not a YYYY-MM-DD date", errInvalidInput, raw)
	}
	return d, nil
}

func optionalSeason(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	s, ok := service.ParseSeason(raw)
	if !ok {
		return "", fmt.Errorf("%w: season must be spring, summer, autumn or winter", errInvalidInput)
	}
	return s, nil
}

func optionalSwatch(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	for _, s := range colours.Swatches {
		if strings.EqualFold(s, raw) {
			return s, nil
		}
	}
	return "", fmt.Errorf("%w: swatch must be one of: %s", errInvalidInput, strings.Join(colours.Swatches, ", "))
}

func optionalCategory(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	for _, c := range service.ItemCategories {
		if strings.EqualFold(c, raw) {
			return c, nil
		}
	}
	return "", fmt.Errorf("%w: category must be one of: %s", errInvalidInput, strings.Join(service.ItemCategories, ", "))
}

func clampLimit(n int) int {
	if n <= 0 {
		return defaultLimit
	}
	return min(n, maxLimit)
}

func toItem(it service.Item, detailed bool) item {
	out := item{
		ID: it.ID.String(), Name: it.Name, Category: it.Category, Brand: it.Brand, Color: it.Color, ColorSwatch: it.ColorSwatch,
		Outerwear: it.OuterwearType, Formality: it.Formality, Pattern: it.Pattern,
		Size: it.Size.Label(), Seasons: it.Seasons, Favourite: it.Favourite, Archived: it.Archived, AtRepair: it.AtRepair, InWash: it.InWash,
		WearCount: it.WearCount, CopyCount: it.CopyCount, ImageURL: it.ImageURL,
	}
	if it.Archived {
		out.Archive = toArchive(it)
	}
	if detailed {
		out.Description = it.Description
		out.Washing = it.WashingDetails
		out.Retailer, out.SourceURL, out.Accessory = it.Retailer, it.SourceURL, it.AccessoryType
		out.Laundry, out.Outdoor, out.Draft = it.LaundryThreshold, it.OutdoorLayer, it.IsDraft
		if it.Price != nil {
			out.Price = &price{Amount: it.Price.Decimal(), Currency: it.Price.Currency}
		}
		if it.AcquiredOn != nil {
			out.AcquiredOn = it.AcquiredOn.Format(time.DateOnly)
		}
		for _, m := range it.Materials {
			out.Materials = append(out.Materials, materialInput{Name: m.Name, Percent: m.Percent, Part: m.Part})
		}
	}
	return out
}

func toArchive(it service.Item) *archive {
	out := &archive{Destination: it.Archive.Destination, Why: it.Archive.Why, Note: it.ArchivedNote}
	if a := it.Archive.Amount; a != nil {
		out.Amount, out.Currency = a.Decimal(), a.Currency
	}
	if it.Archive.LeftOn != nil {
		out.LeftOn = it.Archive.LeftOn.Format(time.DateOnly)
	}
	return out
}

func toOutfit(o service.Outfit) outfit {
	out := outfit{
		ID: o.ID.String(), Name: o.Name, Description: o.Description, Tags: o.Tags, Seasons: o.Seasons,
		Favourite: o.Favourite, Saved: !o.Unsaved, WornCount: o.WornCount, Items: make([]item, len(o.Items)),
	}
	if !o.LastWorn.IsZero() {
		out.LastWorn = o.LastWorn.Format(time.DateOnly)
	}
	for i, it := range o.Items {
		out.Items[i] = toItem(it, false)
	}
	return out
}

func toCalendarDay(d service.OutfitDay) calendarDay {
	out := calendarDay{Date: d.Day.Format(time.DateOnly), Status: string(d.Status), OutfitName: d.OutfitName, IsMain: d.Main}
	if d.ID != uuid.Nil {
		out.EntryID = d.ID.String()
	}
	if d.OutfitID != uuid.Nil {
		out.OutfitID = d.OutfitID.String()
	}
	for _, it := range d.Items {
		out.Items = append(out.Items, toItem(it, false))
	}
	for _, o := range d.Occasions {
		out.Occasions = append(out.Occasions, o.Name)
	}
	return out
}

func toWant(w service.Want) want {
	out := want{ID: w.ID.String(), Kind: string(w.Kind), Name: w.Name, Notes: w.Notes, Brand: w.Brand, Category: w.Category, Swatch: w.Swatch, Formality: w.Formality}
	if w.Size != nil {
		out.Size = w.Size.String()
	}
	for _, l := range w.Links {
		out.Links = append(out.Links, l.URL)
	}
	return out
}
