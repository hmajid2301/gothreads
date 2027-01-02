package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/carelabel"
)

type ItemService interface {
	SearchItems(ctx context.Context, filter service.ItemFilter) ([]service.Item, error)
	GetItem(ctx context.Context, itemID uuid.UUID) (service.Item, error)
	SetItemFavourite(ctx context.Context, itemID uuid.UUID, favourite bool) (service.Item, error)
	SetItemArchived(ctx context.Context, input service.SetItemArchivedInput) (service.Item, error)
	UpdateArchiveDetails(ctx context.Context, in service.UpdateArchiveDetailsInput) (service.Item, error)
	SetItemFormality(ctx context.Context, itemID uuid.UUID, value string) (service.Item, error)
	SetItemPattern(ctx context.Context, itemID uuid.UUID, value string) (service.Item, error)
	GetItemUpload(ctx context.Context, userID, jobID uuid.UUID) (service.ItemUpload, error)
	CreateItem(ctx context.Context, userID uuid.UUID, input service.CreateItemInput) (service.Item, error)
	UpdateItem(ctx context.Context, itemID uuid.UUID, input service.UpdateItemInput) (service.Item, error)
	AddItemPhoto(ctx context.Context, input service.AddItemPhotoInput) (service.ItemUpload, error)
	ListCopies(ctx context.Context, groupID *uuid.UUID) ([]service.Item, error)
	AddItemCopies(ctx context.Context, in service.AddItemCopiesInput) ([]service.Item, error)
	GroupItemsAsCopies(ctx context.Context, in service.GroupCopiesInput) ([]service.Item, error)
	SetItemPhotoAsCover(ctx context.Context, itemID, photoID uuid.UUID) error
	DeleteItemPhoto(ctx context.Context, itemID, photoID uuid.UUID) error
	SetItemInWash(ctx context.Context, itemID uuid.UUID, inWash bool) (service.Item, error)
}

type OutfitService interface {
	FilterOutfits(ctx context.Context, filter service.OutfitFilter) ([]service.Outfit, error)
	GetOutfit(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
	SuggestSavedForDay(ctx context.Context, in service.SuggestForDayInput) ([]service.OutfitSuggestion, error)
	CreateOutfit(ctx context.Context, userID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
	UpdateOutfit(ctx context.Context, outfitID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
	SetFavourite(ctx context.Context, outfitID uuid.UUID, favourite bool) (service.Outfit, error)
	DeleteOutfit(ctx context.Context, outfitID uuid.UUID) error
	SaveOutfit(ctx context.Context, in service.SaveOutfitInput) (service.Outfit, error)
}

type CalendarService interface {
	ListRange(ctx context.Context, from, to time.Time) ([]service.OutfitDay, error)
	SetOutfitDay(ctx context.Context, day, today time.Time, outfitID uuid.UUID) (service.OutfitDay, error)
	ClearOutfitDay(ctx context.Context, day time.Time) error
	ClearOutfitFromDay(ctx context.Context, day time.Time, outfitID uuid.UUID) error
	MakeMain(ctx context.Context, ref service.EntryRef) error
	SetEntryPieces(ctx context.Context, in service.SetEntryPiecesInput) (service.OutfitDay, error)
	AddPieces(ctx context.Context, in service.AddPiecesInput) (service.OutfitDay, error)
	SetEntryOccasions(ctx context.Context, in service.SetCalendarEntryOccasionsInput) (service.OutfitDay, error)
}

type OccasionService interface {
	Ensure(ctx context.Context, name string) (service.Occasion, error)
}

type WearService interface {
	LogWear(ctx context.Context, input service.CreateWearEventInput) (service.WearEvent, error)
	MarkWashed(ctx context.Context, itemID uuid.UUID) (service.Laundry, error)
	ListItemWear(ctx context.Context, itemID uuid.UUID) ([]service.WearEvent, error)
	DeleteWear(ctx context.Context, input service.DeleteWearEventInput) (service.WearTotals, error)
}

type WishlistReader interface {
	ListWants(ctx context.Context) ([]service.Want, error)
}

type WishlistWriter interface {
	CreateWant(ctx context.Context, in service.CreateWantInput) (service.Want, error)
	GetWant(ctx context.Context, id uuid.UUID) (service.Want, error)
	UpdateWant(ctx context.Context, in service.UpdateWantInput) error
	DeleteWant(ctx context.Context, id uuid.UUID) error
}

type RepairService interface {
	LogRepair(ctx context.Context, in service.LogRepairInput) (service.Repair, error)
	CompleteRepair(ctx context.Context, in service.CompleteRepairInput) (service.Repair, error)
	GetRepair(ctx context.Context, id uuid.UUID) (service.Repair, error)
	ListRepairs(ctx context.Context, filter service.RepairFilter) ([]service.Repair, error)
	ListItemRepairs(ctx context.Context, itemID uuid.UUID) ([]service.Repair, error)
	RepairConflicts(ctx context.Context, in service.RepairConflictsInput) ([]service.RepairConflict, error)
	YearSpend(ctx context.Context, year int) (service.RepairYearSpend, error)
}

type ColourOverrideService interface {
	List(ctx context.Context) ([]service.ColourOverride, error)
	Set(ctx context.Context, input service.SetColourOverrideInput) (service.ColourOverride, error)
	Remove(ctx context.Context, a, b string) error
}

type GapsService interface {
	Gaps(ctx context.Context, scope service.GapScope) (service.GapsResult, error)
	WantNewOutfits(ctx context.Context, want service.Want) (service.WantOutfits, bool, error)
}

type InsightsService interface {
	Inbox(ctx context.Context) (service.InboxView, error)
}

type TasteService interface {
	Profile(ctx context.Context) (service.TasteProfileView, error)
	SaveSummary(ctx context.Context, summary string) (service.TasteProfile, error)
}

type WeatherService interface {
	Forecast(ctx context.Context) (map[string]service.Weather, error)
}

type NewServerInput struct {
	Logger         *slog.Logger
	Version        string
	Scopes         Scopes
	Items          ItemService
	Outfits        OutfitService
	Calendar       CalendarService
	Occasions      OccasionService
	Wear           WearService
	WishlistReader WishlistReader
	WishlistWriter WishlistWriter
	Weather        WeatherService
	Repairs        RepairService
	Colours        ColourOverrideService
	Collections    CollectionService
	Gaps           GapsService
	Insights       InsightsService
	Taste          TasteService
	Trips          TripService
	// Visual is nil when no embedding server is configured.
	Visual         VisualSearch
	Imports        ImportLock
	ProductImports ProductImportService
	Timezones      TimezoneReader
	Images         ImageFetcher
	Now            func() time.Time
}

type TimezoneReader interface {
	LocationTimezone(ctx context.Context) (string, error)
}

type ImportLock interface {
	Running(ctx context.Context) (bool, error)
}

type tools struct {
	logger         *slog.Logger
	scopes         Scopes
	items          ItemService
	outfits        OutfitService
	calendar       CalendarService
	occasions      OccasionService
	wear           WearService
	wantsR         WishlistReader
	wantsW         WishlistWriter
	weather        WeatherService
	repairs        RepairService
	colours        ColourOverrideService
	collections    CollectionService
	gaps           GapsService
	insights       InsightsService
	taste          TasteService
	trips          TripService
	visual         VisualSearch
	imports        ImportLock
	productImports ProductImportService
	timezones      TimezoneReader
	images         ImageFetcher
	now            func() time.Time
}

var (
	errImportInProgress  = errors.New("import in progress: your wardrobe is being replaced, try again when it finishes")
	errUnauthenticated   = errors.New("request is not authenticated")
	errInsufficientScope = errors.New("token lacks the write scope; reconnect and grant write access to use this tool")
)

const instructions = "Gothreads is a personal wardrobe. Every tool acts only on the signed-in user's own wardrobe. " +
	"Dates use YYYY-MM-DD. IDs are UUIDs returned by the search/list tools."

func NewServer(input NewServerInput) *mcp.Server {
	now := input.Now
	if now == nil {
		now = time.Now
	}
	t := &tools{
		logger: input.Logger, scopes: input.Scopes, items: input.Items, outfits: input.Outfits,
		calendar: input.Calendar, occasions: input.Occasions, wear: input.Wear, wantsR: input.WishlistReader, wantsW: input.WishlistWriter,
		weather: input.Weather, repairs: input.Repairs, colours: input.Colours, collections: input.Collections, gaps: input.Gaps, insights: input.Insights, taste: input.Taste, trips: input.Trips, visual: input.Visual, imports: input.Imports, productImports: input.ProductImports, timezones: input.Timezones, images: input.Images, now: now,
	}

	srv := mcp.NewServer(
		&mcp.Implementation{Name: "gothreads", Version: input.Version},
		&mcp.ServerOptions{Instructions: instructions, Logger: input.Logger},
	)
	srv.AddReceivingMiddleware(t.authenticate)
	t.register(srv)
	return srv
}

// authenticate turns the verified bearer token into the request identity so the store's RLS
// scopes every query to the token's user, exactly as the web session does.
func (t *tools) authenticate(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		extra := req.GetExtra()
		if extra == nil {
			return nil, errUnauthenticated
		}
		user, ok := userFromTokenInfo(extra.TokenInfo)
		if !ok {
			return nil, errUnauthenticated
		}
		ctx = identity.SetInContext(ctx, user)
		ctx = withScopes(ctx, extra.TokenInfo.Scopes)
		return next(ctx, method, req)
	}
}

type scopesKey struct{}

func withScopes(ctx context.Context, scopes []string) context.Context {
	return context.WithValue(ctx, scopesKey{}, scopes)
}

func (t *tools) canWrite(ctx context.Context) bool {
	scopes, _ := ctx.Value(scopesKey{}).([]string)
	return slices.Contains(scopes, t.scopes.Write)
}

func (t *tools) writeAllowed(ctx context.Context) error {
	if !t.canWrite(ctx) {
		return errInsufficientScope
	}
	if t.imports == nil {
		return nil
	}
	running, err := t.imports.Running(ctx)
	if err != nil {
		return fmt.Errorf("failed to check for a running import: %w", err)
	}
	if running {
		return errImportInProgress
	}
	return nil
}

func (t *tools) register(srv *mcp.Server) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	write := func(title string, idempotent bool) *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{Title: title, IdempotentHint: idempotent, DestructiveHint: new(false), OpenWorldHint: new(false)}
	}

	mcp.AddTool(srv, &mcp.Tool{
		Name: "search_items", Annotations: readOnly,
		Description: "Search wardrobe items by free text and filters, or archived items by where they went. Returns up to `limit` items (default 50). " +
			"Copies of the same thing come back as one result with copy_count (how many you own); set expand_copies to list each copy. " +
			"With visual search on, a plain text query of 3+ characters also appends items that look like it (match looks_like, with score) after the keyword hits (match keyword); " +
			"look-alikes never include copies of a keyword hit. " +
			"Set missing to any of size, photo or materials to find items that need filling in: an item must lack ALL the listed fields (AND, not OR). " +
			"photo means no photos at all, and a photo still processing doesn't count yet; materials means no material composition. Look-alikes are skipped with missing.",
	}, t.searchItems)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_item", Annotations: readOnly,
		Description: "Get one wardrobe item with full details, including net_cost (price + repairs − sale or refund, per wear) when it has a price, " +
			"copy_count (how many of it you own) and copies (the other items in its copy group with their wears, wash and archive state).",
	}, t.getItem)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_outfits", Annotations: readOnly,
		Description: "List saved outfits, optionally filtered by tag, season or favourites. include_unsaved adds the unsaved outfits made from a day's pieces.",
	}, t.listOutfits)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_outfit", Annotations: readOnly,
		Description: "Get one outfit with its items.",
	}, t.getOutfit)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "get_calendar", Annotations: readOnly,
		Description: "List worn and planned outfits between two dates (inclusive, max 92 days). A day can hold several outfits; is_main marks the one the calendar shows first and entry_id identifies each outfit's entry on its day. " +
			"Each day lists its outfit's items. " +
			"Planned outfits from today on carry warnings, the same ones the web calendar shows: kind (in_wash, at_repair, cold, wash_due, rain, streak), " +
			"a short message, the item_ids involved and blocking when the outfit can't be worn as planned. Cold and rain need a forecast, so only the next few days get them.",
	}, t.getCalendar)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "suggest_outfits_for_day", Annotations: readOnly,
		Description: "Suggest saved outfits for a date using season, rain forecast and how recently they were worn. " +
			"With collection_id, only outfits made entirely from that collection's items are ranked. Never starts an AI job.",
	}, t.suggestOutfits)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "list_wishlist", Annotations: readOnly,
		Description: "List wishlist entries. Tops, bottoms, shoes and dresses include new_outfits: how many new outfits the piece would add to the wardrobe (an upper bound when new_outfits_upper_bound is true because the entry has no formality).",
	}, t.listWishlist)

	mcp.AddTool(srv, &mcp.Tool{
		Name: "log_wear", Annotations: write("Log wear", false),
		Description: "Record that an item was worn on a date (today if omitted). Returns the new wear's wear_id (for delete_wear), the item's wear_count and wears_since_wash. Requires write access.",
	}, t.logWear)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "create_outfit", Annotations: write("Create outfit", false),
		Description: "Save a new outfit from item IDs. Requires write access.",
	}, t.createOutfit)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "update_outfit", Annotations: write("Update outfit", true),
		Description: "Edit a saved outfit. Only the fields you send change: an empty description clears it, and tags, seasons or item_ids replace the whole list " +
			"(empty tags or seasons clear them; item_ids needs at least one item). The name can't be empty. " +
			"Every calendar day that points at the outfit shows its new items, and on days it was worn the wears follow (wear counts and wears since wash). Returns the updated outfit. Requires write access.",
	}, t.updateOutfit)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "delete_outfit",
		Annotations: &mcp.ToolAnnotations{
			Title: "Delete outfit", IdempotentHint: true, DestructiveHint: new(true), OpenWorldHint: new(false),
		},
		Description: "Permanently delete an outfit that was never worn. This can't be undone. The outfit also comes off every calendar day it was planned on " +
			"and out of trip plans, and its outfit photos and share links are deleted. Its items stay. Requires write access.",
	}, t.deleteOutfit)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "save_outfit", Annotations: write("Save outfit", true),
		Description: "Save an unsaved outfit (one made from a day's pieces) so it shows in Outfits, optionally renaming it. Its calendar days stay linked. Requires write access.",
	}, t.saveOutfit)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_calendar_day", Annotations: write("Plan or log outfit for a day", true),
		Description: "Add an outfit to a calendar day: future days are planned, today or earlier are marked worn. Outfits already on the day stay, and the day's main outfit stays main (is_main in the response says whether this outfit is the main one); adding an outfit that is already there changes nothing, except that a planned one for today or earlier is marked worn. " +
			"To make the added outfit the day's main one, call set_calendar_main; to change the items of an outfit already on the day, call set_calendar_entry_items instead of clearing and adding it again. Requires write access.",
	}, t.setCalendarDay)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "clear_calendar_day", Annotations: write("Clear calendar day", true),
		Description: "Remove an outfit from a calendar day. With outfit_id, only that outfit is removed. Without outfit_id, the day's main outfit is removed and any other outfits stay. When the main outfit goes, the next outfit on the day becomes main. " +
			"To change which outfit is main, use set_calendar_main; to fix a day's items, use set_calendar_entry_items rather than clearing and logging it again. Requires write access.",
	}, t.clearCalendarDay)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "add_to_wishlist", Annotations: write("Add to wishlist", false),
		Description: "Add a wishlist entry: kind 'style' for an idea, or 'product' with a shop url. An optional colour swatch and formality make its new outfit count exact. Requires write access.",
	}, t.addToWishlist)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_favourite", Annotations: write("Set favourite", true),
		Description: "Mark or unmark an item or outfit as a favourite. Requires write access.",
	}, t.setFavourite)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "archive_item", Annotations: write("Archive item", true),
		Description: "Archive an item so it is hidden from the wardrobe, outfit builder, suggestions and share links, optionally saying where it went, why, " +
			"what you got back (sold or returned only) and the date it left. On an archived item only the fields you send change; an empty string clears one. " +
			"Requires write access.",
	}, t.archiveItem)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "unarchive_item", Annotations: write("Restore archived item", true),
		Description: "Restore an archived item to the wardrobe and clear its archive note and details. Restoring an active item does nothing. Requires write access.",
	}, t.unarchiveItem)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_item_formality", Annotations: write("Set item formality", true),
		Description: "Set how dressy an item is (casual, smart_casual, smart or formal), or clear it with an empty string. Returns the updated item. Requires write access.",
	}, t.setItemFormality)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "set_item_pattern", Annotations: write("Set item pattern", true),
		Description: "Set an item's fabric pattern (none, stripes, pinstripe, check, gingham, houndstooth, herringbone, polka_dot, floral, camo, leopard, paisley, knit or other), or clear it with an empty string. Returns the updated item. Requires write access.",
	}, t.setItemPattern)
	t.registerWishlist(srv, write)
	t.registerImports(srv, readOnly)
	t.registerPhotoUploads(srv, readOnly)
	t.registerPhotoEdits(srv, write)
	t.registerLaundry(srv, write)
	t.registerWears(srv, readOnly)
	t.registerCalendar(srv, write)
	t.registerItems(srv, write)
	t.registerCopies(srv, write)
	t.registerRepairs(srv, readOnly, write)
	t.registerColourOverrides(srv, readOnly, write)
	t.registerCollections(srv, readOnly, write)
	t.registerGaps(srv, readOnly)
	t.registerInsights(srv, readOnly)
	t.registerTaste(srv, readOnly, write)
	t.registerVisual(srv, readOnly, write)
	t.registerTrips(srv, readOnly, write)
}

func (t *tools) toolError(ctx context.Context, tool string, err error) error {
	switch {
	case errors.Is(err, errInsufficientScope),
		errors.Is(err, errInvalidInput),
		errors.Is(err, service.ErrItemNotFound),
		errors.Is(err, service.ErrOutfitNotFound),
		errors.Is(err, service.ErrOutfitWorn),
		errors.Is(err, service.ErrOutfitDayNotFound),
		errors.Is(err, service.ErrWearNotFound),
		errors.Is(err, service.ErrNotFound),
		errors.Is(err, service.ErrInvalidOutfit),
		errors.Is(err, service.ErrInvalidWant),
		errors.Is(err, service.ErrWantSizeNeedsCategory),
		errors.Is(err, service.ErrRepairNotFound),
		errors.Is(err, service.ErrCollectionNotFound):
		return err
	case errors.Is(err, service.ErrInvalidArchiveDetails),
		errors.Is(err, service.ErrLeftOnInFuture),
		errors.Is(err, service.ErrLeftOnBeforeAcquired),
		errors.Is(err, service.ErrArchiveAmountNotAllowed),
		errors.Is(err, service.ErrInvalidRepair),
		errors.Is(err, service.ErrRepairDateInFuture),
		errors.Is(err, service.ErrRepairDateOrder),
		errors.Is(err, service.ErrRepairAlreadyDone),
		errors.Is(err, service.ErrInvalidSwatchPair),
		errors.Is(err, service.ErrInvalidWantStyle),
		errors.Is(err, service.ErrInvalidWantCategory),
		errors.Is(err, service.ErrSizeSystemNotAllowed),
		errors.Is(err, service.ErrSizeValueInvalid),
		errors.Is(err, service.ErrTooManyExtraSizes),
		errors.Is(err, service.ErrExtraSizeWithoutMain),
		errors.Is(err, service.ErrFitInvalid),
		errors.Is(err, service.ErrFitNoteTooLong),
		errors.Is(err, service.ErrInvalidItem),
		errors.Is(err, service.ErrTooManyCopies),
		errors.Is(err, service.ErrMixedCategories),
		errors.Is(err, service.ErrCopySelection),
		errors.Is(err, service.ErrInvalidFormality),
		errors.Is(err, service.ErrInvalidMoney),
		errors.Is(err, service.ErrAcquiredAfterLeftOn),
		errors.Is(err, service.ErrTooManyMaterials),
		errors.Is(err, service.ErrMaterialNameMissing),
		errors.Is(err, service.ErrMaterialNameTooLong),
		errors.Is(err, service.ErrMaterialPercentInvalid),
		errors.Is(err, service.ErrMaterialDuplicate),
		errors.Is(err, service.ErrMaterialsOver100),
		errors.Is(err, service.ErrMaterialPartTooLong),
		errors.Is(err, carelabel.ErrInvalid),
		errors.Is(err, service.ErrInvalidVerdict),
		errors.Is(err, service.ErrInvalidPattern),
		errors.Is(err, service.ErrInvalidCollection),
		errors.Is(err, service.ErrImportNotRetryable),
		errors.Is(err, service.ErrCollectionNameTaken),
		errors.Is(err, service.ErrInvalidTripSettings),
		errors.Is(err, service.ErrInvalidTripDay),
		errors.Is(err, service.ErrTripConflict),
		errors.Is(err, service.ErrTripOverlap),
		errors.Is(err, service.ErrTripWouldDropLooks),
		errors.Is(err, service.ErrEmptyTripOutfit),
		errors.Is(err, errTooManyPhotos),
		errors.Is(err, errPhotoTooLarge),
		errors.Is(err, errPhotosTooLarge),
		errors.Is(err, errUnsupportedImage),
		errors.Is(err, errPhotoSource),
		errors.Is(err, errPhotoBase64),
		errors.Is(err, errPhotoUnreadable):
		return fmt.Errorf("%w: %w", errInvalidInput, err)
	default:
		t.logger.ErrorContext(ctx, "mcp tool failed", slog.String("tool", tool), slog.Any("error", err))
		return fmt.Errorf("failed to run %s", tool)
	}
}
