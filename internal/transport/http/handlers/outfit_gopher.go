package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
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
	reuse := h.builderReuse(r.Context(), service.FindOutfitWithItemsInput{
		ItemIDs: ids, ExcludeID: uuid.FromStringOrNil(r.URL.Query().Get("exclude_id")),
	})
	templ.Handler(templ.Join(
		components.DressedGopher(components.DressedGopherInput{Items: items, Variant: components.DressedGopherDressed, Animate: true}),
		pages.BuilderReuseNotice(reuse, true),
	)).ServeHTTP(w, r)
}

func (h *OutfitHandler) builderReuse(ctx context.Context, lookup service.FindOutfitWithItemsInput) pages.BuilderReuse {
	if len(lookup.ItemIDs) == 0 {
		return pages.BuilderReuse{}
	}
	lookup.UserID = auth.MustGetFromContext(ctx).UserID
	match, err := h.service.FindOutfitWithItems(ctx, lookup)
	if err != nil {
		if !errors.Is(err, service.ErrNotFound) {
			h.logger.WarnContext(ctx, "failed to check for an existing outfit", slog.Any("error", err))
		}
		return pages.BuilderReuse{}
	}
	return pages.BuilderReuse{Match: match, ItemIDs: lookup.ItemIDs, Editing: lookup.ExcludeID != uuid.Nil}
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
