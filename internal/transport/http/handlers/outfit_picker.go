package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/service/formality"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/pages"
)

func (h *OutfitHandler) ShowBuilderPicker(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query()

	slot := query.Get("slot")
	if !slices.Contains(service.BuilderSlots, slot) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Unknown outfit slot")
		return
	}

	items, err := h.service.ListItemsForBuilder(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items for builder picker", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load wardrobe")
		return
	}

	selected := preselectedItems(items, query.Get("selected"))
	view := pages.BuilderPickerView{
		Slot:        slot,
		Layer:       query.Get("layer") == "1",
		Query:       strings.TrimSpace(query.Get("q")),
		Selected:    itemIDs(selected),
		GoesWith:    service.PickerAnchor(selected, slot),
		NotWornOn:   query.Get("notworn") == "1",
		Formalities: service.PickerFormalities(items, slot),
	}
	if f := query.Get("formality"); slices.Contains(formality.Values, f) {
		view.Formality = f
	}
	view.GoesOn = view.GoesWith != nil && query.Get("goes") == "1"
	var members map[uuid.UUID]bool
	if collection := h.builderCollection(ctx, query.Get("collection")); collection != nil {
		view.Collection = collection.ID
		view.Only = query.Get("only") == "1"
		members = collection.Members
	}

	filter := service.PickerFilter{Slot: slot, Query: view.Query, Formality: view.Formality}
	if view.GoesOn {
		filter.GoesWith = view.GoesWith
		filter.Harmonies = h.service.ColourHarmonies(ctx)
	}
	view.Items = service.FilterPickerItems(items, filter)
	if view.Only {
		view.Items = slices.DeleteFunc(view.Items, func(item service.Item) bool { return !members[item.ID] })
	}
	view.NotWorn = h.pickerNotWorn(ctx, service.FilterPickerItems(items, service.PickerFilter{Slot: slot}))
	if view.NotWornOn {
		view.Items = stalestFirst(view.Items, view.NotWorn)
	}
	view.Items = service.FoldPickerCopies(view.Items, view.Selected)

	templ.Handler(pages.BuilderPicker(view)).ServeHTTP(w, r)
}

func (h *OutfitHandler) pickerNotWorn(ctx context.Context, items []service.Item) map[uuid.UUID]service.NotWornItem {
	if h.lastWorn == nil {
		return nil
	}
	lastWorn, err := h.lastWorn.ListLastWornDates(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list last worn dates for builder picker", slog.Any("error", err))
		return nil
	}
	stale := service.NotWornItems(service.NotWornItemsInput{
		Items: items, LastWorn: lastWorn, Season: h.currentSeason(ctx), Today: clock.Today(ctx), Limit: len(items),
	})
	out := make(map[uuid.UUID]service.NotWornItem, len(stale))
	for _, nw := range stale {
		out[nw.Item.ID] = nw
	}
	return out
}

func stalestFirst(items []service.Item, notWorn map[uuid.UUID]service.NotWornItem) []service.Item {
	out := slices.DeleteFunc(slices.Clone(items), func(item service.Item) bool {
		_, ok := notWorn[item.ID]
		return !ok
	})
	slices.SortStableFunc(out, func(a, b service.Item) int {
		x, y := notWorn[a.ID], notWorn[b.ID]
		switch {
		case x.Never != y.Never:
			if x.Never {
				return -1
			}
			return 1
		default:
			return y.Days - x.Days
		}
	})
	return out
}

func itemIDs(items []service.Item) []uuid.UUID {
	ids := make([]uuid.UUID, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}
