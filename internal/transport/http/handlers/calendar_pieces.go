package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/transport/http/auth"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

const (
	nightOccasion    = "sleep"
	pieceSearchLimit = 8
)

type addPiecesRequest struct {
	ItemIDs []string `json:"item_ids" validate:"required,min=1,max=30,dive,uuid"`
	Today   string   `json:"today"`
}

// Loose pieces land on the day as its night outfit, tagged sleep so cold and rain warnings skip them.
func (h *CalendarHandler) AddPieces(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	day, ok := h.parseDay(w, r)
	if !ok {
		return
	}
	var req addPiecesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if !errors.As(err, &invalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
			return
		}
		w.Header().Set("HX-Retarget", "#night-errors")
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return
	}
	ids := make([]uuid.UUID, len(req.ItemIDs))
	for i, raw := range req.ItemIDs {
		ids[i] = uuid.FromStringOrNil(raw)
	}
	sleep, err := h.occasions.Ensure(ctx, nightOccasion)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to ensure the sleep occasion", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to add those pieces")
		return
	}
	cutoff := h.cutoff(ctx, req.Today)
	_, err = h.calendar.AddPieces(ctx, service.AddPiecesInput{
		Owner: auth.GetFromContext(ctx).UserID, Day: day, Today: cutoff, ItemIDs: ids, Occasions: []service.Occasion{sleep},
	})
	switch {
	case errors.Is(err, service.ErrOutfitNotFound), errors.Is(err, service.ErrInvalidOutfit):
		response.ErrorWithToast(w, r, http.StatusNotFound, "That piece is gone")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to add pieces to the day", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to add those pieces")
		return
	}
	h.renderEntryChange(w, r, entryChange{day: day, cutoff: cutoff, toast: "Added for the night"})
}

func (h *CalendarHandler) SearchPieces(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	day, ok := h.parseDay(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	var night *service.OutfitDay
	if raw := q.Get("entry"); raw != "" {
		entry, err := h.calendar.GetEntry(ctx, service.EntryRef{Day: day, ID: uuid.FromStringOrNil(raw)})
		if err != nil {
			h.entryError(w, r, err)
			return
		}
		night = entry
	}
	items, err := h.items.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items for the night search", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load your wardrobe")
		return
	}
	in := pages.NightPiecesInput{Day: day, Night: night, Week: isWeekView(r), Items: matchPieces(items, matchPiecesInput{Query: q.Get("q"), Night: night})}
	templ.Handler(pages.NightPieceResults(in)).ServeHTTP(w, r)
}

type matchPiecesInput struct {
	Query string
	Night *service.OutfitDay
}

// Clean pieces come first so the search doesn't suggest what's in the wash.
func matchPieces(items []service.Item, in matchPiecesInput) []service.Item {
	query := strings.ToLower(strings.TrimSpace(in.Query))
	var out []service.Item
	for _, item := range items {
		if item.Archived || (in.Night != nil && slices.ContainsFunc(in.Night.Items, func(i service.Item) bool { return i.ID == item.ID })) {
			continue
		}
		haystack := strings.ToLower(strings.Join([]string{item.Name, item.Category, item.Color}, " "))
		if query == "" || strings.Contains(haystack, query) {
			out = append(out, item)
		}
	}
	slices.SortStableFunc(out, func(a, b service.Item) int {
		switch {
		case a.InWash == b.InWash:
			return 0
		case a.InWash:
			return 1
		default:
			return -1
		}
	})
	if len(out) > pieceSearchLimit {
		out = out[:pieceSearchLimit]
	}
	return out
}
