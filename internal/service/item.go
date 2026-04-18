package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/store/db"
)

var (
	ErrItemNotFound = errors.New("item not found")
	ErrInvalidItem  = errors.New("invalid item data")
	ErrUnauthorized = errors.New("unauthorized access to item")
)

type ItemStore interface {
	CreateItem(ctx context.Context, params db.CreateItemParams) (db.Item, error)
	GetItem(ctx context.Context, itemID, userID uuid.UUID) (db.Item, error)
	ListItemsByUser(ctx context.Context, userID uuid.UUID) ([]db.Item, error)
	UpdateItem(ctx context.Context, params db.UpdateItemParams) (db.Item, error)
	DeleteItem(ctx context.Context, itemID, userID uuid.UUID) error
}

type ItemService struct {
	store ItemStore
}

func NewItemService(store ItemStore) *ItemService {
	return &ItemService{store: store}
}

type Item struct {
	ID          uuid.UUID `json:"id"`
	UserID      uuid.UUID `json:"user_id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Category    string    `json:"category"`
	Brand       string    `json:"brand,omitempty"`
	Color       string    `json:"color,omitempty"`
	Size        string    `json:"size,omitempty"`
	ImageURL    string    `json:"image_url,omitempty"`
}

type CreateItemInput struct {
	Name        string `json:"name" validate:"required,min=1,max=255"`
	Description string `json:"description" validate:"max=1000"`
	Category    string `json:"category" validate:"required,oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	Brand       string `json:"brand" validate:"max=100"`
	Color       string `json:"color" validate:"max=50"`
	Size        string `json:"size" validate:"max=20"`
	ImageURL    string `json:"image_url" validate:"omitempty,url"`
}

type UpdateItemInput struct {
	Name        string `json:"name" validate:"required,min=1,max=255"`
	Description string `json:"description" validate:"max=1000"`
	Category    string `json:"category" validate:"required,oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	Brand       string `json:"brand" validate:"max=100"`
	Color       string `json:"color" validate:"max=50"`
	Size        string `json:"size" validate:"max=20"`
	ImageURL    string `json:"image_url" validate:"omitempty,url"`
}

func (s *ItemService) CreateItem(ctx context.Context, userID uuid.UUID, input CreateItemInput) (Item, error) {
	if input.Name == "" {
		return Item{}, ErrInvalidItem
	}
	if input.Category == "" {
		return Item{}, ErrInvalidItem
	}

	params := db.CreateItemParams{
		UserID:      userID,
		Name:        input.Name,
		Category:    input.Category,
		Description: pgtype.Text{String: input.Description, Valid: input.Description != ""},
		Brand:       pgtype.Text{String: input.Brand, Valid: input.Brand != ""},
		Color:       pgtype.Text{String: input.Color, Valid: input.Color != ""},
		Size:        pgtype.Text{String: input.Size, Valid: input.Size != ""},
		ImageUrl:    pgtype.Text{String: input.ImageURL, Valid: input.ImageURL != ""},
	}

	item, err := s.store.CreateItem(ctx, params)
	if err != nil {
		return Item{}, fmt.Errorf("failed to create item: %w", err)
	}

	return toItem(item), nil
}

func (s *ItemService) GetItem(ctx context.Context, itemID, userID uuid.UUID) (Item, error) {
	item, err := s.store.GetItem(ctx, itemID, userID)
	if err != nil {
		return Item{}, fmt.Errorf("failed to get item: %w", err)
	}

	return toItem(item), nil
}

func (s *ItemService) ListItems(ctx context.Context, userID uuid.UUID) ([]Item, error) {
	items, err := s.store.ListItemsByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list items: %w", err)
	}

	result := make([]Item, len(items))
	for i, item := range items {
		result[i] = toItem(item)
	}

	return result, nil
}

func (s *ItemService) UpdateItem(ctx context.Context, itemID, userID uuid.UUID, input UpdateItemInput) (Item, error) {
	params := db.UpdateItemParams{
		ID:          itemID,
		UserID:      userID,
		Name:        input.Name,
		Description: pgtype.Text{String: input.Description, Valid: input.Description != ""},
		Category:    input.Category,
		Brand:       pgtype.Text{String: input.Brand, Valid: input.Brand != ""},
		Color:       pgtype.Text{String: input.Color, Valid: input.Color != ""},
		Size:        pgtype.Text{String: input.Size, Valid: input.Size != ""},
		ImageUrl:    pgtype.Text{String: input.ImageURL, Valid: input.ImageURL != ""},
	}

	item, err := s.store.UpdateItem(ctx, params)
	if err != nil {
		return Item{}, fmt.Errorf("failed to update item: %w", err)
	}

	return toItem(item), nil
}

func (s *ItemService) DeleteItem(ctx context.Context, itemID, userID uuid.UUID) error {
	err := s.store.DeleteItem(ctx, itemID, userID)
	if err != nil {
		return fmt.Errorf("failed to delete item: %w", err)
	}

	return nil
}

func toItem(item db.Item) Item {
	return Item{
		ID:          item.ID,
		UserID:      item.UserID,
		Name:        item.Name,
		Description: item.Description.String,
		Category:    item.Category,
		Brand:       item.Brand.String,
		Color:       item.Color.String,
		Size:        item.Size.String,
		ImageURL:    item.ImageUrl.String,
	}
}
