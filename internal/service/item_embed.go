package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
)

const ItemEmbedJobKind = "item.embed"


type EnqueueItemEmbedInput struct {
	UserID uuid.UUID
	ItemID uuid.UUID
	// Backfill jobs run after ones a person is waiting on.
	Backfill bool
}

type ItemEmbedEnqueuer interface {
	EnqueueItemEmbed(ctx context.Context, input EnqueueItemEmbedInput) error
}

type LookAlikeFilter interface {
	StylePrefilter(ctx context.Context, base Item, candidates []Item) []Item
}

type SimilarToProductInput struct {
	Image    []byte
	Category string
}

type ProductLookAlikes interface {
	SimilarToProduct(ctx context.Context, in SimilarToProductInput) ([]uuid.UUID, error)
}

func (s *ItemService) WithEmbeds(embeds ItemEmbedEnqueuer) *ItemService {
	s.embeds = embeds
	return s
}

func (s *ItemService) WithLookAlikes(filter LookAlikeFilter) *ItemService {
	s.lookAlikes = filter
	return s
}

func (s *ProductImportService) WithEmbeds(embeds ItemEmbedEnqueuer) *ProductImportService {
	s.embeds = embeds
	return s
}

func (s *BuyCheckService) WithLookAlikes(lookAlikes ProductLookAlikes) *BuyCheckService {
	s.lookAlikes = lookAlikes
	return s
}

// queueEmbed is best effort: the embedding sweeper retries anything missed here.
func queueEmbed(ctx context.Context, in queueEmbedInput) {
	if in.embeds == nil {
		return
	}
	user := identity.GetFromContext(ctx)
	if user.UserID == uuid.Nil {
		return
	}
	if err := in.embeds.EnqueueItemEmbed(ctx, EnqueueItemEmbedInput{UserID: user.UserID, ItemID: in.itemID}); err != nil && in.logger != nil {
		in.logger.WarnContext(ctx, "failed to enqueue item embedding", slog.String("item_id", in.itemID.String()), slog.Any("error", err))
	}
}

type queueEmbedInput struct {
	embeds ItemEmbedEnqueuer
	logger *slog.Logger
	itemID uuid.UUID
}

func (s *ItemService) queueEmbed(ctx context.Context, itemID uuid.UUID) {
	queueEmbed(ctx, queueEmbedInput{embeds: s.embeds, logger: s.logger, itemID: itemID})
}

type MarkAsCopyInput struct {
	ItemID   uuid.UUID
	OfItemID uuid.UUID
}

type LinkCopyInput struct {
	ItemID     uuid.UUID
	GroupID    uuid.UUID
	LinkSource bool
}

func (s *ItemService) MarkAsCopy(ctx context.Context, in MarkAsCopyInput) (Item, error) {
	if in.ItemID == in.OfItemID {
		return Item{}, ErrInvalidItem
	}
	owner := identity.GetFromContext(ctx).UserID
	item, err := s.GetItem(ctx, in.ItemID)
	if err != nil {
		return Item{}, err
	}
	match, err := s.GetItem(ctx, in.OfItemID)
	if err != nil {
		return Item{}, err
	}
	if owner == uuid.Nil || item.UserID != owner || match.UserID != owner {
		return Item{}, ErrItemNotFound
	}
	groupID := match.ID
	if match.GroupID != nil {
		groupID = *match.GroupID
	}
	switch {
	case item.GroupID != nil && *item.GroupID == groupID:
	case item.GroupID != nil:
		if _, err := s.transactions.GroupCopies(ctx, GroupCopiesInput{ItemIDs: []uuid.UUID{match.ID, item.ID}}); err != nil {
			if errors.Is(err, ErrMixedCategories) || errors.Is(err, ErrTooManyCopies) || errors.Is(err, ErrItemNotFound) {
				return Item{}, err
			}
			return Item{}, fmt.Errorf("failed to merge copies: %w", err)
		}
	default:
		if err := s.transactions.LinkCopy(ctx, LinkCopyInput{ItemID: item.ID, GroupID: groupID, LinkSource: match.GroupID == nil}); err != nil {
			if errors.Is(err, ErrNotFound) {
				return Item{}, ErrItemNotFound
			}
			return Item{}, fmt.Errorf("failed to mark item as copy: %w", err)
		}
	}
	match.GroupID = &groupID
	active, err := s.ActiveCopies(ctx, match)
	if err != nil {
		return Item{}, err
	}
	match.CopyCount = len(active)
	return match, nil
}
