package handlers

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
)

func (h *OutfitHandler) ShowBuilderGopher(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ids, ok := gopherItemIDs(r.URL.Query().Get("items"))
	if !ok {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid outfit pieces")
		return
	}

	var items []service.Item
	if len(ids) != 0 {
		var err error
		items, err = h.service.ListBuilderGopherItems(r.Context(), ids)
		if err != nil {
			h.logger.ErrorContext(r.Context(), "failed to render builder gopher", slog.Any("error", err))
			response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update outfit preview")
			return
		}
	}
	templ.Handler(components.DressedGopher(components.DressedGopherInput{Items: items, Variant: components.DressedGopherDressed, Animate: true})).ServeHTTP(w, r)
}

const maxGopherItems = 50

func gopherItemIDs(raw string) ([]uuid.UUID, bool) {
	if raw == "" {
		return nil, true
	}
	ids := make([]uuid.UUID, 0, min(strings.Count(raw, ",")+1, maxGopherItems))
	seen := make(map[uuid.UUID]bool)
	for part := range strings.SplitSeq(raw, ",") {
		id, err := uuid.FromString(part)
		if err != nil || id == uuid.Nil {
			return nil, false
		}
		if seen[id] {
			continue
		}
		if len(ids) == maxGopherItems {
			return nil, false
		}
		ids = append(ids, id)
		seen[id] = true
	}
	return ids, true
}
