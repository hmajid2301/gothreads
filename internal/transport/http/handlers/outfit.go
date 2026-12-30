package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/outfitformula"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type OutfitService interface {
	CreateOutfit(ctx context.Context, userID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
	ListOutfits(ctx context.Context) ([]service.Outfit, error)
	HasOutfits(ctx context.Context) (bool, error)
	BrowseOutfits(ctx context.Context, filter service.OutfitFilter) (service.OutfitBrowse, error)
	SetFavourite(ctx context.Context, outfitID uuid.UUID, favourite bool) (service.Outfit, error)
	ListTagCounts(ctx context.Context) ([]service.TagCount, error)
	GetOutfit(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
	FindOutfitWithItems(ctx context.Context, input service.FindOutfitWithItemsInput) (service.Outfit, error)
	DeleteOutfit(ctx context.Context, outfitID uuid.UUID) error
	SaveOutfit(ctx context.Context, in service.SaveOutfitInput) (service.Outfit, error)
	RemoveFromSaved(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
	ListWornOutfits(ctx context.Context) ([]service.WornOutfit, error)
	EditOutfit(ctx context.Context, outfitID uuid.UUID, input service.CreateOutfitInput) (service.OutfitEdit, error)
	RestoreOutfitItems(ctx context.Context, in service.RestoreOutfitItemsInput) (service.OutfitWornSync, error)
	ListItemsForBuilder(ctx context.Context) ([]service.Item, error)
	ListBuilderGopherItems(ctx context.Context, ids []uuid.UUID) ([]service.Item, error)
	ColourHarmonies(ctx context.Context) outfitformula.Harmonies
	CreateDraft(ctx context.Context, userID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
	SaveDraft(ctx context.Context, outfitID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
	PublishDraft(ctx context.Context, outfitID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
	DeleteDraft(ctx context.Context, outfitID uuid.UUID) error
	ListDraftOutfits(ctx context.Context, limit int32) ([]service.Outfit, error)
	ListNotWornLately(ctx context.Context, in service.NotWornLatelyInput) ([]service.Outfit, error)
	SuggestForDay(ctx context.Context, day time.Time, precipChance int, limit int) ([]service.OutfitSuggestion, error)
	NextSavedForDay(ctx context.Context, in service.NextSavedForDayInput) (service.Outfit, error)
	WeekTries(ctx context.Context, in service.WeekTriesInput) (map[string]service.OutfitSuggestion, error)

	EnqueueSuggestOutfit(ctx context.Context, userID uuid.UUID, req service.SuggestOutfitRequest) (uuid.UUID, error)
	EnqueueRateOutfit(ctx context.Context, in service.RateOutfitRequest) (uuid.UUID, error)
	OutfitRatingState(ctx context.Context, userID, outfitID uuid.UUID) (service.OutfitRatingState, error)
	SetManualRating(ctx context.Context, in service.SetManualRatingInput) error
	NameOutfit(ctx context.Context, in service.NameOutfitInput) (ai.OutfitName, bool, error)
	CreateOutfitPhoto(ctx context.Context, userID, outfitID uuid.UUID, imageData []byte) (service.OutfitPhoto, error)
	ListOutfitPhotos(ctx context.Context, outfitID uuid.UUID) ([]service.OutfitPhoto, error)
	DeleteOutfitPhoto(ctx context.Context, outfitID, photoID uuid.UUID) error
}

type BuilderWeather interface {
	Today(ctx context.Context) (service.WeatherReport, error)
	Forecast(ctx context.Context) (map[string]service.Weather, error)
}

type OutfitPlanner interface {
	SetEntry(ctx context.Context, in service.CalendarSetEntryInput) (service.OutfitDay, error)
	ListRange(ctx context.Context, from, to time.Time) ([]service.OutfitDay, error)
	ClearEntry(ctx context.Context, ref service.EntryRef) error
}

type OutfitCollections interface {
	List(ctx context.Context, season string) ([]service.Collection, error)
	Summary(ctx context.Context, id uuid.UUID) (service.Collection, error)
	MemberIDs(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error)
	ActiveItemIDs(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error)
}

type OutfitShareReader interface {
	ListShareLinksForOutfit(ctx context.Context, outfitID uuid.UUID) ([]service.ShareLink, error)
}

type OutfitHandler struct {
	logger      *slog.Logger
	service     OutfitService
	collections OutfitCollections
	shares      OutfitShareReader
	sources     BuilderItemSources
	weather     BuilderWeather
	planner     OutfitPlanner
	lastWorn    LastWornLister
	taste       TasteRecorder
	validate    *validator.Validate
}

func NewOutfitHandler(logger *slog.Logger, service OutfitService) *OutfitHandler {
	return &OutfitHandler{
		logger:   logger,
		service:  service,
		validate: validator.New(),
	}
}

func (h *OutfitHandler) WithWeather(weather BuilderWeather) *OutfitHandler {
	h.weather = weather
	return h
}

func (h *OutfitHandler) WithTaste(taste TasteRecorder) *OutfitHandler {
	h.taste = taste
	return h
}

func (h *OutfitHandler) WithPlanner(planner OutfitPlanner) *OutfitHandler {
	h.planner = planner
	return h
}

func (h *OutfitHandler) WithLastWorn(lastWorn LastWornLister) *OutfitHandler {
	h.lastWorn = lastWorn
	return h
}

func (h *OutfitHandler) WithCollections(collections OutfitCollections) *OutfitHandler {
	h.collections = collections
	return h
}

func (h *OutfitHandler) WithShares(shares OutfitShareReader) *OutfitHandler {
	h.shares = shares
	return h
}

func (h *OutfitHandler) ShowOutfits(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	switch r.URL.Query().Get("tab") {
	case "drafts":
		h.showDrafts(w, r)
		return
	case "worn":
		h.showWorn(w, r)
		return
	}

	season := h.currentSeason(ctx)
	query := r.URL.Query()
	q := strings.TrimSpace(query.Get("q"))
	filter := service.OutfitFilter{
		Tags:          outfitTags(query["tag"]),
		Q:             q,
		Favourite:     query.Get("fav") == "1",
		Season:        outfitSeasonParam(query.Get("season")),
		Swatch:        query.Get("swatch"),
		Formality:     query.Get("formality"),
		NotWornLately: query.Get("notworn") == "1",
		NeverWorn:     query.Get("never") == "1",
		HasPhoto:      query.Get("photo") == "1",
		Sort:          parseOutfitSort(query.Get("sort"), q),
		Ratings:       true,
	}
	view := pages.OutfitsView{
		Tab:    "season",
		Season: season,
		Sort:   filter.Sort,
		Today:  clock.Today(ctx),
	}
	if collection, ok := h.collection(ctx, query.Get("collection")); ok {
		filter.Collection = &collection.ID
		view.Collection = &collection
	}
	archived := false
	switch {
	case query.Get("archived") == "1":
		view.Tab = "archived"
		archived = true
	case query.Get("tab") == "all":
		view.Tab = "all"
	case filter.Favourite:
		view.Tab = "fav"
	case view.Collection != nil || filter.Season != "":
		view.Tab = "all"
	default:
		filter.SeasonNow = season
	}
	filter.Archived = &archived

	browse, err := h.service.BrowseOutfits(ctx, filter)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to browse outfits", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	view.Outfits = browse.Outfits
	view.Counts = browse.Counts
	view.Pieces = browse.Pieces
	view.Filter = filter
	if h.collections != nil {
		collections, err := h.collections.List(ctx, "")
		if err != nil {
			h.logger.WarnContext(ctx, "failed to list collections", slog.Any("error", err))
		}
		view.Collections = collections
	}
	if len(view.Outfits) == 0 && !view.Filtered() && view.Tab != "fav" {
		items, err := h.service.ListItemsForBuilder(ctx)
		if err != nil {
			h.logger.WarnContext(ctx, "failed to check for outfit builder items", slog.Any("error", err))
		} else {
			view.NeedsWardrobeItems = len(items) == 0
		}
	}

	templ.Handler(pages.Outfits(view)).ServeHTTP(w, r)
}

func outfitSeasonParam(value string) string {
	if slices.Contains(service.Seasons, value) {
		return value
	}
	return ""
}

func outfitTags(values []string) []string {
	var tags []string
	for _, v := range values {
		tag := strings.ToLower(strings.Join(strings.Fields(v), " "))
		if tag != "" && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}
	return tags
}

func parseOutfitSort(value, q string) service.OutfitSort {
	switch value {
	case "match":
		return service.SortBestMatch
	case "worn":
		return service.SortMostWorn
	case "newest":
		return service.SortNewest
	case "":
		if q != "" {
			return service.SortBestMatch
		}
		return service.SortLongestWorn
	default:
		return service.SortLongestWorn
	}
}

func (h *OutfitHandler) currentSeason(ctx context.Context) string {
	if h.weather == nil {
		return ""
	}
	report, err := h.weather.Today(ctx)
	if err != nil || report.Location == nil {
		return ""
	}
	return service.CurrentSeason(clock.Today(ctx), report.Location.Latitude)
}

func (h *OutfitHandler) ShowOutfitBuilder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	items, err := h.service.ListItemsForBuilder(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items for builder", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	query := r.URL.Query()
	plan := h.builderPlan(ctx, query.Get("date"))
	if plan != nil && query.Get("modal") == "1" {
		plan.Modal = true
		plan.Week = query.Get("view") == "week"
	}
	selected := preselectedItems(items, query.Get("items"))
	input := pages.OutfitBuilderInput{
		Items: items, Suggestions: h.tagSuggestions(ctx), Preselected: selected,
		Reuse: h.builderReuse(ctx, service.FindOutfitWithItemsInput{ItemIDs: itemIDs(selected)}),
		Plan:  plan, Collection: h.builderCollection(ctx, query.Get("collection")),
		OutdoorOpen: h.builderOutdoorOpen(ctx, plan),
	}
	view := pages.OutfitBuilder(input)
	if plan != nil && plan.Modal {
		view = pages.OutfitBuilderModal(input)
	}
	templ.Handler(view).ServeHTTP(w, r)
}

func (h *OutfitHandler) builderOutdoorOpen(ctx context.Context, plan *pages.BuilderPlan) bool {
	if plan != nil {
		return plan.Weather != nil && plan.Weather.NeedsOutdoorLayer()
	}
	if h.weather == nil {
		return false
	}
	report, err := h.weather.Today(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to get weather for builder outdoor slots", slog.Any("error", err))
		return false
	}
	return report.Weather != nil && report.Weather.NeedsOutdoorLayer()
}

func (h *OutfitHandler) collection(ctx context.Context, raw string) (service.Collection, bool) {
	id := uuid.FromStringOrNil(raw)
	if h.collections == nil || id == uuid.Nil {
		return service.Collection{}, false
	}
	collection, err := h.collections.Summary(ctx, id)
	if err != nil {
		if !errors.Is(err, service.ErrCollectionNotFound) {
			h.logger.ErrorContext(ctx, "failed to get collection", slog.Any("error", err))
		}
		return service.Collection{}, false
	}
	return collection, true
}

func (h *OutfitHandler) builderCollection(ctx context.Context, raw string) *pages.BuilderCollection {
	collection, ok := h.collection(ctx, raw)
	if !ok {
		return nil
	}
	ids, err := h.collections.MemberIDs(ctx, collection.ID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list collection members", slog.Any("error", err))
		return nil
	}
	members := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		members[id] = true
	}
	return &pages.BuilderCollection{ID: collection.ID, Name: collection.Name, Members: members}
}

func preselectedItems(items []service.Item, raw string) []service.Item {
	wanted := map[uuid.UUID]bool{}
	for _, part := range strings.Split(raw, ",") {
		if id, err := uuid.FromString(strings.TrimSpace(part)); err == nil {
			wanted[id] = true
		}
	}
	var out []service.Item
	for _, item := range items {
		if wanted[item.ID] {
			out = append(out, item)
		}
	}
	return out
}

func (h *OutfitHandler) ShowEditOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	outfitID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}

	outfit, err := h.service.GetOutfit(ctx, outfitID)
	if err != nil {
		if errors.Is(err, service.ErrOutfitNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to get outfit for edit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get outfit")
		return
	}

	items, err := h.service.ListItemsForBuilder(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items for builder", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load wardrobe")
		return
	}

	in := pages.OutfitBuilderInput{
		Items: items, Outfit: &outfit, Draft: outfit.IsDraft, Suggestions: h.tagSuggestions(ctx),
	}
	lookup := service.FindOutfitWithItemsInput{ItemIDs: itemIDs(outfit.Items)}
	if outfit.IsDraft {
		in.Plan = h.builderPlan(ctx, r.URL.Query().Get("date"))
	} else {
		lookup.ExcludeID = outfitID
	}
	in.Reuse = h.builderReuse(ctx, lookup)
	in.OutdoorOpen = h.builderOutdoorOpen(ctx, in.Plan)
	templ.Handler(pages.OutfitBuilder(in)).ServeHTTP(w, r)
}

type createOutfitRequest struct {
	Name        string   `json:"name" validate:"max=255"`
	Description string   `json:"description" validate:"max=1000"`
	Tags        []string `json:"tags" validate:"max=8,dive,max=24"`
	Seasons     []string `json:"seasons" validate:"max=4,dive,oneof=spring summer autumn winter"`
	ItemIDs     []string `json:"item_ids" validate:"required,min=1,dive,required,uuid"`
}

func (h *OutfitHandler) decodeOutfitRequest(w http.ResponseWriter, r *http.Request) (service.CreateOutfitInput, bool) {
	ctx := r.Context()

	if err := r.ParseForm(); err != nil {
		h.logger.ErrorContext(ctx, "failed to parse outfit form", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return service.CreateOutfitInput{}, false
	}

	req := createOutfitRequest{
		Name:        strings.TrimSpace(r.PostFormValue("name")),
		Description: r.PostFormValue("description"),
		Tags:        formTags(r.PostForm["tags"]),
		Seasons:     r.PostForm["seasons"],
		ItemIDs:     nonEmpty(r.PostForm["item_ids"]),
	}
	if err := h.validate.Struct(req); err != nil {
		var validationErrs validator.ValidationErrors
		if errors.As(err, &validationErrs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(validationErrs))
			return service.CreateOutfitInput{}, false
		}
		h.logger.ErrorContext(ctx, "failed to validate outfit request", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return service.CreateOutfitInput{}, false
	}

	itemIDs := make([]uuid.UUID, 0, len(req.ItemIDs))
	for _, idStr := range req.ItemIDs {
		itemIDs = append(itemIDs, uuid.FromStringOrNil(idStr))
	}

	return service.CreateOutfitInput{Name: req.Name, Description: req.Description, Tags: req.Tags, Seasons: req.Seasons, ItemIDs: itemIDs}, true
}

func (h *OutfitHandler) CreateOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	input, ok := h.decodeOutfitRequest(w, r)
	if !ok {
		return
	}

	input.AllowDuplicate = r.PostFormValue("allow_duplicate") == "true"
	outfit, err := h.service.CreateOutfit(ctx, user.UserID, input)
	if err != nil {
		if errors.Is(err, service.ErrInvalidOutfit) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit data")
			return
		}
		h.logger.ErrorContext(ctx, "failed to create outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to create outfit")
		return
	}

	h.finishCreate(w, r, outfit)
}

func (h *OutfitHandler) UpdateOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	outfitID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}

	input, ok := h.decodeOutfitRequest(w, r)
	if !ok {
		return
	}

	edit, err := h.service.EditOutfit(ctx, outfitID, input)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidOutfit):
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit data")
		case errors.Is(err, service.ErrOutfitNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
		default:
			h.logger.ErrorContext(ctx, "failed to update outfit", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update outfit")
		}
		return
	}

	outfit := edit.Outfit
	redirect := fmt.Sprintf("/outfits/%s", outfit.ID.String())
	if returnTo, ok := safeReturnTo(r.PostFormValue("return_to")); ok {
		redirect = returnTo
	}
	h.flashWornDays(w, r, edit)
	w.Header().Set("HX-Redirect", redirect)
	response.SuccessWithToast(w, r, fmt.Sprintf("%s outfit updated!", outfit.Name))
}

func (h *OutfitHandler) GetOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	outfitIDStr := r.PathValue("id")
	outfitID, err := uuid.FromString(outfitIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}

	outfit, err := h.service.GetOutfit(ctx, outfitID)
	if err != nil {
		if errors.Is(err, service.ErrOutfitNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to get outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to get outfit")
		return
	}

	h.attachAIRating(ctx, &outfit)

	var shareRows []pages.ShareLinkView
	if !outfit.IsDraft && h.shares != nil {
		links, err := h.shares.ListShareLinksForOutfit(ctx, outfit.ID)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list share links for outfit", slog.Any("error", err))
		} else {
			for _, link := range links {
				shareRows = append(shareRows, pages.ShareLinkView{Link: link, URL: shareURL(r, link.Token)})
			}
		}
	}

	today := clock.Today(ctx)
	w.Header().Set("Content-Type", "text/html")
	templ.Handler(pages.OutfitDetail(pages.OutfitDetailInput{
		Outfit: outfit, Today: today, ShareRows: shareRows, Weather: h.outfitWeather(ctx, outfit.Items), Entries: h.outfitEntries(ctx, outfit.ID, today),
	})).ServeHTTP(w, r)
}

func (h *OutfitHandler) outfitWeather(ctx context.Context, items []service.Item) *service.Weather {
	if h.weather == nil || !pages.OutfitNeedsWeather(items) {
		return nil
	}
	report, err := h.weather.Today(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to get weather for outfit nudge", slog.Any("error", err))
		return nil
	}
	return report.Weather
}

func (h *OutfitHandler) attachAIRating(ctx context.Context, outfit *service.Outfit) {
	state, err := h.service.OutfitRatingState(ctx, auth.MustGetFromContext(ctx).UserID, outfit.ID)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to get outfit rating", slog.Any("error", err))
		return
	}
	if state.Rating == nil {
		return
	}
	outfit.AIRatingScore = &state.Rating.Score
	outfit.AIRatingFeedback = state.Rating.Feedback
}

// SetFavourite stars (PUT) or unstars (DELETE) an outfit and returns the updated button.
func (h *OutfitHandler) SetFavourite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	outfitID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}
	outfit, err := h.service.SetFavourite(ctx, outfitID, r.Method == http.MethodPut)
	if err != nil {
		if errors.Is(err, service.ErrOutfitNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to set outfit favourite", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update outfit")
		return
	}
	templ.Handler(components.FavouriteAction("outfit-favourite", fmt.Sprintf("/outfits/%s/favourite", outfit.ID.String()), outfit.Favourite)).ServeHTTP(w, r)
}

func (h *OutfitHandler) DeleteOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	outfitIDStr := r.PathValue("id")
	outfitID, err := uuid.FromString(outfitIDStr)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}

	err = h.service.DeleteOutfit(ctx, outfitID)
	if err != nil {
		if errors.Is(err, service.ErrOutfitNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
			return
		}
		if errors.Is(err, service.ErrOutfitWorn) {
			response.ErrorWithToast(w, r, http.StatusConflict, "You've worn this outfit, so remove it from saved instead")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to delete outfit")
		return
	}

	w.Header().Set("HX-Redirect", "/outfits")
	response.SuccessWithToast(w, r, "Outfit deleted")
}

func (h *OutfitHandler) UploadPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	outfitID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}

	imageData, ok := readImageUpload(h.logger, w, r)
	if !ok {
		return
	}

	if _, err := h.service.CreateOutfitPhoto(ctx, user.UserID, outfitID, imageData); err != nil {
		if errors.Is(err, service.ErrOutfitNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to upload outfit photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to upload photo")
		return
	}

	h.renderOutfitPhotos(ctx, w, r, outfitID, "Photo uploaded")
}

func (h *OutfitHandler) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	outfitID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}
	photoID, err := uuid.FromString(r.PathValue("photoID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid photo ID")
		return
	}

	if err := h.service.DeleteOutfitPhoto(ctx, outfitID, photoID); err != nil {
		if errors.Is(err, service.ErrOutfitNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete outfit photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to delete photo")
		return
	}

	h.renderOutfitPhotos(ctx, w, r, outfitID, "Photo removed")
}

func (h *OutfitHandler) renderOutfitPhotos(ctx context.Context, w http.ResponseWriter, r *http.Request, outfitID uuid.UUID, toast string) {
	outfit, err := h.service.GetOutfit(ctx, outfitID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload outfit photos", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to reload outfit")
		return
	}
	templ.Handler(templ.Join(pages.OutfitPhotos(outfit), components.Toast(toast, components.ToastSuccess))).ServeHTTP(w, r)
}

const maxKeepItems = 50

func (h *OutfitHandler) SuggestOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := r.ParseForm(); err != nil {
		h.logger.ErrorContext(ctx, "failed to parse form", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	category := r.Form.Get("category")
	if category != "" && category != ai.OutdoorCategory && category != ai.OutdoorAccessoriesCategory && !slices.Contains(service.ItemCategories, category) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Unknown category")
		return
	}

	form := struct {
		Brief string `json:"brief" validate:"max=300"`
	}{Brief: strings.TrimSpace(r.PostForm.Get("brief"))}
	if err := h.validate.Struct(form); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			w.Header().Set("HX-Retarget", "#outfit-suggestion-errors")
			w.Header().Set("HX-Reswap", "innerHTML")
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		} else {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		}
		return
	}

	req := service.SuggestOutfitRequest{Tags: formTags(r.Form["tags"]), Category: category, Brief: form.Brief}
	if raw := r.Form.Get("collection_id"); raw != "" {
		ids, ok := h.collectionSuggestItems(w, r, raw)
		if !ok {
			return
		}
		req.OnlyItemIDs = ids
	}
	h.planSuggestion(ctx, r.Form.Get(plannedOnField), &req)
	if keep := nonEmpty(r.Form["keep_item_ids"]); len(keep) > 0 {
		if len(keep) > maxKeepItems {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Too many items picked")
			return
		}
		ids, ok := h.parseItemIDs(keep)
		if !ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		req.KeepItemIDs = ids
	}

	jobID, err := h.service.EnqueueSuggestOutfit(ctx, user.UserID, req)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to enqueue suggest outfit")
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to start AI suggestion")
		return
	}

	suggestionStarted(w, r, jobID)
}

func (h *OutfitHandler) collectionSuggestItems(w http.ResponseWriter, r *http.Request, raw string) ([]uuid.UUID, bool) {
	id := uuid.FromStringOrNil(raw)
	if id == uuid.Nil || h.collections == nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid collection")
		return nil, false
	}
	ids, err := h.collections.ActiveItemIDs(r.Context(), id)
	switch {
	case errors.Is(err, service.ErrEmptyCollection):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "This collection has no wearable items")
		return nil, false
	case errors.Is(err, service.ErrCollectionNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Collection not found")
		return nil, false
	case err != nil:
		h.logger.ErrorContext(r.Context(), "failed to list collection items", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to start AI suggestion")
		return nil, false
	}
	return ids, true
}

func (h *OutfitHandler) NameOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if err := r.ParseForm(); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	itemIDs, ok := h.parseItemIDs(r.PostForm["item_ids"])
	if !ok {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick some items first")
		return
	}

	request := struct {
		OutfitID string `json:"outfit_id" validate:"omitempty,uuid"`
	}{OutfitID: r.PostForm.Get("outfit_id")}
	if err := h.validate.Struct(request); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		} else {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		}
		return
	}
	name, byAI, err := h.service.NameOutfit(ctx, service.NameOutfitInput{ItemIDs: itemIDs, OutfitID: uuid.FromStringOrNil(request.OutfitID), Current: r.PostForm.Get("name")})
	if err != nil {
		switch {
		case errors.Is(err, service.ErrOutfitNotFound), errors.Is(err, service.ErrItemNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit or selected item not found")
		case errors.Is(err, service.ErrNoItemsSelected):
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick some items first")
		default:
			h.logger.ErrorContext(ctx, "failed to name outfit", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to name outfit")
		}
		return
	}

	parts := []templ.Component{pages.OutfitNameInput(name.Name, true)}
	if strings.TrimSpace(r.PostForm.Get("description")) == "" && name.Description != "" {
		parts = append(parts, pages.OutfitDescriptionInput(name.Description, true))
	}
	if !byAI {
		parts = append(parts, components.Toast("Used a simple name, AI isn't available right now", components.ToastWarning))
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *OutfitHandler) parseItemIDs(values []string) ([]uuid.UUID, bool) {
	req := rateOutfitRequest{ItemIDs: nonEmpty(values)}
	if err := h.validate.Struct(req); err != nil {
		return nil, false
	}
	ids := make([]uuid.UUID, len(req.ItemIDs))
	for i, v := range req.ItemIDs {
		ids[i] = uuid.FromStringOrNil(v)
	}
	return ids, true
}

type rateOutfitRequest struct {
	ItemIDs []string `json:"item_ids" validate:"required,min=1,dive,required,uuid"`
}

func (h *OutfitHandler) tagSuggestions(ctx context.Context) []string {
	suggestions := slices.Clone(service.SuggestedTags)
	counts, err := h.service.ListTagCounts(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list tag counts", slog.Any("error", err))
		return suggestions
	}
	for _, c := range counts {
		if !slices.Contains(suggestions, c.Tag) {
			suggestions = append(suggestions, c.Tag)
		}
	}
	return suggestions
}

func formTags(values []string) []string {
	tags := nonEmpty(values)
	if len(tags) == 0 {
		return nil
	}
	return tags
}

func nonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (h *OutfitHandler) RateOutfit(w http.ResponseWriter, r *http.Request) {
	if aiActionOff(w, r) {
		return
	}
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := r.ParseForm(); err != nil {
		h.logger.ErrorContext(ctx, "failed to parse rate outfit form", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	req := rateOutfitRequest{ItemIDs: nonEmpty(r.PostForm["item_ids"])}

	if err := h.validate.Struct(req); err != nil {
		var validationErrs validator.ValidationErrors
		if errors.As(err, &validationErrs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(validationErrs))
			return
		}

		h.logger.ErrorContext(ctx, "failed to validate rate outfit request", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	itemIDs := make([]uuid.UUID, 0, len(req.ItemIDs))
	for _, idStr := range req.ItemIDs {
		id, err := uuid.FromString(idStr)
		if err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		itemIDs = append(itemIDs, id)
	}

	outfitID := uuid.FromStringOrNil(r.PathValue("id"))
	if outfitID == uuid.Nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}
	if _, err := h.service.EnqueueRateOutfit(ctx, service.RateOutfitRequest{UserID: user.UserID, OutfitID: outfitID, ItemIDs: itemIDs}); err != nil {
		h.ratingError(w, r, err)
		return
	}

	w.Header().Set("HX-Trigger", "outfit-rating-started")
	h.ShowRating(w, r)
}

func (h *OutfitHandler) ShowRating(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)
	outfitID := uuid.FromStringOrNil(r.PathValue("id"))
	if outfitID == uuid.Nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}
	state, err := h.service.OutfitRatingState(ctx, user.UserID, outfitID)
	if err != nil {
		h.ratingError(w, r, err)
		return
	}
	in := pages.OutfitRatingPanelInput{OutfitID: outfitID, Builder: r.URL.Query().Get("builder") == "1", Fresh: r.URL.Query().Get("fresh") == "1", State: state}
	if !in.Builder {
		outfit, err := h.service.GetOutfit(ctx, outfitID)
		if err != nil {
			h.ratingError(w, r, err)
			return
		}
		for _, item := range outfit.Items {
			in.ItemIDs = append(in.ItemIDs, item.ID)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	view := pages.OutfitRatingPanel(in)
	if in.Fresh && state.Attempt != nil && state.Attempt.Status == service.JobStatusFailed {
		response.ErrorFragmentWithToast(w, r, response.ErrorFragment{Status: http.StatusOK, Message: state.Attempt.ErrorMessage, View: view})
		return
	}
	templ.Handler(view).ServeHTTP(w, r)
}

type manualRatingRequest struct {
	Score *int `json:"score" validate:"required,min=0,max=10"`
}

func (h *OutfitHandler) SetManualRating(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	outfitID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit ID")
		return
	}

	in := service.SetManualRatingInput{OutfitID: outfitID}
	if r.Method == http.MethodPut {
		var req manualRatingRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick a whole score from 0 to 10")
			return
		}
		if err := h.validate.Struct(req); err != nil {
			var invalid validator.ValidationErrors
			if !errors.As(err, &invalid) {
				response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
				return
			}
			w.Header().Set("HX-Retarget", "#manual-rating-errors")
			w.Header().Set("HX-Reswap", "innerHTML")
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
			return
		}
		in.Score = req.Score
	}

	if err := h.service.SetManualRating(ctx, in); err != nil {
		switch {
		case errors.Is(err, service.ErrOutfitNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
		case errors.Is(err, service.ErrInvalidOutfitRating):
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick a whole score from 0 to 10")
		default:
			h.logger.ErrorContext(ctx, "failed to set manual outfit rating", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save your rating")
		}
		return
	}
	if in.Score != nil {
		recordTaste(ctx, h.taste, service.TasteSignal{
			Kind: service.TasteRating, OutfitID: outfitID, Weight: *in.Score - 5, Context: tasteContext(time.Time{}, tasteSourceManual),
		})
	}
	templ.Handler(pages.ManualOutfitRating(outfitID, in.Score)).ServeHTTP(w, r)
}

func (h *OutfitHandler) ratingError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, service.ErrOutfitNotFound) || errors.Is(err, service.ErrItemNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit or selected item not found")
		return
	}
	h.logger.ErrorContext(r.Context(), "failed to load or start outfit rating", slog.Any("error", err))
	response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn’t load the AI rating. Try again.")
}
