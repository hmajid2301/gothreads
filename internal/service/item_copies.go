package service

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

const MaxCopies = 12

var (
	ErrTooManyCopies = fmt.Errorf("you can own at most %d copies of an item", MaxCopies)
	ErrCopySelection   = errors.New("pick copies of this item to archive")
	ErrMixedCategories = errors.New("copies must all be in one category")
)

var numberedCopySuffix = regexp.MustCompile(`(?i)\s*(\(\s*\d+\s+of\s+\d+\s*\)|[–—-]\s*\d+\s+of\s+\d+)\s*$`)

type GroupCopiesInput struct {
	ItemIDs []uuid.UUID
	Name    string
}

type CreateCopiesInput struct {
	UserID     uuid.UUID
	SourceID   uuid.UUID
	GroupID    uuid.UUID
	Items      []CreateItemInput
}

type ArchiveCopiesInput struct {
	GroupID uuid.UUID
	ItemIDs []uuid.UUID
	LeftOn  time.Time
}

type AddItemCopiesInput struct {
	UserID uuid.UUID
	ItemID uuid.UUID
	Count  int
}

type SetCopyCountInput struct {
	UserID     uuid.UUID
	ItemID     uuid.UUID
	Count      int
	ArchiveIDs []uuid.UUID
}

type CopyCountResult struct {
	Added    []Item
	Archived []uuid.UUID
}

func CopyName(name string) string {
	return strings.TrimSpace(numberedCopySuffix.ReplaceAllString(name, ""))
}

func (s *ItemService) GroupItemsAsCopies(ctx context.Context, in GroupCopiesInput) ([]Item, error) {
	ids := UniqueIDs(in.ItemIDs)
	ids = slices.DeleteFunc(ids, func(id uuid.UUID) bool { return id == uuid.Nil })
	if len(ids) < 2 {
		return nil, ErrInvalidItem
	}
	group, err := s.transactions.GroupCopies(ctx, GroupCopiesInput{ItemIDs: ids, Name: strings.TrimSpace(in.Name)})
	if err != nil {
		if errors.Is(err, ErrMixedCategories) || errors.Is(err, ErrTooManyCopies) || errors.Is(err, ErrItemNotFound) {
			return nil, err
		}
		return nil, fmt.Errorf("failed to group items as copies: %w", err)
	}
	return s.ListCopies(ctx, &group)
}

func (s *ItemService) CloneItem(ctx context.Context, userID, itemID uuid.UUID) (Item, error) {
	added, err := s.AddItemCopies(ctx, AddItemCopiesInput{UserID: userID, ItemID: itemID, Count: 1})
	if err != nil {
		return Item{}, err
	}
	return added[0], nil
}

func (s *ItemService) AddItemCopies(ctx context.Context, in AddItemCopiesInput) ([]Item, error) {
	if in.Count < 1 {
		return nil, ErrInvalidItem
	}
	if in.Count >= MaxCopies {
		return nil, ErrTooManyCopies
	}
	src, err := s.GetItem(ctx, in.ItemID)
	if err != nil {
		return nil, err
	}
	groupID := src.ID
	if src.GroupID != nil {
		groupID = *src.GroupID
	}
	images, err := s.copyCovers(ctx, in.UserID, src.ImageURL, in.Count)
	if err != nil {
		return nil, err
	}
	items := make([]CreateItemInput, in.Count)
	for i := range items {
		items[i] = copyInput(src, images[i])
	}
	added, err := s.transactions.CreateCopies(ctx, CreateCopiesInput{
		UserID:     in.UserID,
		SourceID:   src.ID,
		GroupID:    groupID,
		Items:      items,
	})
	if err != nil {
		s.dropCopiedCovers(ctx, src.ImageURL, images)
		if errors.Is(err, ErrNotFound) {
			return nil, ErrItemNotFound
		}
		return nil, fmt.Errorf("failed to add copies: %w", err)
	}
	return added, nil
}

func (s *ItemService) createWithCopies(ctx context.Context, userID uuid.UUID, input CreateItemInput) (Item, error) {
	images, err := s.copyCovers(ctx, userID, input.ImageURL, input.Quantity-1)
	if err != nil {
		return Item{}, err
	}
	items := make([]CreateItemInput, input.Quantity)
	for i := range items {
		items[i] = input
		items[i].GroupID = nil
		if i > 0 {
			items[i].ImageURL = images[i-1]
		}
	}
	created, err := s.transactions.CreateCopies(ctx, CreateCopiesInput{UserID: userID, Items: items})
	if err != nil {
		s.dropCopiedCovers(ctx, input.ImageURL, images)
		return Item{}, fmt.Errorf("failed to create item copies: %w", err)
	}
	first := created[0]
	first.CopyCount = len(created)
	return first, nil
}

func (s *ItemService) ActiveCopies(ctx context.Context, item Item) ([]Item, error) {
	if item.GroupID == nil {
		return []Item{item}, nil
	}
	copies, err := s.ListCopies(ctx, item.GroupID)
	if err != nil {
		return nil, err
	}
	active := slices.DeleteFunc(copies, func(c Item) bool { return c.Archived })
	if len(active) == 0 {
		return []Item{item}, nil
	}
	return active, nil
}

func (s *ItemService) SetCopyCount(ctx context.Context, in SetCopyCountInput) (CopyCountResult, error) {
	if in.Count < 1 {
		return CopyCountResult{}, ErrInvalidItem
	}
	if in.Count > MaxCopies {
		return CopyCountResult{}, ErrTooManyCopies
	}
	item, err := s.GetItem(ctx, in.ItemID)
	if err != nil {
		return CopyCountResult{}, err
	}
	active, err := s.ActiveCopies(ctx, item)
	if err != nil {
		return CopyCountResult{}, err
	}
	switch {
	case in.Count > len(active):
		added, err := s.AddItemCopies(ctx, AddItemCopiesInput{UserID: in.UserID, ItemID: item.ID, Count: in.Count - len(active)})
		return CopyCountResult{Added: added}, err
	case in.Count < len(active):
		ids := UniqueIDs(in.ArchiveIDs)
		if len(ids) != len(active)-in.Count {
			return CopyCountResult{}, ErrCopySelection
		}
		if err := s.ArchiveCopies(ctx, item, ids); err != nil {
			return CopyCountResult{}, err
		}
		return CopyCountResult{Archived: ids}, nil
	}
	return CopyCountResult{}, nil
}

func (s *ItemService) ArchiveCopies(ctx context.Context, item Item, ids []uuid.UUID) error {
	if item.GroupID == nil || len(ids) == 0 {
		return ErrCopySelection
	}
	if err := s.transactions.ArchiveCopies(ctx, ArchiveCopiesInput{GroupID: *item.GroupID, ItemIDs: UniqueIDs(ids), LeftOn: s.today(ctx)}); err != nil {
		if errors.Is(err, ErrCopySelection) {
			return err
		}
		return fmt.Errorf("failed to archive copies: %w", err)
	}
	return nil
}

func (s *ItemService) copyCovers(ctx context.Context, userID uuid.UUID, imageURL string, n int) ([]string, error) {
	images := make([]string, n)
	srcKey, ok := strings.CutPrefix(imageURL, imageProxyURL(""))
	if !ok || srcKey == "" {
		for i := range images {
			images[i] = imageURL
		}
		return images, nil
	}
	if n == 0 {
		return images, nil
	}
	data, contentType, err := s.photos.GetImage(ctx, srcKey)
	if err != nil {
		return nil, fmt.Errorf("failed to read image %s: %w", srcKey, err)
	}
	for i := range images {
		key := ItemImageKey(userID, path.Ext(srcKey))
		if err := s.photos.UploadImage(ctx, userID, data, key, contentType); err != nil {
			s.dropCopiedCovers(ctx, imageURL, images[:i])
			return nil, fmt.Errorf("failed to copy image: %w", err)
		}
		images[i] = imageProxyURL(key)
	}
	return images, nil
}

func (s *ItemService) dropCopiedCovers(ctx context.Context, original string, images []string) {
	ctx = context.WithoutCancel(ctx)
	for _, url := range images {
		if key, ok := strings.CutPrefix(url, imageProxyURL("")); ok && key != "" && url != original {
			_ = s.photos.DeleteImage(ctx, key)
		}
	}
}

func copyInput(src Item, imageURL string) CreateItemInput {
	groupID := src.ID
	if src.GroupID != nil {
		groupID = *src.GroupID
	}
	return CreateItemInput{
		Name:             src.Name,
		Description:      src.Description,
		Category:         src.Category,
		Brand:            src.Brand,
		Color:            src.Color,
		ColorSwatch:      src.ColorSwatch,
		Size:             src.Size,
		ImageURL:         imageURL,
		ImageLuminance:   src.ImageLuminance,
		ImageMeasured:    src.ImageLuminance != nil,
		Price:            src.Price,
		Retailer:         src.Retailer,
		SourceURL:        src.SourceURL,
		AccessoryType:    src.AccessoryType,
		OuterwearType:    src.OuterwearType,
		Formality:        src.Formality,
		Pattern:          src.Pattern,
		Materials:        src.Materials,
		WashingDetails:   src.WashingDetails,
		CareInstructions: src.CareInstructions,
		LaundryThreshold: src.LaundryThreshold,
		OutdoorLayer:     src.OutdoorLayer,
		// Seasons describe the garment, so a copy keeps them; the star is a personal pick and isn't copied.
		Seasons: src.Seasons,
		IsDraft: src.IsDraft,
		GroupID: &groupID,
	}
}

const DuplicateCheckWindow = 7 * 24 * time.Hour

func DuplicateCheckOpen(item Item, now time.Time) bool {
	return item.IsDraft || now.Sub(item.CreatedAt) < DuplicateCheckWindow
}
