package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"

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

type gapWishlistRequest struct {
	Key    string `json:"key" validate:"required,gap_key"`
	Swatch string `json:"swatch" validate:"omitempty,swatch"`
}

func (h *OutfitGapsHandler) Show(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, wholeWardrobe(r))
}

func (h *OutfitGapsHandler) Rank(w http.ResponseWriter, r *http.Request) {
	scope := wholeWardrobe(r)
	if err := h.gaps.EnqueueRanking(r.Context(), scope); err != nil {
		h.logger.ErrorContext(r.Context(), "failed to start gap ranking", slog.Any("error", err))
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
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if !errors.As(err, &invalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		w.Header().Set("HX-Retarget", fmt.Sprintf("#%s", pages.GapsErrorsID))
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return
	}
	scope := wholeWardrobe(r)
	if _, err := h.gaps.AddGapToWishlist(ctx, service.AddGapInput{UserID: scope.UserID, Key: req.Key, Swatch: req.Swatch}); err != nil {
		if errors.Is(err, service.ErrInvalidGap) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "That gap doesn’t exist.")
			return
		}
		h.logger.ErrorContext(ctx, "failed to add gap to wishlist", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn’t add that to your wishlist. Try again.")
		return
	}
	result, err := h.gaps.Gaps(ctx, scope)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload gaps", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Added to your wishlist, but the gaps couldn’t reload.")
		return
	}
	parts := []templ.Component{components.Toast("Added to your wishlist", components.ToastSuccess)}
	if row, ok := gapRowFor(result.Gaps, req.Key); ok {
		parts = append([]templ.Component{pages.GapRow(row)}, parts...)
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *OutfitGapsHandler) render(w http.ResponseWriter, r *http.Request, scope service.GapScope) {
	ctx := r.Context()
	result, err := h.gaps.Gaps(ctx, scope)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load gaps", slog.Any("error", err))
		templ.Handler(components.FormError("Couldn’t work out your gaps right now."), templ.WithStatus(http.StatusInternalServerError)).ServeHTTP(w, r)
		return
	}
	ai := !result.Ranking.Running && h.ai != nil && h.ai.IsAvailable(ctx)
	templ.Handler(pages.GapsSection(pages.GapsSectionInput{Result: result, AI: ai})).ServeHTTP(w, r)
}

func wholeWardrobe(r *http.Request) service.GapScope {
	return service.GapScope{UserID: auth.MustGetFromContext(r.Context()).UserID}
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
