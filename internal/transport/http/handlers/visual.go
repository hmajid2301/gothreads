package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/service/visual"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
)

const maxPhotoSearchSize = 10 << 20

type VisualSearcher interface {
	Similar(ctx context.Context, itemID uuid.UUID) ([]visual.Hit, error)
	Duplicates(ctx context.Context, itemID uuid.UUID) (visual.DuplicateState, error)
	SearchText(ctx context.Context, in visual.SearchTextInput) ([]visual.Hit, error)
	SearchPhoto(ctx context.Context, image []byte) ([]visual.HitGroup, error)
	DismissDuplicate(ctx context.Context, in visual.DismissInput) error
}

type VisualItems interface {
	GetItem(ctx context.Context, itemID uuid.UUID) (service.Item, error)
	ListCopies(ctx context.Context, groupID *uuid.UUID) ([]service.Item, error)
	MarkAsCopy(ctx context.Context, in service.MarkAsCopyInput) (service.Item, error)
	SearchItems(ctx context.Context, filter service.ItemFilter) ([]service.Item, error)
}

type VisualHandler struct {
	logger   *slog.Logger
	visual   VisualSearcher
	items    VisualItems
	validate *validator.Validate
}

type NewVisualHandlerInput struct {
	Logger *slog.Logger
	// Visual is nil when no embedding server is configured.
	Visual   VisualSearcher
	Items    VisualItems
	Validate *validator.Validate
}

func NewVisualHandler(in NewVisualHandlerInput) *VisualHandler {
	return &VisualHandler{logger: in.Logger, visual: in.Visual, items: in.Items, validate: in.Validate}
}

type duplicatesQuery struct {
	N int `json:"n" validate:"min=0,max=15"`
}

type markCopyRequest struct {
	OfItemID string `json:"of_item_id" validate:"required,uuid"`
}

type dismissDuplicateRequest struct {
	OtherItemID string `json:"other_item_id" validate:"required,uuid"`
}

type looksLikeQuery struct {
	Q      string `json:"q" validate:"min=3,max=200"`
	Offset int    `json:"offset" validate:"min=0,max=100"`
}

func (h *VisualHandler) Middleware(next http.Handler) http.Handler {
	if h.visual == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(components.WithVisualSearch(r.Context())))
	})
}

func (h *VisualHandler) Similar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	item, ok := h.lazyItem(w, r)
	if !ok || item.IsDraft || item.Archived {
		return
	}
	hits, err := h.visual.Similar(ctx, item.ID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to find similar items", slog.String("item_id", item.ID.String()), slog.Any("error", err))
		return
	}
	if len(hits) == 0 {
		return
	}
	templ.Handler(components.LooksSimilar(hits, clock.Today(ctx))).ServeHTTP(w, r)
}

func (h *VisualHandler) Duplicates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	n, err := strconv.Atoi(cmp.Or(r.URL.Query().Get("n"), "0"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid poll count")
		return
	}
	query := duplicatesQuery{N: n}
	if err := h.validate.Struct(query); err != nil {
		h.renderValidation(w, r, err)
		return
	}
	item, ok := h.lazyItem(w, r)
	if !ok || item.Archived || !service.DuplicateCheckOpen(item, clock.Now(ctx)) {
		return
	}
	state, err := h.visual.Duplicates(ctx, item.ID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to check duplicates", slog.String("item_id", item.ID.String()), slog.Any("error", err))
		return
	}
	switch {
	case state.Pending && query.N < components.MaxDuplicatePolls:
		templ.Handler(components.DuplicateWatch(item.ID.String(), query.N+1)).ServeHTTP(w, r)
	case len(state.Hits) > 0:
		templ.Handler(components.DuplicateBanner(components.DuplicateBannerInput{ItemID: item.ID.String(), Own: h.ownCopies(r, item), Hits: state.Hits})).ServeHTTP(w, r)
	}
}

func (h *VisualHandler) DismissDuplicate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if h.visual == nil {
		http.NotFound(w, r)
		return
	}
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	var req dismissDuplicateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "That look-alike isn't in your wardrobe")
		return
	}
	err = h.visual.DismissDuplicate(ctx, visual.DismissInput{ItemID: itemID, OtherItemID: uuid.FromStringOrNil(req.OtherItemID)})
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
		return
	case errors.Is(err, service.ErrInvalidItem):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "An item can't be a duplicate of itself")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to dismiss duplicate", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save that")
		return
	}
	state, err := h.visual.Duplicates(ctx, itemID)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to recheck duplicates", slog.String("item_id", itemID.String()), slog.Any("error", err))
	}
	if err != nil || len(state.Hits) == 0 {
		templ.Handler(templ.Join(components.DuplicatesCleared(), components.Toast("Got it, won't suggest that again", components.ToastSuccess))).ServeHTTP(w, r)
		return
	}
	own := 1
	if item, err := h.items.GetItem(ctx, itemID); err == nil {
		own = h.ownCopies(r, item)
	}
	templ.Handler(components.DuplicateBanner(components.DuplicateBannerInput{ItemID: itemID.String(), Own: own, Hits: state.Hits})).ServeHTTP(w, r)
}

func (h *VisualHandler) ownCopies(r *http.Request, item service.Item) int {
	if item.GroupID == nil {
		return 1
	}
	copies, err := h.items.ListCopies(r.Context(), item.GroupID)
	if err != nil {
		h.logger.WarnContext(r.Context(), "failed to count own copies", slog.String("item_id", item.ID.String()), slog.Any("error", err))
		return 1
	}
	active := 0
	for _, c := range copies {
		if !c.Archived {
			active++
		}
	}
	return max(active, 1)
}

func (h *VisualHandler) MarkCopy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if h.visual == nil {
		http.NotFound(w, r)
		return
	}
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	var req markCopyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "That look-alike isn't in your wardrobe")
		return
	}
	match, err := h.items.MarkAsCopy(ctx, service.MarkAsCopyInput{ItemID: itemID, OfItemID: uuid.FromStringOrNil(req.OfItemID)})
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
		return
	case errors.Is(err, service.ErrMixedCategories):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Copies have to be in one category")
		return
	case errors.Is(err, service.ErrTooManyCopies):
		response.ErrorWithToast(w, r, http.StatusBadRequest, fmt.Sprintf("You can own at most %d of the same item", service.MaxCopies))
		return
	case errors.Is(err, service.ErrInvalidItem):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "An item can't be a copy of itself")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to mark item as copy", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to mark as copy")
		return
	}
	templ.Handler(templ.Join(components.DuplicateMarked(match), components.Toast(fmt.Sprintf("Now ×%d", match.CopyCount), components.ToastSuccess))).ServeHTTP(w, r)
}

func (h *VisualHandler) SearchPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if h.visual == nil {
		http.NotFound(w, r)
		return
	}
	image, message := readSearchPhoto(r)
	if message != "" {
		templ.Handler(components.FormError(message), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return
	}
	groups, err := h.visual.SearchPhoto(ctx, image)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to search by photo", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadGateway, "Photo search is unavailable right now")
		return
	}
	templ.Handler(components.PhotoSearchResults(groups)).ServeHTTP(w, r)
}

func (h *VisualHandler) LooksLike(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if h.visual == nil {
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	query := looksLikeQuery{Q: strings.TrimSpace(r.URL.Query().Get("q")), Offset: offset}
	if err := h.validate.Struct(query); err != nil {
		return
	}
	keyword, err := h.items.SearchItems(ctx, service.ItemFilter{Query: query.Q})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to search items for looks like", slog.Any("error", err))
		return
	}
	exclude := make(map[uuid.UUID]bool, len(keyword))
	for _, item := range keyword {
		exclude[item.ID] = true
	}
	hits, err := h.visual.SearchText(ctx, visual.SearchTextInput{Query: query.Q, Exclude: exclude})
	if err != nil {
		h.logger.WarnContext(ctx, "failed to search looks like", slog.Any("error", err))
		return
	}
	if len(hits) == 0 {
		return
	}
	templ.Handler(components.LooksLikeGroup(hits, query.Offset)).ServeHTTP(w, r)
}

// lazyItem loads the path item for a lazy fragment; it writes nothing on failure, so the placeholder just disappears.
func (h *VisualHandler) lazyItem(w http.ResponseWriter, r *http.Request) (service.Item, bool) {
	if h.visual == nil {
		return service.Item{}, false
	}
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return service.Item{}, false
	}
	item, err := h.items.GetItem(r.Context(), itemID)
	if err != nil {
		if !errors.Is(err, service.ErrItemNotFound) {
			h.logger.ErrorContext(r.Context(), "failed to load item for visual search", slog.Any("error", err))
		}
		return service.Item{}, false
	}
	return item, true
}

func (h *VisualHandler) renderValidation(w http.ResponseWriter, r *http.Request, err error) {
	var invalid validator.ValidationErrors
	if !errors.As(err, &invalid) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
}

func readSearchPhoto(r *http.Request) ([]byte, string) {
	r.Body = http.MaxBytesReader(nil, r.Body, maxPhotoSearchSize+1<<20)
	if err := parseMultipartForm(r); err != nil {
		return nil, "Photo must be under 10 MB."
	}
	file, _, err := r.FormFile("photo")
	if err != nil {
		return nil, "Choose a photo to search with."
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxPhotoSearchSize+1))
	if err != nil || len(data) == 0 {
		return nil, "Choose a photo to search with."
	}
	if len(data) > maxPhotoSearchSize {
		return nil, "Photo must be under 10 MB."
	}
	data, err = normalizeImage(data)
	if err != nil {
		return nil, unsupportedImageMessage
	}
	if err := validateImageDimensions(data); err != nil {
		return nil, "Photo is too large."
	}
	return data, ""
}
