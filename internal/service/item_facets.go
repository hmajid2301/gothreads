package service

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"golang.org/x/sync/errgroup"

	"gothreads/internal/store/db"
)

type FacetCounts struct {
	Category   map[string]int
	Swatch     map[string]int
	Brand      map[string]int
	Material   map[string]int
	Size       map[string]int
	Season     map[string]int
	Formality  map[string]int
	Pattern    map[string]int
	Collection map[uuid.UUID]int
	Fit        map[FitFilter]int
	Favourites int
	InWash     int
	AtRepair   int
	Drafts     int
	Archived   int
	NotWorn    int
}

func newFacetCounts() FacetCounts {
	return FacetCounts{
		Category: map[string]int{}, Swatch: map[string]int{}, Brand: map[string]int{}, Material: map[string]int{},
		Size: map[string]int{}, Season: map[string]int{}, Formality: map[string]int{}, Pattern: map[string]int{},
		Collection: map[uuid.UUID]int{},
		Fit:        map[FitFilter]int{FitFilterGood: 0, FitFilterPoor: 0, FitFilterUnset: 0},
	}
}

func (s *ItemService) FacetCounts(ctx context.Context) (FacetCounts, error) {
	var (
		rows     []db.CountWardrobeFacetsRow
		notWorn  int
		countErr error
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		rows, countErr = s.queries.CountWardrobeFacets(gctx)
		if countErr != nil {
			return fmt.Errorf("failed to count wardrobe facets: %w", countErr)
		}
		return nil
	})
	g.Go(func() error {
		n, err := s.countNotWorn(gctx)
		notWorn = n
		return err
	})
	if err := g.Wait(); err != nil {
		return FacetCounts{}, err
	}

	counts := newFacetCounts()
	counts.NotWorn = notWorn
	for _, row := range rows {
		counts.add(row.Facet, row.Value, int(row.N))
	}
	return counts, nil
}

func (c *FacetCounts) add(facet, value string, n int) {
	switch facet {
	case "category":
		c.Category[value] = n
	case "color_swatch":
		c.Swatch[value] = n
	case "brand":
		c.Brand[value] = n
	case "material":
		c.Material[value] = n
	case "size":
		c.Size[value] = n
	case "season":
		c.Season[value] = n
	case "formality":
		c.Formality[value] = n
	case "pattern":
		c.Pattern[value] = n
	case "collection":
		if id := uuid.FromStringOrNil(value); id != uuid.Nil {
			c.Collection[id] = n
		}
	case "fit":
		if fit, ok := ParseFitFilter(value); ok {
			c.Fit[fit] = n
		}
	case "archived":
		c.Archived = n
	case "is":
		switch value {
		case "favourite":
			c.Favourites = n
		case "in_wash":
			c.InWash = n
		case "at_repair":
			c.AtRepair = n
		case "draft":
			c.Drafts = n
		}
	}
}

// Mirrors the ?notworn=1 path in the wardrobe handler so the count matches the grid.
func (s *ItemService) countNotWorn(ctx context.Context) (int, error) {
	items, err := s.listItems(ctx, false)
	if err != nil {
		return 0, fmt.Errorf("failed to list items: %w", err)
	}
	rows, err := s.queries.ListLastWornDates(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to list last worn dates: %w", err)
	}
	lastWorn := make(map[uuid.UUID]time.Time, len(rows))
	for _, r := range rows {
		lastWorn[r.ItemID] = r.LastWorn.Time
	}
	cutoff := s.today(ctx).AddDate(0, 0, -NotWornDays)
	return len(GroupCopies(NotWornSince(items, lastWorn, cutoff, len(items)))), nil
}
