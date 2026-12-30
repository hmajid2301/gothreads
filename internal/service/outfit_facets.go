package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/store/db"
)

type OutfitFacetCounts struct {
	Season        map[string]int
	Swatch        map[string]int
	Formality     map[string]int
	Collection    map[uuid.UUID]int
	Tags          []TagCount
	Favourites    int
	NotWornLately int
	NeverWorn     int
	HasPhoto      int
}

type OutfitBrowse struct {
	Outfits     []Outfit
	Counts      OutfitFacetCounts
	Pieces      []Item
	Memberships map[uuid.UUID][]uuid.UUID
}

var tagAliases = map[string]string{
	"pj":       "pyjamas",
	"pjs":      "pyjamas",
	"jammies":  "pyjamas",
	"office":   "work",
	"workout":  "gym",
	"training": "gym",
}

func TagAlias(word string) string {
	return tagAliases[strings.ToLower(word)]
}

type outfitGroup int

const (
	groupSeason outfitGroup = iota
	groupFavourite
	groupNotWornLately
	groupNeverWorn
	groupHasPhoto
	groupTags
	groupSwatch
	groupFormality
	groupCollection
	groupCount
)

func (s *OutfitService) BrowseOutfits(ctx context.Context, filter OutfitFilter) (OutfitBrowse, error) {
	rows, err := s.queries.ListOutfits(ctx, db.ListOutfitsParams{Saved: savedParam(filter.Saved)})
	if err != nil {
		return OutfitBrowse{}, fmt.Errorf("failed to list outfits: %w", err)
	}
	all, err := s.hydrateOutfits(ctx, rows)
	if err != nil {
		return OutfitBrowse{}, fmt.Errorf("failed to list outfits: %w", err)
	}
	if err := s.attachOutfitWearStats(ctx, all); err != nil {
		return OutfitBrowse{}, err
	}
	collections, err := s.outfitCollections(ctx)
	if err != nil {
		return OutfitBrowse{}, err
	}

	m := s.newOutfitMatcher(ctx, filter, collections)
	counts := OutfitFacetCounts{
		Season: map[string]int{}, Swatch: map[string]int{}, Formality: map[string]int{}, Collection: map[uuid.UUID]int{},
	}
	tagCounts := map[string]int{}
	result := make([]Outfit, 0, len(all))
	for _, o := range all {
		if !m.base(o) {
			continue
		}
		_, o.MatchedItemIDs = m.query(o)
		pass := m.groups(o)
		// An outfit counts towards a group when it passes every other group's filter.
		failed := -1
		misses := 0
		for g, ok := range pass {
			if !ok {
				failed, misses = g, misses+1
			}
		}
		switch misses {
		case 0:
			result = append(result, o)
			for g := range groupCount {
				m.count(&counts, tagCounts, g, o)
			}
		case 1:
			// With stacked tags an outfit missing one tag can't be reached by adding another.
			if failed != int(groupTags) || !filter.AllTags {
				m.count(&counts, tagCounts, outfitGroup(failed), o)
			}
		}
	}
	counts.Tags = sortedTagCounts(tagCounts)

	if filter.Ratings {
		if err := s.attachOutfitRatings(ctx, result); err != nil {
			return OutfitBrowse{}, err
		}
	}
	sortOutfitsFor(result, filter)

	browse := OutfitBrowse{Outfits: result, Counts: counts, Memberships: collections}
	if m.q != "" {
		items, err := s.itemLister.ListItems(ctx)
		if err != nil {
			return OutfitBrowse{}, fmt.Errorf("failed to list matching pieces: %w", err)
		}
		browse.Pieces = slices.DeleteFunc(items, func(item Item) bool { return !itemMatchesQuery(item, m.q) })
	}
	return browse, nil
}

func (s *OutfitService) outfitCollections(ctx context.Context) (map[uuid.UUID][]uuid.UUID, error) {
	rows, err := s.queries.ListOutfitCollections(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit collections: %w", err)
	}
	byOutfit := make(map[uuid.UUID][]uuid.UUID, len(rows))
	for _, row := range rows {
		byOutfit[row.OutfitID] = append(byOutfit[row.OutfitID], row.CollectionID)
	}
	return byOutfit, nil
}

type outfitMatcher struct {
	filter      OutfitFilter
	q           string
	cutoff      time.Time
	collections map[uuid.UUID][]uuid.UUID
}

func (s *OutfitService) newOutfitMatcher(ctx context.Context, filter OutfitFilter, collections map[uuid.UUID][]uuid.UUID) outfitMatcher {
	return outfitMatcher{
		filter:      filter,
		q:           strings.ToLower(strings.TrimSpace(filter.Q)),
		cutoff:      s.today(ctx).AddDate(0, 0, -NotWornDays),
		collections: collections,
	}
}

func (m outfitMatcher) matches(o Outfit) bool {
	if !m.base(o) {
		return false
	}
	pass := m.groups(o)
	return !slices.Contains(pass[:], false)
}

func (m outfitMatcher) base(o Outfit) bool {
	if m.filter.Archived != nil && o.Archived != *m.filter.Archived {
		return false
	}
	if m.filter.SeasonNow != "" && len(o.Seasons) > 0 && !MatchesSeason(o.Seasons, m.filter.SeasonNow) {
		return false
	}
	if m.q == "" {
		return true
	}
	if m.filter.SearchTags {
		return m.searchHit(o)
	}
	nameHit, matched := m.query(o)
	return nameHit || len(matched) > 0
}

func (m outfitMatcher) searchHit(o Outfit) bool {
	tagsOnly := strings.HasPrefix(m.q, "#")
	for word := range strings.FieldsSeq(strings.TrimPrefix(m.q, "#")) {
		if !m.wordHit(o, word, tagsOnly) && !slices.Contains(o.Tags, TagAlias(word)) {
			return false
		}
	}
	return true
}

func (m outfitMatcher) wordHit(o Outfit, word string, tagsOnly bool) bool {
	if slices.ContainsFunc(o.Tags, func(t string) bool { return strings.Contains(strings.ToLower(t), word) }) {
		return true
	}
	if tagsOnly {
		return false
	}
	return strings.Contains(strings.ToLower(o.Name), word) || slices.ContainsFunc(o.Items, func(item Item) bool { return itemMatchesQuery(item, word) })
}

func (m outfitMatcher) query(o Outfit) (bool, []uuid.UUID) {
	if m.q == "" {
		return false, nil
	}
	var matched []uuid.UUID
	for _, item := range o.Items {
		if itemMatchesQuery(item, m.q) {
			matched = append(matched, item.ID)
		}
	}
	return strings.Contains(strings.ToLower(o.Name), m.q), matched
}

func itemMatchesQuery(item Item, q string) bool {
	return strings.Contains(strings.ToLower(item.Name), q) || strings.Contains(strings.ToLower(item.Brand), q)
}

func (m outfitMatcher) groups(o Outfit) [groupCount]bool {
	f := m.filter
	return [groupCount]bool{
		groupSeason:        f.Season == "" || slices.Contains(o.Seasons, f.Season),
		groupFavourite:     !f.Favourite || o.Favourite,
		groupNotWornLately: !f.NotWornLately || m.notWornLately(o),
		groupNeverWorn:     !f.NeverWorn || o.WornCount == 0,
		groupHasPhoto:      !f.HasPhoto || o.Cover != "",
		groupTags:          m.tagsHit(o),
		groupSwatch:        f.Swatch == "" || slices.Contains(outfitSwatches(o.Items), f.Swatch),
		groupFormality:     f.Formality == "" || OutfitFormality(o.Items) == f.Formality,
		groupCollection:    f.Collection == nil || slices.Contains(m.collections[o.ID], *f.Collection),
	}
}

func (m outfitMatcher) tagsHit(o Outfit) bool {
	has := func(t string) bool { return slices.Contains(o.Tags, t) }
	if m.filter.AllTags {
		return !slices.ContainsFunc(m.filter.Tags, func(t string) bool { return !has(t) })
	}
	return len(m.filter.Tags) == 0 || slices.ContainsFunc(m.filter.Tags, has)
}

func (m outfitMatcher) notWornLately(o Outfit) bool {
	return o.LastWorn.IsZero() || o.LastWorn.Before(m.cutoff)
}

func (m outfitMatcher) count(c *OutfitFacetCounts, tags map[string]int, g outfitGroup, o Outfit) {
	switch g {
	case groupSeason:
		for _, season := range o.Seasons {
			c.Season[season]++
		}
	case groupFavourite:
		if o.Favourite {
			c.Favourites++
		}
	case groupNotWornLately:
		if m.notWornLately(o) {
			c.NotWornLately++
		}
	case groupNeverWorn:
		if o.WornCount == 0 {
			c.NeverWorn++
		}
	case groupHasPhoto:
		if o.Cover != "" {
			c.HasPhoto++
		}
	case groupTags:
		for _, tag := range o.Tags {
			tags[tag]++
		}
	case groupSwatch:
		for _, swatch := range outfitSwatches(o.Items) {
			c.Swatch[swatch]++
		}
	case groupFormality:
		if formality := OutfitFormality(o.Items); formality != "" {
			c.Formality[formality]++
		}
	case groupCollection:
		for _, id := range m.collections[o.ID] {
			c.Collection[id]++
		}
	}
}

func outfitSwatches(items []Item) []string {
	var swatches []string
	for _, item := range items {
		if item.ColorSwatch != "" && !slices.Contains(swatches, item.ColorSwatch) {
			swatches = append(swatches, item.ColorSwatch)
		}
	}
	return swatches
}

func sortedTagCounts(counts map[string]int) []TagCount {
	out := make([]TagCount, 0, len(counts))
	for tag, n := range counts {
		if n > 0 {
			out = append(out, TagCount{Tag: tag, N: n})
		}
	}
	slices.SortFunc(out, func(a, b TagCount) int {
		return cmp.Or(cmp.Compare(b.N, a.N), cmp.Compare(a.Tag, b.Tag))
	})
	return out
}

func sortOutfitsFor(outfits []Outfit, filter OutfitFilter) {
	q := strings.ToLower(strings.TrimSpace(filter.Q))
	if filter.Sort != SortBestMatch || q == "" {
		sortOutfits(outfits, filter.Sort)
		return
	}
	sortOutfits(outfits, SortLongestWorn)
	slices.SortStableFunc(outfits, func(a, b Outfit) int {
		aName, bName := strings.Contains(strings.ToLower(a.Name), q), strings.Contains(strings.ToLower(b.Name), q)
		if aName != bName {
			if aName {
				return -1
			}
			return 1
		}
		return cmp.Compare(len(b.MatchedItemIDs), len(a.MatchedItemIDs))
	})
}
