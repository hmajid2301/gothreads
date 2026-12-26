package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/a-h/templ"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
)

const searchResultLimit = 8

type ItemSearcher interface {
	SearchItems(ctx context.Context, filter service.ItemFilter) ([]service.Item, error)
}

type OutfitSearcher interface {
	SearchOutfits(ctx context.Context, query string, limit int32) ([]service.Outfit, error)
}

type SearchHandler struct {
	logger  *slog.Logger
	items   ItemSearcher
	outfits OutfitSearcher
}

type NewSearchHandlerInput struct {
	Logger  *slog.Logger
	Items   ItemSearcher
	Outfits OutfitSearcher
}

func NewSearchHandler(in NewSearchHandlerInput) *SearchHandler {
	return &SearchHandler{logger: in.Logger, items: in.Items, outfits: in.Outfits}
}

func (h *SearchHandler) Search(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		templ.Handler(components.SearchResults(components.SearchResultsData{})).ServeHTTP(w, r)
		return
	}

	items, err := h.items.SearchItems(ctx, service.ItemFilter{Query: query})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to search items", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Search failed")
		return
	}
	items = service.GroupCopies(items)
	outfits, err := h.outfits.SearchOutfits(ctx, query, searchResultLimit)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to search outfits", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Search failed")
		return
	}

	templ.Handler(components.SearchResults(components.SearchResultsData{
		Query:   query,
		Pages:   components.MatchJumps(components.JumpPages, query),
		Actions: components.MatchJumps(components.JumpActions, query),
		Items:   pinExact(items, query, func(i service.Item) string { return i.Name }),
		Outfits: pinExact(outfits, query, func(o service.Outfit) string { return o.Name }),
	})).ServeHTTP(w, r)
}

func pinExact[T any](results []T, query string, name func(T) string) []components.SearchHit[T] {
	if len(results) > searchResultLimit {
		results = results[:searchResultLimit]
	}
	hits := make([]components.SearchHit[T], 0, len(results))
	var rest []components.SearchHit[T]
	for _, result := range results {
		if strings.EqualFold(strings.TrimSpace(name(result)), query) {
			hits = append(hits, components.SearchHit[T]{Value: result, Exact: true})
			continue
		}
		rest = append(rest, components.SearchHit[T]{Value: result})
	}
	return append(hits, rest...)
}
