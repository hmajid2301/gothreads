package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/service/carelabel"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type ItemService interface {
	UploadAndAnalyzeMany(ctx context.Context, userID uuid.UUID, input service.UploadAndAnalyzeManyInput) (service.UploadAndAnalyzeManyResult, error)
	ListRecentItemUploads(ctx context.Context, userID uuid.UUID, limit int32) ([]service.ItemUpload, error)
	RetryUpload(ctx context.Context, input service.RetryUploadInput) (service.ItemUpload, error)
	ReuploadPhoto(ctx context.Context, input service.ReuploadPhotoInput) (service.ItemUpload, error)
	CreateItem(ctx context.Context, userID uuid.UUID, input service.CreateItemInput) (service.Item, error)
	GetItem(ctx context.Context, itemID uuid.UUID) (service.Item, error)
	ListCopies(ctx context.Context, groupID *uuid.UUID) ([]service.Item, error)
	ListItems(ctx context.Context) ([]service.Item, error)
	ListArchivedItems(ctx context.Context) ([]service.Item, error)
	FacetCounts(ctx context.Context) (service.FacetCounts, error)
	CountArchivedByDestination(ctx context.Context) (map[string]int, error)
	SearchItems(ctx context.Context, filter service.ItemFilter) ([]service.Item, error)
	ListItemFilterValues(ctx context.Context) (service.ItemFilterValues, error)
	ListMaterialSuggestions(ctx context.Context) ([]string, error)
	ListRetailers(ctx context.Context) ([]string, error)
	UpdateItem(ctx context.Context, itemID uuid.UUID, input service.UpdateItemInput) (service.Item, error)
	SetItemArchived(ctx context.Context, input service.SetItemArchivedInput) (service.Item, error)
	SetItemFavourite(ctx context.Context, itemID uuid.UUID, favourite bool) (service.Item, error)
	SetItemInWash(ctx context.Context, itemID uuid.UUID, inWash bool) (service.Item, error)
	SetItemDraft(ctx context.Context, itemID uuid.UUID, draft bool) (service.Item, error)
	PublishItem(ctx context.Context, itemID uuid.UUID) error
	CloneItem(ctx context.Context, userID, itemID uuid.UUID) (service.Item, error)
	ActiveCopies(ctx context.Context, item service.Item) ([]service.Item, error)
	SetCopyCount(ctx context.Context, in service.SetCopyCountInput) (service.CopyCountResult, error)
	AddItemCopies(ctx context.Context, in service.AddItemCopiesInput) ([]service.Item, error)
	ArchiveCopies(ctx context.Context, item service.Item, ids []uuid.UUID) error
	SuggestCare(ctx context.Context, in service.SuggestCareInput) (service.Item, error)
	SuggestSwatch(ctx context.Context, itemID uuid.UUID) (string, error)
	SuggestFormality(ctx context.Context, itemID uuid.UUID) (string, error)
	SuggestPattern(ctx context.Context, itemID uuid.UUID) (string, error)
	SuggestCareIcons(ctx context.Context, in service.SuggestCareIconsInput) ([]carelabel.Instruction, error)
	StyleMatches(ctx context.Context, itemID uuid.UUID) ([]service.StyleMatch, error)
	DeleteItem(ctx context.Context, itemID uuid.UUID) error
	AddItemPhoto(ctx context.Context, input service.AddItemPhotoInput) (service.ItemUpload, error)
	CountPendingItemPhotos(ctx context.Context, userID, itemID uuid.UUID) (int, error)
	DeleteItemPhoto(ctx context.Context, itemID, photoID uuid.UUID) error
	SetItemPhotoAsCover(ctx context.Context, itemID, photoID uuid.UUID) error
	QueuePhotoBackground(ctx context.Context, in service.QueuePhotoBackgroundInput) (service.QueuedPhotoBackground, error)
	GetPhotoBackgroundJob(ctx context.Context, in service.PhotoBackgroundJobInput) (service.ItemUpload, error)
	PendingPhotoBackground(ctx context.Context, itemID uuid.UUID) (service.QueuedPhotoBackground, error)
	UndoPhotoBackground(ctx context.Context, in service.PhotoBackgroundJobInput) error
}

type OutfitGetter interface {
	GetOutfit(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
	ListOutfitsForItem(ctx context.Context, itemID uuid.UUID) ([]service.Outfit, error)
}

type WantGetter interface {
	GetWant(ctx context.Context, id uuid.UUID) (service.Want, error)
}

type createItemRequest struct {
	Name             string                  `json:"name" validate:"required,min=1,max=255"`
	Description      string                  `json:"description" validate:"max=1000"`
	Category         string                  `json:"category" validate:"required,oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	Brand            string                  `json:"brand" validate:"max=100"`
	Color            string                  `json:"color" validate:"max=50"`
	Size             sizeRequest             `json:"size"`
	ImageURL         string                  `json:"image_url" validate:"omitempty,url"`
	Price            string                  `json:"price" validate:"omitempty,max=12"`
	Currency         string                  `json:"currency" validate:"required_with=Price,omitempty,iso4217"`
	Retailer         string                  `json:"retailer" validate:"max=100"`
	SourceURL        string                  `json:"source_url" validate:"omitempty,http_url,max=2048"`
	CareInstructions []carelabel.Instruction `json:"care_instructions"`
	Quantity         *int                    `json:"quantity" validate:"omitempty,min=1,max=12"`
}

type createByHandRequest struct {
	Name     string `json:"name" validate:"required,min=1,max=255"`
	Category string `json:"category" validate:"omitempty,oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	Brand    string `json:"brand" validate:"max=100"`
	Color    string `json:"color" validate:"max=50"`
	Retailer string `json:"retailer" validate:"max=100"`
	Quantity int    `json:"quantity" validate:"min=1,max=12"`
}

type updateItemRequest struct {
	Name             string                   `json:"name" validate:"required,min=1,max=255"`
	Description      string                   `json:"description" validate:"max=1000"`
	Category         string                   `json:"category" validate:"required,oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	Brand            string                   `json:"brand" validate:"max=100"`
	Color            string                   `json:"color" validate:"max=50"`
	ColorSwatch      string                   `json:"color_swatch" validate:"omitempty,oneof=Beige Black Blue Brown Burgundy Green Grey 'Light blue' Navy Orange Pattern Pink Purple Red Stripes White Yellow"`
	Size             sizeRequest              `json:"size"`
	ImageURL         string                   `json:"image_url" validate:"omitempty,url"`
	Price            string                   `json:"price" validate:"omitempty,max=12"`
	Currency         string                   `json:"currency" validate:"required_with=Price,omitempty,iso4217"`
	Retailer         string                   `json:"retailer" validate:"max=100"`
	SourceURL        string                   `json:"source_url" validate:"omitempty,http_url,max=2048"`
	AccessoryType    string                   `json:"accessory_type" validate:"omitempty,oneof=Bag Belt Hat Scarf Jewellery Watch Sunglasses Gloves Tie Socks Other"`
	OuterwearType    string                   `json:"outerwear_type" validate:"omitempty,oneof=Jumper Cardigan Hoodie Sweatshirt Fleece Gilet Jacket Coat Blazer Suit Raincoat Other"`
	Formality        string                   `json:"formality" validate:"omitempty,oneof=casual smart_casual smart formal"`
	Pattern          string                   `json:"pattern" validate:"omitempty,oneof=none stripes pinstripe check gingham houndstooth herringbone polka_dot floral camo leopard paisley knit other"`
	Materials        []materialRequest        `json:"materials" validate:"max=10"`
	WashingDetails   string                   `json:"washing_details" validate:"max=2000"`
	CareInstructions *[]carelabel.Instruction `json:"care_instructions"`
	AcquiredOn       string                   `json:"acquired_on" validate:"omitempty,datetime=2006-01-02"`
	LaundryThreshold string                   `json:"laundry_threshold" validate:"omitempty,number"`
	OutdoorLayer     string                   `json:"outdoor_layer"`
	OutdoorLayerMode string                   `json:"outdoor_layer_mode" validate:"omitempty,oneof=default override"`
	Seasons          []string                 `json:"seasons" validate:"max=4,dive,oneof=spring summer autumn winter"`
	ReturnTo         string                   `json:"return_to"`
	Quantity         *int                     `json:"quantity" validate:"omitempty,min=1,max=12"`
	ArchiveIDs       []string                 `json:"archive_ids" validate:"max=11,dive,uuid"`
}

type itemResponse struct {
	ID               uuid.UUID               `json:"id"`
	UserID           uuid.UUID               `json:"user_id"`
	Name             string                  `json:"name"`
	Description      string                  `json:"description,omitempty"`
	Category         string                  `json:"category"`
	Brand            string                  `json:"brand,omitempty"`
	Color            string                  `json:"color,omitempty"`
	Size             string                  `json:"size,omitempty"`
	ImageURL         string                  `json:"image_url,omitempty"`
	Price            string                  `json:"price,omitempty"`
	Currency         string                  `json:"currency,omitempty"`
	Retailer         string                  `json:"retailer,omitempty"`
	SourceURL        string                  `json:"source_url,omitempty"`
	CareInstructions []carelabel.Instruction `json:"care_instructions,omitempty"`
}

type ItemHandler struct {
	logger   *slog.Logger
	service  ItemService
	outfits  OutfitGetter
	wants    WantGetter
	fit      ItemFitViewer
	wears    ItemWearLister
	repairs  ItemRepairLister
	ratings  RatingActivityReader
	validate *validator.Validate

	shareBodyBytes int64
}

type ItemWearLister interface {
	ListItemWear(ctx context.Context, itemID uuid.UUID) ([]service.WearEvent, error)
}

type ItemRepairLister interface {
	ListItemRepairs(ctx context.Context, itemID uuid.UUID) ([]service.Repair, error)
}

type ItemFitViewer interface {
	LatestFitCheck(ctx context.Context, itemID uuid.UUID) (service.FitCheck, error)
}

type RatingActivityReader interface {
	ListRecentOutfitRatingActivity(ctx context.Context, userID uuid.UUID, limit int32) ([]service.OutfitRatingActivity, error)
}

func (h *ItemHandler) WithRatingActivity(ratings RatingActivityReader) *ItemHandler {
	h.ratings = ratings
	return h
}

func (h *ItemHandler) WithFit(fit ItemFitViewer) *ItemHandler {
	h.fit = fit
	return h
}

func (h *ItemHandler) WithWears(wears ItemWearLister) *ItemHandler {
	h.wears = wears
	return h
}

func (h *ItemHandler) WithRepairs(repairs ItemRepairLister) *ItemHandler {
	h.repairs = repairs
	return h
}

func (h *ItemHandler) WithOutfits(outfits OutfitGetter) *ItemHandler {
	h.outfits = outfits
	return h
}

func (h *ItemHandler) WithWants(wants WantGetter) *ItemHandler {
	h.wants = wants
	return h
}

func NewItemHandler(
	logger *slog.Logger,
	service ItemService,
) *ItemHandler {
	return &ItemHandler{
		logger:   logger,
		service:  service,
		validate: validator.New(),
	}
}

func (h *ItemHandler) ShowNewItem(w http.ResponseWriter, r *http.Request) {
	input := pages.NewItemInput{}
	if h.wants != nil {
		if wantID, err := uuid.FromString(r.URL.Query().Get("want")); err == nil && wantID != uuid.Nil {
			if want, err := h.wants.GetWant(r.Context(), wantID); err == nil {
				input = pages.NewItemInput{Prefill: true, Name: want.Name, Category: want.Category, Brand: want.Brand}
				if want.Size != nil {
					input.Size = service.ItemSize{Main: want.Size}
				}
				if len(want.Links) > 0 {
					input.SourceURL = want.Links[0].URL
					if want.Links[0].Price != nil {
						input.Price = want.Links[0].Price.Decimal()
						input.Currency = want.Links[0].Price.Currency
					}
				}
			}
		}
	}
	if shared := strings.TrimSpace(r.URL.Query().Get("url")); shared != "" {
		input.ImportURLs = shared
	} else if shared := strings.TrimSpace(r.URL.Query().Get("text")); shared != "" {
		input.ImportURLs = shared
	}
	input.Shared = r.URL.Query().Get("shared") == "1"
	input.Retailers = h.retailerSuggestions(r.Context())
	templ.Handler(pages.NewItem(input)).ServeHTTP(w, r)
}

func (h *ItemHandler) retailerSuggestions(ctx context.Context) []string {
	retailers, err := h.service.ListRetailers(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to list retailers", slog.Any("error", err))
		return nil
	}
	return retailers
}

func (h *ItemHandler) CreateItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var reqBody createItemRequest
	if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
		h.logger.ErrorContext(ctx, "failed to decode request body", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	if err := h.validate.Struct(reqBody); err != nil {
		if errs, ok := err.(validator.ValidationErrors); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return
	}

	price, err := parsePrice(reqBody.Price, reqBody.Currency)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Price must be a positive amount like 79.99")
		return
	}

	item, err := h.service.CreateItem(ctx, user.UserID, service.CreateItemInput{
		Name:             reqBody.Name,
		Description:      reqBody.Description,
		Category:         reqBody.Category,
		Brand:            reqBody.Brand,
		Color:            reqBody.Color,
		Size:             itemSizeFromRequest(reqBody.Size),
		ImageURL:         reqBody.ImageURL,
		Price:            price,
		Retailer:         reqBody.Retailer,
		SourceURL:        reqBody.SourceURL,
		CareInstructions: reqBody.CareInstructions,
		Quantity:         derefInt(reqBody.Quantity),
	})
	if err != nil {
		if errors.Is(err, carelabel.ErrInvalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Check the care instructions")
			return
		}
		if msg, ok := sizeErrorMessage(err); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
			return
		}
		h.logger.ErrorContext(ctx, "failed to create item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to create item")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(toItemResponse(item)); err != nil {
		h.logger.ErrorContext(ctx, "failed to encode response", slog.Any("error", err))
	}
}

func (h *ItemHandler) GetItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemIDStr := r.PathValue("id")
	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	if target, ok := oldItemTabRedirect(itemID, r.URL.Query().Get("tab")); ok {
		http.Redirect(w, r, target, http.StatusFound)
		return
	}

	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to get item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get item")
		return
	}

	var outfits []service.Outfit
	if h.outfits != nil {
		outfits, err = h.outfits.ListOutfitsForItem(ctx, itemID)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list outfits for item", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get item")
			return
		}
	}

	copies, err := h.service.ActiveCopies(ctx, item)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list copies", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get item")
		return
	}

	today := clock.Today(ctx)
	month := r.URL.Query().Get("month")
	if _, ok := parseWearMonth(month, today); !ok {
		month = ""
	}
	in := pages.ItemDetailInput{Item: item, Outfits: outfits, Copies: copies, Tab: r.URL.Query().Get("tab"), Month: month, Today: today.Format(time.DateOnly)}
	if h.wears != nil {
		in.Wears, err = h.wears.ListItemWear(ctx, itemID)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list item wear", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get item")
			return
		}
	}
	if item.AtRepair && h.repairs != nil {
		repairs, err := h.repairs.ListItemRepairs(ctx, itemID)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list item repairs", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get item")
			return
		}
		in.OpenRepair = pages.OpenRepair(repairs)
	}
	tabSwap := r.Header.Get("HX-Target") == "item-tab"
	if h.fit != nil && (!tabSwap || in.Tab != "history") {
		check, err := h.fit.LatestFitCheck(ctx, itemID)
		switch {
		case err == nil:
			in.LastFitCheck = &check
		case !errors.Is(err, service.ErrFitCheckNotFound):
			h.logger.WarnContext(ctx, "failed to load last fit check", slog.Any("error", err), slog.String("item_id", itemID.String()))
		}
	}

	w.Header().Set("Content-Type", "text/html")
	if tabSwap {
		templ.Handler(pages.ItemTabSwap(in)).ServeHTTP(w, r)
		return
	}
	in.PendingPhotos = h.photosPending(ctx, itemID)
	templ.Handler(pages.ItemDetailPage(in)).ServeHTTP(w, r)
}

func oldItemTabRedirect(itemID uuid.UUID, tab string) (string, bool) {
	switch tab {
	case "wear":
		return fmt.Sprintf("/items/%s?tab=history", itemID), true
	case "fit":
		return pages.ItemAnchorURL(itemID, "fit"), true
	case "repairs":
		return pages.ItemAnchorURL(itemID, "care-repairs"), true
	}
	return "", false
}

func (h *ItemHandler) SuggestCare(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid care request")
		return
	}
	form := struct {
		Photo string `json:"photo" validate:"omitempty,max=512,startswith=/images/"`
	}{Photo: r.PostForm.Get("photo")}
	if err := h.validate.Struct(form); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		} else {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid care request")
		}
		return
	}
	item, err := h.service.SuggestCare(ctx, service.SuggestCareInput{ItemID: itemID, Photo: form.Photo})
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
		return
	case errors.Is(err, service.ErrCareUnavailable):
		h.logger.WarnContext(ctx, "failed to suggest care", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadGateway, "Couldn't get care tips right now. Try again later.")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to suggest care", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get care tips")
		return
	}

	templ.Handler(pages.ItemCare(item, true)).ServeHTTP(w, r)
}

func (h *ItemHandler) StyleMatchesIdle(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	templ.Handler(pages.StyleMatchesAction(pages.StyleMatchesActionInput{ItemID: id})).ServeHTTP(w, r)
}

func (h *ItemHandler) StyleMatches(w http.ResponseWriter, r *http.Request) {
	if aiActionOff(w, r) {
		return
	}
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	in := pages.StyleMatchesActionInput{ItemID: id, State: components.AIPending}
	if r.URL.Query().Get("run") != "1" {
		templ.Handler(pages.StyleMatchesAction(in)).ServeHTTP(w, r)
		return
	}
	matches, err := h.service.StyleMatches(r.Context(), id)
	if err != nil {
		status, reason := http.StatusBadGateway, "Couldn’t find style matches right now."
		if errors.Is(err, service.ErrItemNotFound) {
			status, reason = http.StatusNotFound, "Item not found"
		}
		in.State = components.AIError
		response.ErrorFragmentWithToast(w, r, response.ErrorFragment{Status: status, Message: reason, View: pages.StyleMatchesAction(in)})
		return
	}
	in.State, in.Matches = components.AIDone, matches
	templ.Handler(pages.StyleMatchesAction(in)).ServeHTTP(w, r)
}

func (h *ItemHandler) SuggestSwatch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	swatch, err := h.service.SuggestSwatch(ctx, itemID)
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
		return
	case errors.Is(err, service.ErrSwatchUnavailable):
		h.logger.WarnContext(ctx, "failed to suggest swatch", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadGateway, "Couldn't suggest a colour right now. Pick one yourself.")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to suggest swatch", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to suggest a colour")
		return
	}

	templ.Handler(pages.SwatchPicker(pages.SwatchPickerInput{ItemID: itemID, Selected: swatch, Suggested: true})).ServeHTTP(w, r)
}

func (h *ItemHandler) SuggestFormality(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	formality, err := h.service.SuggestFormality(ctx, itemID)
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
		return
	case errors.Is(err, service.ErrFormalityUnavailable):
		h.logger.WarnContext(ctx, "failed to suggest formality", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadGateway, "Couldn't suggest formality right now. Pick one yourself.")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to suggest formality", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to suggest formality")
		return
	}

	templ.Handler(pages.FormalityPicker(pages.FormalityPickerInput{ItemID: itemID, Selected: formality, Suggested: true, CanAsk: true})).ServeHTTP(w, r)
}

func (h *ItemHandler) SuggestPattern(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	pattern, err := h.service.SuggestPattern(ctx, itemID)
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
		return
	case errors.Is(err, service.ErrPatternUnavailable):
		h.logger.WarnContext(ctx, "failed to suggest pattern", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadGateway, "Couldn't suggest a pattern right now. Pick one yourself.")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to suggest pattern", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to suggest a pattern")
		return
	}

	templ.Handler(pages.PatternPicker(pages.PatternPickerInput{ItemID: itemID, Selected: pattern, Suggested: true, CanAsk: true})).ServeHTTP(w, r)
}

func (h *ItemHandler) SuggestCareIcons(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid care request")
		return
	}
	form := struct {
		Photo string `json:"care_photo" validate:"omitempty,max=512,startswith=/images/"`
		Notes string `json:"care_notes" validate:"max=2000"`
	}{Photo: r.PostForm.Get("care_photo"), Notes: r.PostForm.Get("care_notes")}
	if err := h.validate.Struct(form); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		} else {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid care request")
		}
		return
	}
	previous, err := careFromForm(r.PostForm)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Check the care instructions")
		return
	}

	rows, err := h.service.SuggestCareIcons(ctx, service.SuggestCareIconsInput{ItemID: itemID, Notes: form.Notes, Photo: form.Photo})
	switch {
	case errors.Is(err, service.ErrCareIconsNoSource):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Add care notes or pick a care label photo first")
		return
	case errors.Is(err, service.ErrCareIconsNotFound):
		response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, "Couldn't find any care instructions to fill in")
		return
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
		return
	case errors.Is(err, service.ErrCareUnavailable):
		h.logger.WarnContext(ctx, "failed to suggest care icons", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadGateway, "Couldn't read the care instructions right now. Try again later.")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to suggest care icons", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to fill the care icons")
		return
	}

	in := pages.CareFieldInput{Rows: rows, Source: pages.CareSourceNotes}
	if form.Photo != "" {
		in.Source = pages.CareSourcePhoto
	}
	if previous != nil {
		in.Previous = *previous
	}
	templ.Handler(pages.CareField(in)).ServeHTTP(w, r)
}

func (h *ItemHandler) EditItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemIDStr := r.PathValue("id")
	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to get item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get item")
		return
	}

	input := pages.EditItemInput{
		Item:                item,
		AISource:            r.URL.Query().Get("source") == "ai",
		MaterialSuggestions: materialSuggestions(ctx, h.logger, h.service),
		Retailers:           h.retailerSuggestions(ctx),
		PendingPhotos:       h.photosPending(ctx, itemID),
	}
	input.Copies, err = h.service.ActiveCopies(ctx, item)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list copies", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get item")
		return
	}
	if returnTo, ok := safeOutfitReturnTo(r.URL.Query().Get("return_to")); ok {
		input.ReturnTo = returnTo
		input.ReturnLabel = h.returnLabel(ctx, returnTo)
	}

	w.Header().Set("Content-Type", "text/html")
	templ.Handler(pages.EditItem(input)).ServeHTTP(w, r)
}

func (h *ItemHandler) returnLabel(ctx context.Context, returnTo string) string {
	outfitID, ok := outfitEditID(strings.Split(strings.TrimPrefix(returnTo, "/"), "/"))
	if !ok || h.outfits == nil {
		return ""
	}
	outfit, err := h.outfits.GetOutfit(ctx, outfitID)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to get outfit for return link", slog.String("outfit_id", outfitID.String()), slog.Any("error", err))
		return ""
	}
	return outfit.Name
}

func (h *ItemHandler) ListItems(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	items, err := h.service.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to list items")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(toItemResponses(items)); err != nil {
		h.logger.ErrorContext(ctx, "failed to encode response", slog.Any("error", err))
	}
}

func (h *ItemHandler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemIDStr := r.PathValue("id")
	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var reqBody updateItemRequest
	isJSON := strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")
	if isJSON {
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid form data")
			return
		}
		reqBody = updateItemRequest{
			Name:             r.FormValue("name"),
			Description:      r.FormValue("description"),
			Category:         r.FormValue("category"),
			Brand:            r.FormValue("brand"),
			Color:            r.FormValue("color"),
			ColorSwatch:      r.FormValue("color_swatch"),
			ImageURL:         r.FormValue("image_url"),
			Price:            r.FormValue("price"),
			Currency:         r.FormValue("currency"),
			Retailer:         strings.TrimSpace(r.FormValue("retailer")),
			SourceURL:        r.FormValue("source_url"),
			AccessoryType:    r.FormValue("accessory_type"),
			OuterwearType:    r.FormValue("outerwear_type"),
			Formality:        r.FormValue("formality"),
			Pattern:          r.FormValue("pattern"),
			WashingDetails:   strings.TrimSpace(r.FormValue("washing_details")),
			AcquiredOn:       r.FormValue("acquired_on"),
			LaundryThreshold: strings.TrimSpace(r.FormValue("laundry_threshold")),
			OutdoorLayer:     r.FormValue("outdoor_layer"),
			OutdoorLayerMode: r.FormValue("outdoor_layer_mode"),
			Seasons:          r.Form["seasons"],
			ReturnTo:         r.FormValue("return_to"),
			Quantity:         formQuantity(r.Form),
			ArchiveIDs:       r.Form["archive_ids"],
		}
	}

	materials := materialsFromRequest(reqBody.Materials)
	if !isJSON {
		care, err := careFromForm(r.Form)
		if err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Check the care instructions")
			return
		}
		reqBody.CareInstructions = care
		formMaterials, err := materialsFromForm(r)
		if err != nil {
			msg, _ := materialErrorMessage(err)
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
			return
		}
		materials = formMaterials
	}

	if err := h.validate.Struct(reqBody); err != nil {
		if errs, ok := err.(validator.ValidationErrors); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return
	}

	price, err := parsePrice(reqBody.Price, reqBody.Currency)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Price must be a positive amount like 79.99")
		return
	}

	acquiredOn, err := parseAcquiredOn(reqBody.AcquiredOn, clock.Today(ctx))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Acquired date can't be in the future")
		return
	}

	laundryThreshold, err := parseOptionalLaundryThreshold(reqBody.LaundryThreshold)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, fmt.Sprintf("Wears per wash must be between %d (never wash) and %d", service.NeverWashThreshold, service.MaxLaundryThreshold))
		return
	}

	size := itemSizeFromRequest(reqBody.Size)
	if !isJSON {
		size = itemSizeFromForm(r)
	}

	copyCount, ok := h.checkCopyCount(w, r, itemID, reqBody)
	if !ok {
		return
	}

	item, err := h.service.UpdateItem(ctx, itemID, service.UpdateItemInput{
		Name:             reqBody.Name,
		Description:      reqBody.Description,
		Category:         reqBody.Category,
		Brand:            reqBody.Brand,
		Color:            reqBody.Color,
		ColorSwatch:      reqBody.ColorSwatch,
		Size:             size,
		ImageURL:         reqBody.ImageURL,
		Price:            price,
		Retailer:         reqBody.Retailer,
		SourceURL:        reqBody.SourceURL,
		AccessoryType:    reqBody.AccessoryType,
		OuterwearType:    reqBody.OuterwearType,
		Formality:        reqBody.Formality,
		Pattern:          reqBody.Pattern,
		Materials:        materials,
		WashingDetails:   reqBody.WashingDetails,
		CareInstructions: reqBody.CareInstructions,
		AcquiredOn:       acquiredOn,
		LaundryThreshold: laundryThreshold,
		OutdoorLayer:     parseOutdoorLayer(reqBody.OutdoorLayerMode, reqBody.OutdoorLayer),
		Seasons:          reqBody.Seasons,
	})
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		if msg, ok := materialErrorMessage(err); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
			return
		}
		if msg, ok := sizeErrorMessage(err); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
			return
		}
		if errors.Is(err, carelabel.ErrInvalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Check the care instructions")
			return
		}
		if errors.Is(err, service.ErrAcquiredAfterLeftOn) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Acquired date can't be after it left")
			return
		}
		if errors.Is(err, service.ErrInvalidFormality) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Unknown formality")
			return
		}
		if errors.Is(err, service.ErrInvalidPattern) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Unknown pattern")
			return
		}
		h.logger.ErrorContext(ctx, "failed to update item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update item")
		return
	}

	if copyCount != nil {
		next, ok := h.applyCopyCount(w, r, item, *copyCount)
		if !ok {
			return
		}
		item = next
	}

	if r.Header.Get("HX-Request") == "true" {
		if returnTo, ok := safeOutfitReturnTo(reqBody.ReturnTo); ok {
			w.Header().Set("HX-Redirect", returnTo)
			response.SuccessWithToast(w, r, "Item saved · back to your outfit")
			return
		}
		w.Header().Set("HX-Redirect", fmt.Sprintf("/items/%s", item.ID.String()))
		response.SuccessWithToast(w, r, "Item updated")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(toItemResponse(item)); err != nil {
		h.logger.ErrorContext(ctx, "failed to encode response", slog.Any("error", err))
	}
}

func (h *ItemHandler) PublishItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	if err := h.service.PublishItem(ctx, itemID); err != nil {
		switch {
		case errors.Is(err, service.ErrItemNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
		case errors.Is(err, service.ErrInvalidItem):
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick a category")
		default:
			h.logger.ErrorContext(ctx, "failed to publish item", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update item")
		}
		return
	}

	w.Header().Set("HX-Redirect", fmt.Sprintf("/items/%s", itemID.String()))
	response.SuccessWithToast(w, r, "Item marked as done")
}

func (h *ItemHandler) DeleteItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemIDStr := r.PathValue("id")
	itemID, err := uuid.FromString(itemIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	err = h.service.DeleteItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to delete item")
		return
	}

	w.Header().Set("HX-Redirect", "/wardrobe")
	response.SuccessWithToast(w, r, "Item deleted")
}

func (h *ItemHandler) SetFavourite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	item, err := h.service.SetItemFavourite(ctx, itemID, r.Method == http.MethodPut)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to set item favourite", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update item")
		return
	}
	templ.Handler(components.FavouriteButton("item-favourite", fmt.Sprintf("/items/%s/favourite", item.ID), item.Favourite)).ServeHTTP(w, r)
}

func (h *ItemHandler) SetInWash(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	if _, err := h.service.SetItemInWash(ctx, itemID, r.Method == http.MethodPut); err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to set item in wash", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update item")
		return
	}
	item, err := h.service.GetItem(ctx, itemID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload item after wash change", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update item")
		return
	}
	laundry := pages.ItemLaundry(item)
	templ.Handler(templ.Join(pages.WashButton(laundry, true), pages.LaundryCard(laundry, true))).ServeHTTP(w, r)
}

type archiveItemRequest struct {
	Note        string `form:"note" validate:"max=200"`
	Then        string `form:"then" validate:"omitempty,oneof=wardrobe item"`
	Destination string `form:"destination" validate:"omitempty,oneof=sold donated gave_away recycled binned lost returned other"`
	Why         string `form:"why" validate:"omitempty,oneof=worn_out doesnt_fit not_my_style upgraded damaged other"`
	Amount      string `form:"amount" validate:"omitempty,max=12"`
	Currency    string `form:"currency" validate:"required_with=Amount,omitempty,iso4217"`
	LeftOn      string `form:"left_on" validate:"omitempty,datetime=2006-01-02"`
}

type unarchiveItemRequest struct {
	From string `json:"from" validate:"omitempty,oneof=toast"`
}

func (h *ItemHandler) ArchiveItem(w http.ResponseWriter, r *http.Request) {
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	req := archiveItemRequest{
		Note:        strings.TrimSpace(r.FormValue("note")),
		Then:        r.FormValue("then"),
		Destination: r.FormValue("destination"),
		Why:         r.FormValue("why"),
		Amount:      strings.TrimSpace(r.FormValue("amount")),
		Currency:    r.FormValue("currency"),
		LeftOn:      r.FormValue("left_on"),
	}
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid archive request")
		return
	}
	amount, err := service.ParseMoney(req.Amount, req.Currency)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Amount must be a positive amount like 35.00")
		return
	}
	details := service.ArchiveDetails{Destination: req.Destination, Why: req.Why, Amount: amount}
	if req.LeftOn != "" {
		leftOn, err := time.Parse(time.DateOnly, req.LeftOn)
		if err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Left date must be a date")
			return
		}
		details.LeftOn = &leftOn
	}

	if !h.setArchived(w, r, service.SetItemArchivedInput{ItemID: itemID, Archived: true, Note: req.Note, Details: details}) {
		return
	}

	switch req.Then {
	case "wardrobe":
		h.setFlash(w, r, flash.Message{Kind: flash.ItemArchived, IDs: []uuid.UUID{itemID}})
		w.Header().Set("HX-Redirect", "/wardrobe")
	case "item":
		h.setFlash(w, r, flash.Message{Kind: flash.ItemArchiveSaved, IDs: []uuid.UUID{itemID}})
		w.Header().Set("HX-Refresh", "true")
	default:
		h.setFlash(w, r, flash.Message{Kind: flash.ItemArchived, IDs: []uuid.UUID{itemID}})
		w.Header().Set("HX-Refresh", "true")
	}
}

func (h *ItemHandler) UnarchiveItem(w http.ResponseWriter, r *http.Request) {
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var req unarchiveItemRequest
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req)
		if err != nil && !errors.Is(err, io.EOF) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid unarchive request")
			return
		}
	}
	if !h.validArchiveRequest(w, r, req) {
		return
	}

	if !h.setArchived(w, r, service.SetItemArchivedInput{ItemID: itemID}) {
		return
	}

	kind := flash.ItemUnarchived
	if req.From == "toast" {
		kind = flash.ItemRestored
	}
	h.setFlash(w, r, flash.Message{Kind: kind, IDs: []uuid.UUID{itemID}})
	w.Header().Set("HX-Refresh", "true")
}

func (h *ItemHandler) validArchiveRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	err := h.validate.Struct(req)
	if err == nil {
		return true
	}
	var errs validator.ValidationErrors
	if errors.As(err, &errs) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
		return false
	}
	response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid archive request")
	return false
}

func (h *ItemHandler) setArchived(w http.ResponseWriter, r *http.Request, input service.SetItemArchivedInput) bool {
	ctx := r.Context()
	if _, err := h.service.SetItemArchived(ctx, input); err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return false
		}
		if msg, ok := archiveErrorMessage(err); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
			return false
		}
		h.logger.ErrorContext(ctx, "failed to set item archived", slog.Any("error", err), slog.Bool("archived", input.Archived))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update item")
		return false
	}
	return true
}

func archiveErrorMessage(err error) (string, bool) {
	switch {
	case errors.Is(err, service.ErrLeftOnInFuture):
		return "Left date can't be in the future", true
	case errors.Is(err, service.ErrLeftOnBeforeAcquired):
		return "Left date can't be before you got it", true
	case errors.Is(err, service.ErrArchiveAmountNotAllowed):
		return "Only sold or returned items have an amount", true
	case errors.Is(err, service.ErrInvalidArchiveDetails):
		return "Check the archive details", true
	default:
		return "", false
	}
}

func (h *ItemHandler) setFlash(w http.ResponseWriter, r *http.Request, m flash.Message) {
	if err := flash.Set(w, r, m); err != nil {
		h.logger.ErrorContext(r.Context(), "failed to set flash", slog.Any("error", err), slog.String("kind", string(m.Kind)))
	}
}

func (h *ItemHandler) CloneItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	user := auth.MustGetFromContext(ctx)
	clone, err := h.service.CloneItem(ctx, user.UserID, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to clone item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to clone item")
		return
	}

	w.Header().Set("HX-Redirect", fmt.Sprintf("/items/%s/edit", clone.ID))
	response.SuccessWithToast(w, r, "Item cloned")
}

func (h *ItemHandler) CreateByHand(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := r.ParseForm(); err != nil {
		h.logger.ErrorContext(ctx, "failed to parse form", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	req := createByHandRequest{
		Name:     r.FormValue("name"),
		Category: r.FormValue("category"),
		Brand:    r.FormValue("brand"),
		Color:    r.FormValue("color"),
		Retailer: strings.TrimSpace(r.FormValue("retailer")),
		Quantity: 1,
	}
	if q := formQuantity(r.Form); q != nil {
		req.Quantity = *q
	}
	if req.Category == "" {
		req.Category = "Tops"
	}

	if err := h.validate.Struct(req); err != nil {
		if errs, ok := err.(validator.ValidationErrors); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return
	}

	price, err := parsePrice(r.FormValue("price"), r.FormValue("currency"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Price must be a positive amount like 79.99")
		return
	}

	item, err := h.service.CreateItem(ctx, user.UserID, service.CreateItemInput{
		Name:      req.Name,
		Category:  req.Category,
		Brand:     req.Brand,
		Color:     req.Color,
		Size:      itemSizeFromForm(r),
		Price:     price,
		Retailer:  req.Retailer,
		SourceURL: r.FormValue("source_url"),
		Quantity:  req.Quantity,
	})
	if err != nil {
		if msg, ok := sizeErrorMessage(err); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
			return
		}
		if errors.Is(err, service.ErrInvalidItem) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Name is required")
			return
		}
		h.logger.ErrorContext(ctx, "failed to create item by hand", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to create item")
		return
	}

	w.Header().Set("HX-Redirect", fmt.Sprintf("/items/%s/edit", item.ID.String()))
	if item.CopyCount > 1 {
		response.SuccessWithToast(w, r, fmt.Sprintf("%s ×%d added to wardrobe!", item.Name, item.CopyCount))
		return
	}
	response.SuccessWithToast(w, r, fmt.Sprintf("%s added to wardrobe!", item.Name))
}

func toItemResponse(item service.Item) itemResponse {
	resp := itemResponse{
		ID:               item.ID,
		UserID:           item.UserID,
		Name:             item.Name,
		Description:      item.Description,
		Category:         item.Category,
		Brand:            item.Brand,
		Color:            item.Color,
		Size:             item.Size.Label(),
		ImageURL:         item.ImageURL,
		Retailer:         item.Retailer,
		SourceURL:        item.SourceURL,
		CareInstructions: item.CareInstructions,
	}
	if item.Price != nil {
		resp.Price = item.Price.Decimal()
		resp.Currency = item.Price.Currency
	}
	return resp
}

func parsePrice(price, currency string) (*service.Money, error) {
	return service.ParseMoney(price, currency)
}

func toItemResponses(items []service.Item) []itemResponse {
	result := make([]itemResponse, len(items))
	for i, item := range items {
		result[i] = toItemResponse(item)
	}
	return result
}

var errFutureDate = errors.New("date is in the future")

func parseAcquiredOn(value string, today time.Time) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	day, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return nil, fmt.Errorf("failed to parse acquired date: %w", err)
	}
	// A day's slack covers a browser whose zone is ahead of the saved location's.
	if day.After(today.AddDate(0, 0, 1)) {
		return nil, errFutureDate
	}
	return &day, nil
}

var errInvalidLaundryThreshold = errors.New("invalid laundry threshold")

func parseOptionalLaundryThreshold(value string) (*int, error) {
	if value == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < service.NeverWashThreshold || n > service.MaxLaundryThreshold {
		return nil, errInvalidLaundryThreshold
	}
	return &n, nil
}

func parseOutdoorLayer(mode, checked string) *bool {
	if mode != "override" {
		return nil
	}
	on := checked == "true"
	return &on
}
