package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/pages"
)

func (h *CalendarHandler) ShowDayOutfits(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	day, ok := h.parseDay(w, r)
	if !ok {
		return
	}

	entries, err := h.calendar.GetEntries(ctx, day)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get calendar day", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load outfits")
		return
	}
	in := pages.DayPaneInput{
		Day: day, Cutoff: h.cutoff(ctx, r.URL.Query().Get("today")),
		Week: isWeekView(r), Panel: isPanel(r), PlanAhead: isPlanAhead(r), Entries: entries,
	}
	in, err = h.dayPicker(ctx, r.URL.Query(), in)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to browse outfits for the day picker", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load outfits")
		return
	}
	if in.PlanAhead && r.Header.Get("HX-Target") == pages.PlanPickerID {
		try := uuid.FromStringOrNil(r.URL.Query().Get("try"))
		templ.Handler(pages.PlanAheadPicker(pages.PlanAheadPickerInput{Pane: in, Try: try})).ServeHTTP(w, r)
		return
	}
	templ.Handler(pages.DayPickerResults(in)).ServeHTTP(w, r)
}

func (h *CalendarHandler) dayPicker(ctx context.Context, query url.Values, in pages.DayPaneInput) (pages.DayPaneInput, error) {
	collections := h.pickerCollections(ctx)
	filter := pickerFilter(query, collections)
	browse, err := h.outfits.BrowseOutfits(ctx, filter)
	if err != nil {
		return in, fmt.Errorf("failed to browse outfits: %w", err)
	}
	in.Outfits = browse.Outfits
	in.Picker = pages.DayPicker{Filter: filter, Counts: browse.Counts, Memberships: browse.Memberships, Collections: collections}
	return in, nil
}

func (h *CalendarHandler) pickerCollections(ctx context.Context) []service.Collection {
	if h.collections == nil {
		return nil
	}
	collections, err := h.collections.List(ctx, "")
	if err != nil {
		h.logger.WarnContext(ctx, "failed to list collections for the day picker", slog.Any("error", err))
	}
	return collections
}

func pickerFilter(query url.Values, collections []service.Collection) service.OutfitFilter {
	archived := false
	filter := service.OutfitFilter{
		Q:             strings.TrimSpace(query.Get("q")),
		Tags:          outfitTags(query["tag"]),
		Favourite:     query.Get("fav") == "1",
		NotWornLately: query.Get("notworn") == "1",
		Archived:      &archived,
		Sort:          service.SortLongestWorn,
		SearchTags:    true,
		AllTags:       true,
	}
	if id := uuid.FromStringOrNil(query.Get("collection")); id != uuid.Nil {
		for _, c := range collections {
			if c.ID == id {
				filter.Collection = &id
			}
		}
	}
	return filter
}
