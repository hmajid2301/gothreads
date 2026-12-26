package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type OutfitGapsService interface {
	Gaps(ctx context.Context, scope service.GapScope) (service.GapsResult, error)
	EnqueueRanking(ctx context.Context, scope service.GapScope) error
	AddGapToWishlist(ctx context.Context, in service.AddGapInput) (service.AddGapResult, error)
}

type AIAvailability interface {
	IsAvailable(ctx context.Context) bool
}

type OutfitGapsHandler struct {
	logger   *slog.Logger
	gaps     OutfitGapsService
	ai       AIAvailability
	validate *validator.Validate
}

type NewOutfitGapsHandlerInput struct {
	Logger   *slog.Logger
	Gaps     OutfitGapsService
	AI       AIAvailability
	Validate *validator.Validate
}

func NewOutfitGapsHandler(in NewOutfitGapsHandlerInput) *OutfitGapsHandler {
	return &OutfitGapsHandler{logger: in.Logger, gaps: in.Gaps, ai: in.AI, validate: in.Validate}
}

type gapScopeRequest struct {
	CollectionID string `json:"collection_id" validate:"omitempty,uuid"`
}

type gapWishlistRequest struct {
	Key          string `json:"key" validate:"required,gap_key"`
	Swatch       string `json:"swatch" validate:"omitempty,swatch"`
	CollectionID string `json:"collection_id" validate:"omitempty,uuid"`
}

func (h *OutfitGapsHandler) Show(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Vary", "HX-Request")
	req := gapScopeRequest{CollectionID: r.URL.Query().Get("collection_id")}
	if r.Header.Get("HX-Request") != "true" {
		http.Redirect(w, r, lookForURL(req.CollectionID), http.StatusFound)
		return
	}
	if !h.valid(w, r, req, false) {
		return
	}
	h.render(w, r, gapScope(r, req.CollectionID))
}

func (h *OutfitGapsHandler) Rank(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req gapScopeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if !h.valid(w, r, req, true) {
		return
	}
	scope := gapScope(r, req.CollectionID)
	if err := h.gaps.EnqueueRanking(ctx, scope); err != nil {
		if errors.Is(err, service.ErrCollectionNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Collection not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to start gap ranking", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn’t start the AI ranking. Try again.")
		return
	}
	h.render(w, r, scope)
}

func (h *OutfitGapsHandler) AddToWishlist(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req gapWishlistRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if !h.valid(w, r, req, true) {
		return
	}
	scope := gapScope(r, req.CollectionID)
	added, err := h.gaps.AddGapToWishlist(ctx, service.AddGapInput{
		UserID: scope.UserID, Key: req.Key, Swatch: req.Swatch, CollectionID: scope.CollectionID,
	})
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidGap):
			response.ErrorWithToast(w, r, http.StatusBadRequest, "That gap doesn’t exist.")
		case errors.Is(err, service.ErrCollectionNotFound):
			response.ErrorWithToast(w, r, http.StatusNotFound, "Collection not found")
		default:
			h.logger.ErrorContext(ctx, "failed to add gap to wishlist", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn’t add that to your wishlist. Try again.")
		}
		return
	}
	result, err := h.gaps.Gaps(ctx, scope)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload gaps", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Added to your wishlist, but the gaps couldn’t reload.")
		return
	}
	message := "Added to your wishlist"
	if scope.CollectionID != nil {
		message = fmt.Sprintf("Added to your wishlist: %s across your wardrobe", service.PlusOutfits(added.NewOutfits))
	}
	parts := []templ.Component{components.Toast(message, components.ToastSuccess)}
	if row, ok := gapRowFor(result.Gaps, req.Key); ok {
		row.CollectionID = scope.CollectionID
		row.Owned = result.Owned
		parts = append([]templ.Component{pages.GapRow(row)}, parts...)
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *OutfitGapsHandler) valid(w http.ResponseWriter, r *http.Request, req any, retarget bool) bool {
	err := h.validate.Struct(req)
	if err == nil {
		return true
	}
	var invalid validator.ValidationErrors
	if !errors.As(err, &invalid) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return false
	}
	if retarget {
		w.Header().Set("HX-Retarget", fmt.Sprintf("#%s", pages.GapsErrorsID))
		w.Header().Set("HX-Reswap", "innerHTML")
	}
	templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
	return false
}

func (h *OutfitGapsHandler) render(w http.ResponseWriter, r *http.Request, scope service.GapScope) {
	ctx := r.Context()
	result, err := h.gaps.Gaps(ctx, scope)
	if err != nil {
		if errors.Is(err, service.ErrCollectionNotFound) {
			templ.Handler(components.FormError("Collection not found."), templ.WithStatus(http.StatusNotFound)).ServeHTTP(w, r)
			return
		}
		h.logger.ErrorContext(ctx, "failed to load gaps", slog.Any("error", err))
		templ.Handler(components.FormError("Couldn’t work out your gaps right now."), templ.WithStatus(http.StatusInternalServerError)).ServeHTTP(w, r)
		return
	}
	ai := !result.Ranking.Running && h.ai != nil && h.ai.IsAvailable(ctx)
	templ.Handler(pages.GapsSection(pages.GapsSectionInput{Result: result, AI: ai, CollectionID: scope.CollectionID})).ServeHTTP(w, r)
}

func lookForURL(collectionID string) string {
	if id, err := uuid.FromString(collectionID); err == nil {
		return fmt.Sprintf("/wishlist?collection_id=%s#%s", id, pages.LookForID)
	}
	return fmt.Sprintf("/wishlist#%s", pages.LookForID)
}

func gapScope(r *http.Request, collectionID string) service.GapScope {
	scope := service.GapScope{UserID: auth.MustGetFromContext(r.Context()).UserID}
	if id, err := uuid.FromString(collectionID); err == nil {
		scope.CollectionID = &id
	}
	return scope
}

func gapRowFor(gaps []service.Gap, key string) (pages.GapRowInput, bool) {
	slot, level := gapGroupOf(key)
	for i, gap := range gaps {
		if g, l := gapGroupOf(gap.Key); g == slot && l == level {
			return pages.GapRowInput{Gap: gap, Index: i}, true
		}
	}
	return pages.GapRowInput{}, false
}

func gapGroupOf(key string) (string, string) {
	parts := strings.Split(key, ":")
	if len(parts) != 3 {
		return "", ""
	}
	return parts[0], parts[2]
}
