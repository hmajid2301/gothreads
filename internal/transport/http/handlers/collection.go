package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

const collectionPickerLimit = 60

type CollectionService interface {
	List(ctx context.Context, season string) ([]service.Collection, error)
	Get(ctx context.Context, id uuid.UUID) (service.CollectionDetail, error)
	Summary(ctx context.Context, id uuid.UUID) (service.Collection, error)
	MemberIDs(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error)
	Create(ctx context.Context, in service.CreateCollectionInput) (service.Collection, error)
	Update(ctx context.Context, in service.UpdateCollectionInput) (service.Collection, error)
	Delete(ctx context.Context, id uuid.UUID) error
	AddItems(ctx context.Context, id uuid.UUID, itemIDs []uuid.UUID) (int, error)
	RemoveItem(ctx context.Context, id, itemID uuid.UUID) error
	ForItem(ctx context.Context, itemID uuid.UUID) ([]service.CollectionMembership, error)
}

type CollectionItemSearcher interface {
	SearchItems(ctx context.Context, filter service.ItemFilter) ([]service.Item, error)
}

type CollectionHandler struct {
	logger      *slog.Logger
	collections CollectionService
	items       CollectionItemSearcher
	validate    *validator.Validate
}

type NewCollectionHandlerInput struct {
	Logger      *slog.Logger
	Collections CollectionService
	Items       CollectionItemSearcher
	Validate    *validator.Validate
}

func NewCollectionHandler(in NewCollectionHandlerInput) *CollectionHandler {
	return &CollectionHandler{logger: in.Logger, collections: in.Collections, items: in.Items, validate: in.Validate}
}

type formInt int

func (n *formInt) UnmarshalJSON(data []byte) error {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch v := raw.(type) {
	case nil:
		*n = 0
	case float64:
		*n = formInt(v)
	case string:
		v = strings.TrimSpace(v)
		if v == "" {
			*n = 0
			return nil
		}
		parsed, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("failed to parse number %q: %w", v, err)
		}
		*n = formInt(parsed)
	default:
		return fmt.Errorf("failed to parse number from %T", raw)
	}
	return nil
}

func (n formInt) ptr() *int {
	if n == 0 {
		return nil
	}
	v := int(n)
	return &v
}

type collectionRequest struct {
	Name         string     `json:"name" validate:"required,max=60"`
	Description  string     `json:"description" validate:"max=500"`
	Season       string     `json:"season" validate:"omitempty,oneof=spring summer autumn winter"`
	Target       formInt    `json:"target" validate:"omitempty,min=1,max=200"`
	ItemIDs      stringList `json:"item_ids" validate:"omitempty,max=500,dive,uuid"`
	FromOutfitID string     `json:"from_outfit_id" validate:"omitempty,uuid,excluded_with=FromTripID"`
	FromTripID   string     `json:"from_trip_id" validate:"omitempty,uuid,excluded_with=FromOutfitID"`
}

type collectionItemsRequest struct {
	ItemIDs stringList `json:"item_ids" validate:"required,min=1,max=500,dive,uuid"`
	From    string     `json:"from" validate:"omitempty,oneof=item"`
}

func (h *CollectionHandler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	season := r.URL.Query().Get("season")
	if !slices.Contains(service.CollectionSeasons, season) {
		season = ""
	}
	collections, err := h.collections.List(ctx, season)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list collections", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.Collections(pages.CollectionsView{Collections: collections, Season: season})).ServeHTTP(w, r)
}

func (h *CollectionHandler) Show(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "id", "Invalid collection ID")
	if !ok {
		return
	}
	detail, err := h.collections.Get(ctx, id)
	if errors.Is(err, service.ErrCollectionNotFound) {
		w.WriteHeader(http.StatusNotFound)
		templ.Handler(pages.NotFound()).ServeHTTP(w, r)
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get collection", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.CollectionDetailPage(detail, clock.Today(ctx))).ServeHTTP(w, r)
}

func (h *CollectionHandler) Create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req collectionRequest
	if !h.decode(w, r, &req, pages.CollectionCreateErrorsID) {
		return
	}
	collection, err := h.collections.Create(ctx, service.CreateCollectionInput{
		UserID: auth.MustGetFromContext(ctx).UserID, Name: req.Name, Description: req.Description, Season: req.Season,
		Target: req.Target.ptr(), ItemIDs: parseIDs(req.ItemIDs), FromOutfitID: optionalID(req.FromOutfitID), FromTripID: optionalID(req.FromTripID),
	})
	if !h.serviceError(w, r, err, pages.CollectionCreateErrorsID, req.Name) {
		return
	}
	if err := flash.Set(w, r, flash.Message{Kind: flash.CollectionCreated, IDs: []uuid.UUID{collection.ID}}); err != nil {
		h.logger.ErrorContext(ctx, "failed to set flash", slog.Any("error", err))
	}
	w.Header().Set("HX-Redirect", fmt.Sprintf("/collections/%s", collection.ID))
}

func (h *CollectionHandler) Update(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "id", "Invalid collection ID")
	if !ok {
		return
	}
	var req collectionRequest
	if !h.decode(w, r, &req, pages.CollectionEditErrorsID) {
		return
	}
	_, err := h.collections.Update(ctx, service.UpdateCollectionInput{
		ID: id, Name: req.Name, Description: req.Description, Season: req.Season, Target: req.Target.ptr(),
	})
	if !h.serviceError(w, r, err, pages.CollectionEditErrorsID, req.Name) {
		return
	}
	detail, err := h.collections.Get(ctx, id)
	if !h.serviceError(w, r, err, pages.CollectionEditErrorsID, "") {
		return
	}
	templ.Handler(templ.Join(
		pages.CollectionHeader(detail),
		components.Toast("Collection saved", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CollectionHandler) Delete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "id", "Invalid collection ID")
	if !ok {
		return
	}
	if !h.serviceError(w, r, h.collections.Delete(ctx, id), "", "") {
		return
	}
	if err := flash.Set(w, r, flash.Message{Kind: flash.CollectionDeleted}); err != nil {
		h.logger.ErrorContext(ctx, "failed to set flash", slog.Any("error", err))
	}
	w.Header().Set("HX-Redirect", "/collections")
}

func (h *CollectionHandler) Picker(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "id", "Invalid collection ID")
	if !ok {
		return
	}
	members, err := h.collections.MemberIDs(ctx, id)
	if !h.serviceError(w, r, err, "", "") {
		return
	}
	found, err := h.items.SearchItems(ctx, service.ItemFilter{Query: strings.TrimSpace(r.URL.Query().Get("q"))})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to search picker items", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load items")
		return
	}
	found = slices.DeleteFunc(found, func(item service.Item) bool { return slices.Contains(members, item.ID) })
	if len(found) > collectionPickerLimit {
		found = found[:collectionPickerLimit]
	}
	templ.Handler(pages.CollectionPickerResults(found)).ServeHTTP(w, r)
}

func (h *CollectionHandler) AddItems(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "id", "Invalid collection ID")
	if !ok {
		return
	}
	var req collectionItemsRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose items to add")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose items to add")
		return
	}
	ids := parseIDs(req.ItemIDs)
	n, err := h.collections.AddItems(ctx, id, ids)
	if !h.serviceError(w, r, err, "", "") {
		return
	}
	toast := fmt.Sprintf("Added %d %s", n, itemNoun(n))
	if req.From == "item" && len(ids) == 1 {
		h.renderChecklist(w, r, ids[0], toast)
		return
	}
	h.renderBody(w, r, id, toast)
}

func (h *CollectionHandler) RemoveItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "id", "Invalid collection ID")
	if !ok {
		return
	}
	itemID, ok := pathID(w, r, "itemID", "Invalid item ID")
	if !ok {
		return
	}
	if !h.serviceError(w, r, h.collections.RemoveItem(ctx, id, itemID), "", "") {
		return
	}
	collection, err := h.collections.Summary(ctx, id)
	if !h.serviceError(w, r, err, "", "") {
		return
	}
	toast := fmt.Sprintf("Removed from %s", collection.Name)
	if r.URL.Query().Get("from") == "item" {
		h.renderChecklist(w, r, itemID, toast)
		return
	}
	h.renderBody(w, r, id, toast)
}

func (h *CollectionHandler) ItemChecklist(w http.ResponseWriter, r *http.Request) {
	itemID, ok := pathID(w, r, "id", "Invalid item ID")
	if !ok {
		return
	}
	h.renderChecklist(w, r, itemID, "")
}

func (h *CollectionHandler) renderChecklist(w http.ResponseWriter, r *http.Request, itemID uuid.UUID, toast string) {
	ctx := r.Context()
	memberships, err := h.collections.ForItem(ctx, itemID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list item collections", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load collections")
		return
	}
	parts := []templ.Component{pages.ItemCollections(itemID, memberships)}
	if toast != "" {
		parts = append(parts, components.Toast(toast, components.ToastSuccess))
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *CollectionHandler) renderBody(w http.ResponseWriter, r *http.Request, id uuid.UUID, toast string) {
	detail, err := h.collections.Get(r.Context(), id)
	if !h.serviceError(w, r, err, "", "") {
		return
	}
	templ.Handler(templ.Join(
		pages.CollectionBody(detail, clock.Today(r.Context())),
		pages.CollectionHeaderOOB(detail),
		components.Toast(toast, components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *CollectionHandler) decode(w http.ResponseWriter, r *http.Request, dst *collectionRequest, errorsID string) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(dst); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid collection request")
		return false
	}
	dst.Name = service.NormalizeCollectionName(dst.Name)
	if err := h.validate.Struct(dst); err != nil {
		var invalid validator.ValidationErrors
		if !errors.As(err, &invalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid collection request")
			return false
		}
		w.Header().Set("HX-Retarget", fmt.Sprintf("#%s", errorsID))
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return false
	}
	return true
}

func (h *CollectionHandler) serviceError(w http.ResponseWriter, r *http.Request, err error, errorsID, name string) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, service.ErrCollectionNameTaken) && errorsID != "":
		w.Header().Set("HX-Retarget", fmt.Sprintf("#%s", errorsID))
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormError(fmt.Sprintf("You already have a collection called %q.", name)), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
	case errors.Is(err, service.ErrCollectionNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Collection not found")
	case errors.Is(err, service.ErrOutfitNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
	case errors.Is(err, service.ErrInvalidCollection):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Check the collection details")
	default:
		h.logger.ErrorContext(r.Context(), "failed to save collection", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Something went wrong with the collection")
	}
	return false
}

func parseIDs(raw []string) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(raw))
	for _, s := range raw {
		if id := uuid.FromStringOrNil(s); id != uuid.Nil {
			ids = append(ids, id)
		}
	}
	return ids
}

func optionalID(raw string) *uuid.UUID {
	id := uuid.FromStringOrNil(raw)
	if id == uuid.Nil {
		return nil
	}
	return &id
}
