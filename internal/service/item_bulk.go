package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

type BulkAction string

const (
	BulkFavourite       BulkAction = "favourite"
	BulkUnfavourite     BulkAction = "unfavourite"
	BulkArchive         BulkAction = "archive"
	BulkUnarchive       BulkAction = "unarchive"
	BulkWashed          BulkAction = "washed"
	BulkInWash          BulkAction = "in_wash"
	BulkDelete          BulkAction = "delete"
	BulkAddSeasons      BulkAction = "add_seasons"
	BulkRemoveSeasons   BulkAction = "remove_seasons"
	BulkSetCategory     BulkAction = "set_category"
	BulkSetFormality    BulkAction = "set_formality"
	BulkSetPattern      BulkAction = "set_pattern"
	BulkAddToCollection BulkAction = "add_to_collection"
)

const MaxBulkItems = 500

var ErrInvalidBulkEdit = errors.New("invalid bulk edit")

type BulkItemsInput struct {
	Action       BulkAction
	IDs          []uuid.UUID
	Seasons      []string
	Category     string
	Destination  string
	Why          string
	Formality    string
	Pattern      string
	CollectionID uuid.UUID
	LeftOn       time.Time
	WashedOn     time.Time
}

type BulkResult struct {
	Count       int
	ArchivedIDs []uuid.UUID
}

type ItemBulkStore interface {
	BulkUpdateItems(ctx context.Context, in BulkItemsInput) (BulkResult, error)
}

func (a BulkAction) Done(n int) string {
	verbs := map[BulkAction]string{
		BulkFavourite: "Favourited", BulkUnfavourite: "Unfavourited", BulkArchive: "Archived", BulkUnarchive: "Restored",
		BulkWashed: "Marked washed:", BulkInWash: "Put in the wash:", BulkDelete: "Deleted", BulkAddSeasons: "Added seasons to",
		BulkRemoveSeasons: "Removed seasons from", BulkSetCategory: "Moved", BulkSetFormality: "Set formality on", BulkSetPattern: "Set pattern on",
	}
	noun := "items"
	if n == 1 {
		noun = "item"
	}
	if a == BulkAddToCollection {
		return fmt.Sprintf("Added %d %s to collection", n, noun)
	}
	return fmt.Sprintf("%s %d %s", verbs[a], n, noun)
}

func (s *ItemService) WithBulk(store ItemBulkStore) *ItemService {
	s.bulk = store
	return s
}

func (s *ItemService) BulkUpdate(ctx context.Context, in BulkItemsInput) (BulkResult, error) {
	in, err := normalizeBulk(in)
	if err != nil {
		return BulkResult{}, err
	}
	switch in.Action {
	case BulkArchive:
		in.LeftOn = s.today(ctx)
	case BulkWashed:
		in.WashedOn = s.today(ctx)
	}
	res, err := s.bulk.BulkUpdateItems(ctx, in)
	if err != nil {
		return BulkResult{}, fmt.Errorf("failed to bulk %s items: %w", in.Action, err)
	}
	return res, nil
}

func normalizeBulk(in BulkItemsInput) (BulkItemsInput, error) {
	seen := map[uuid.UUID]bool{}
	ids := make([]uuid.UUID, 0, len(in.IDs))
	for _, id := range in.IDs {
		if id == uuid.Nil || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 || len(ids) > MaxBulkItems {
		return BulkItemsInput{}, fmt.Errorf("%w: choose 1-%d items", ErrInvalidBulkEdit, MaxBulkItems)
	}
	in.IDs = ids

	if (in.Destination != "" || in.Why != "") && in.Action != BulkArchive {
		return BulkItemsInput{}, fmt.Errorf("%w: a destination or why only goes with archive", ErrInvalidBulkEdit)
	}
	if !validArchiveOption(ArchiveDestinations, in.Destination) || !validArchiveOption(ArchiveWhys, in.Why) {
		return BulkItemsInput{}, fmt.Errorf("%w: unknown destination or why", ErrInvalidBulkEdit)
	}
	if in.Formality != "" && in.Action != BulkSetFormality {
		return BulkItemsInput{}, fmt.Errorf("%w: formality only applies to %s", ErrInvalidBulkEdit, BulkSetFormality)
	}
	if in.Pattern != "" && in.Action != BulkSetPattern {
		return BulkItemsInput{}, fmt.Errorf("%w: pattern only applies to %s", ErrInvalidBulkEdit, BulkSetPattern)
	}
	if (in.CollectionID != uuid.Nil) != (in.Action == BulkAddToCollection) {
		return BulkItemsInput{}, fmt.Errorf("%w: a collection goes with %s and nothing else", ErrInvalidBulkEdit, BulkAddToCollection)
	}

	switch in.Action {
	case BulkFavourite, BulkUnfavourite, BulkArchive, BulkUnarchive, BulkWashed, BulkInWash, BulkDelete, BulkAddToCollection:
	case BulkAddSeasons, BulkRemoveSeasons:
		in.Seasons = NormalizeSeasons(in.Seasons)
		if len(in.Seasons) == 0 {
			return BulkItemsInput{}, fmt.Errorf("%w: choose at least one season", ErrInvalidBulkEdit)
		}
	case BulkSetCategory:
		if !slices.Contains(ItemCategories, in.Category) {
			return BulkItemsInput{}, fmt.Errorf("%w: unknown category %q", ErrInvalidBulkEdit, in.Category)
		}
	case BulkSetFormality:
		if in.Formality != "" {
			v, ok := ParseFormality(in.Formality)
			if !ok {
				return BulkItemsInput{}, fmt.Errorf("%w: unknown formality %q", ErrInvalidBulkEdit, in.Formality)
			}
			in.Formality = v
		}
	case BulkSetPattern:
		if in.Pattern != "" {
			v, ok := ParsePattern(in.Pattern)
			if !ok {
				return BulkItemsInput{}, fmt.Errorf("%w: unknown pattern %q", ErrInvalidBulkEdit, in.Pattern)
			}
			in.Pattern = v
		}
	default:
		return BulkItemsInput{}, fmt.Errorf("%w: unknown action %q", ErrInvalidBulkEdit, in.Action)
	}
	return in, nil
}
