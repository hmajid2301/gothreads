package seed

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/identity"
	"gothreads/internal/store/db"
)

func LoadItems(ctx context.Context, pool *pgxpool.Pool, photos PhotoStore, userID uuid.UUID, keys ...string) (map[string]uuid.UUID, error) {
	if photos == nil {
		return nil, fmt.Errorf("failed to load seed items: photo store is nil")
	}
	if err := Validate(); err != nil {
		return nil, fmt.Errorf("failed to validate seed dataset: %w", err)
	}
	items, err := resolveItems(keys...)
	if err != nil {
		return nil, fmt.Errorf("failed to load seed items: %w", err)
	}
	images, err := loadImages(items)
	if err != nil {
		return nil, fmt.Errorf("failed to load seed images: %w", err)
	}
	ctx = identity.SetInContext(ctx, identity.User{UserID: userID, IsAuthenticated: true})
	itemIDs, err := insertItems(ctx, insertItemsInput{
		Queries: db.New(pool),
		Photos:  photos,
		UserID:  userID,
		Images:  images,
		Seeds:   items,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load seed items: %w", err)
	}
	return itemIDs, nil
}

func LoadOutfits(ctx context.Context, pool *pgxpool.Pool, photos PhotoStore, userID uuid.UUID, keys ...string) (map[string]uuid.UUID, error) {
	if photos == nil {
		return nil, fmt.Errorf("failed to load seed outfits: photo store is nil")
	}
	if err := Validate(); err != nil {
		return nil, fmt.Errorf("failed to validate seed dataset: %w", err)
	}
	outfits, err := resolveOutfits(keys...)
	if err != nil {
		return nil, fmt.Errorf("failed to load seed outfits: %w", err)
	}
	itemKeys := make([]string, 0)
	seen := make(map[string]bool)
	for _, outfit := range outfits {
		for _, key := range outfit.ItemKeys {
			if seen[key] {
				continue
			}
			seen[key] = true
			itemKeys = append(itemKeys, key)
		}
	}
	ctx = identity.SetInContext(ctx, identity.User{UserID: userID, IsAuthenticated: true})
	queries := db.New(pool)
	itemIDs := map[string]uuid.UUID{}
	if len(itemKeys) > 0 {
		items, err := resolveItems(itemKeys...)
		if err != nil {
			return nil, fmt.Errorf("failed to load seed outfits: %w", err)
		}
		images, err := loadImages(items)
		if err != nil {
			return nil, fmt.Errorf("failed to load seed images: %w", err)
		}
		itemIDs, err = insertItems(ctx, insertItemsInput{
			Queries: queries,
			Photos:  photos,
			UserID:  userID,
			Images:  images,
			Seeds:   items,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to load seed outfits: %w", err)
		}
	}
	outfitIDs, err := insertOutfits(ctx, insertOutfitsInput{
		Queries: queries,
		UserID:  userID,
		ItemIDs: itemIDs,
		Seeds:   outfits,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load seed outfits: %w", err)
	}
	return outfitIDs, nil
}
