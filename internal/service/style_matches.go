package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service/ai"
)

const maxStyleMatches = 5

var styleMatchesDisclosure = AIDisclosure{
	Sends: []string{
		"Item names, categories and colours for the selected garment and candidate matches.",
		fmt.Sprintf("If available, this item’s cover and up to %d wardrobe covers.", maxStyleMatches),
	},
	NotSent:   []string{"Fit, outfit or calendar photos."},
	MaxPhotos: 1 + maxStyleMatches,
}

var ErrStyleMatchesUnavailable = errors.New("style matches unavailable")

type StyleMatch struct {
	Item   Item
	Reason string
	Score  int
}

func (s *ItemService) StyleMatches(ctx context.Context, itemID uuid.UUID) ([]StyleMatch, error) {
	owner := identity.GetFromContext(ctx).UserID
	base, err := s.GetItem(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if owner == uuid.Nil || base.UserID != owner || base.Archived || base.IsDraft {
		return nil, ErrItemNotFound
	}
	if s.matcher == nil {
		return nil, ErrStyleMatchesUnavailable
	}
	wardrobe, err := s.ListItems(ctx)
	if err != nil {
		return nil, err
	}
	candidates := make(map[string]Item, len(wardrobe))
	var all []ai.ItemSummary
	var eligible []Item
	for _, item := range wardrobe {
		id := item.ID.String()
		if item.UserID != owner || item.Archived || item.IsDraft || item.ID == itemID {
			continue
		}
		if _, ok := candidates[id]; ok {
			continue
		}
		candidates[id] = item
		all = append(all, styleSummary(item))
		eligible = append(eligible, item)
	}
	if len(all) == 0 {
		return nil, nil
	}
	text := ai.StyleMatchInput{Base: styleSummary(base), Candidates: all, MaxItems: maxStyleMatches}
	visionCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	result := s.visualStyleMatches(visionCtx, styleSelection{Base: base, Items: eligible, Owner: owner})
	cancel()
	if len(result) > 0 {
		return result, nil
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("failed to find style matches: %w", ctx.Err())
	}
	raw, err := s.matcher.FindStyleMatches(ctx, text)
	if err != nil {
		return nil, ErrStyleMatchesUnavailable
	}
	return filterStyleMatches(raw, candidates), nil
}

type styleSelection struct {
	Base  Item
	Items []Item
	Owner uuid.UUID
}

func (s *ItemService) visualStyleMatches(ctx context.Context, in styleSelection) []StyleMatch {
	var batch aiPhotoBatch
	if !batch.appendImage(ctx, storedAIPhoto{Reader: s.photos, Key: itemCoverKey(in.Base, in.Owner), Label: fmt.Sprintf("Selected garment %s", in.Base.ID)}) {
		return nil
	}
	slices.SortFunc(in.Items, func(a, b Item) int {
		return cmp.Or(cmp.Compare(styleCategoryRank(a, in.Base), styleCategoryRank(b, in.Base)), cmp.Compare(b.WearCount, a.WearCount), strings.Compare(a.ID.String(), b.ID.String()))
	})
	if s.lookAlikes != nil {
		in.Items = s.lookAlikes.StylePrefilter(ctx, in.Base, in.Items)
	}
	request := ai.StyleMatchInput{Base: styleSummary(in.Base), MaxItems: maxStyleMatches}
	pictured := make(map[string]Item)
	for _, item := range in.Items[:min(len(in.Items), maxStyleMatches)] {
		id := item.ID.String()
		if batch.appendImage(ctx, storedAIPhoto{Reader: s.photos, Key: itemCoverKey(item, in.Owner), Label: fmt.Sprintf("Candidate garment %s", id)}) {
			request.Candidates = append(request.Candidates, styleSummary(item))
			pictured[id] = item
		}
	}
	if len(pictured) == 0 {
		return nil
	}
	request.Photos = batch.photos
	raw, err := s.matcher.FindStyleMatches(ctx, request)
	if err != nil {
		return nil
	}
	return filterStyleMatches(raw, pictured)
}

func styleCategoryRank(item, base Item) int {
	if item.Category == base.Category {
		return 1
	}
	return 0
}

func styleSummary(item Item) ai.ItemSummary {
	return ai.ItemSummary{ID: item.ID.String(), Name: item.Name, Category: item.Category, Color: item.Color}
}

func filterStyleMatches(raw ai.StyleMatchResult, eligible map[string]Item) []StyleMatch {
	var result []StyleMatch
	seen := make(map[string]bool)
	for _, match := range raw.MatchingItems {
		if item, ok := eligible[match.ID]; ok && !seen[match.ID] {
			seen[match.ID] = true
			result = append(result, StyleMatch{Item: item, Reason: strings.TrimSpace(match.Reason), Score: min(max(match.Score, 0), 100)})
			if len(result) == maxStyleMatches {
				break
			}
		}
	}
	return result
}
