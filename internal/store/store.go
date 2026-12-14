package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type ItemStore struct {
	queries *db.Queries
}

func NewItemStore(queries *db.Queries) *ItemStore {
	return &ItemStore{queries: queries}
}

func (s *ItemStore) CreateItem(ctx context.Context, userID uuid.UUID, input service.CreateItemInput) (service.Item, error) {
	materials, err := marshalMaterials(input.Materials)
	if err != nil {
		return service.Item{}, err
	}
	item, err := s.queries.CreateItem(ctx, db.CreateItemParams{
		UserID:      userID,
		Name:        input.Name,
		Description: firstNonEmptyPtr(input.Description),
		Category:    input.Category,
		Brand:       firstNonEmptyPtr(input.Brand),
		Color:       firstNonEmptyPtr(input.Color),
		Size:        firstNonEmptyPtr(input.Size),
		ImageUrl:    firstNonEmptyPtr(input.ImageURL),
		PriceMinor:  priceMinorPtr(input.Price),
		Currency:    currencyPtr(input.Price),
		SourceUrl:   firstNonEmptyPtr(input.SourceURL),
		AccessoryType: firstNonEmptyPtr(input.AccessoryType),
		Materials:     materials,
		WashingDetails: firstNonEmptyPtr(input.WashingDetails),
		LaundryThreshold: int32Ptr(input.LaundryThreshold),
		OutdoorLayer:     input.OutdoorLayer,
		Seasons:          service.NormalizeSeasons(input.Seasons),
		IsDraft:          input.IsDraft,
	})
	if err != nil {
		return service.Item{}, err
	}
	return toItem(item), nil
}

func (s *ItemStore) GetItem(ctx context.Context, itemID uuid.UUID) (service.Item, error) {
	row, err := s.queries.GetItem(ctx, itemID)
	if err != nil {
		return service.Item{}, mapNotFound(err)
	}
	item := toItemWithThreshold(row.Item, row.LaundryThreshold)
	photos, err := s.listItemPhotos(ctx, itemID)
	if err != nil {
		return service.Item{}, err
	}
	item.Photos = photos
	return item, nil
}

func (s *ItemStore) ListItems(ctx context.Context) ([]service.Item, error) {
	return s.listItems(ctx, false)
}

func (s *ItemStore) ListArchivedItems(ctx context.Context) ([]service.Item, error) {
	return s.listItems(ctx, true)
}

func (s *ItemStore) listItems(ctx context.Context, archived bool) ([]service.Item, error) {
	rows, err := s.queries.ListItems(ctx, archived)
	if err != nil {
		return nil, err
	}
	items := make([]service.Item, len(rows))
	for i, row := range rows {
		items[i] = toItemWithThreshold(row.Item, row.LaundryThreshold)
	}
	return items, nil
}

func (s *ItemStore) UpdateItem(ctx context.Context, itemID uuid.UUID, input service.UpdateItemInput) (service.Item, error) {
	materials, err := marshalMaterials(input.Materials)
	if err != nil {
		return service.Item{}, err
	}
	item, err := s.queries.UpdateItem(ctx, db.UpdateItemParams{
		ID:          itemID,
		Name:        input.Name,
		Description: firstNonEmptyPtr(input.Description),
		Category:    input.Category,
		Brand:       firstNonEmptyPtr(input.Brand),
		Color:       firstNonEmptyPtr(input.Color),
		Size:        firstNonEmptyPtr(input.Size),
		ImageUrl:    firstNonEmptyPtr(input.ImageURL),
		PriceMinor:  priceMinorPtr(input.Price),
		Currency:    currencyPtr(input.Price),
		SourceUrl:   firstNonEmptyPtr(input.SourceURL),
		AccessoryType: firstNonEmptyPtr(input.AccessoryType),
		Materials:     materials,
		WashingDetails: firstNonEmptyPtr(input.WashingDetails),
		AcquiredOn:     dateFromPtr(input.AcquiredOn),
		LaundryThreshold: int32Ptr(input.LaundryThreshold),
		OutdoorLayer:     input.OutdoorLayer,
		Seasons:          service.NormalizeSeasons(input.Seasons),
	})
	if err != nil {
		return service.Item{}, mapNotFound(err)
	}
	return toItem(item), nil
}

func (s *ItemStore) ListMaterialNames(ctx context.Context) ([]string, error) {
	names, err := s.queries.ListMaterialNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list material names: %w", err)
	}
	return names, nil
}

func (s *ItemStore) SetItemImage(ctx context.Context, itemID uuid.UUID, imageURL string) (string, error) {
	old, err := s.queries.SetItemImage(ctx, db.SetItemImageParams{ID: itemID, ImageUrl: imageURL})
	if err != nil {
		return "", fmt.Errorf("failed to set item image: %w", mapNotFound(err))
	}
	return ptrToString(old), nil
}

func (s *ItemStore) SetItemArchived(ctx context.Context, itemID uuid.UUID, archived bool) (service.Item, error) {
	item, err := s.queries.SetItemArchived(ctx, db.SetItemArchivedParams{ID: itemID, Archived: archived})
	if err != nil {
		return service.Item{}, fmt.Errorf("failed to set item archived: %w", mapNotFound(err))
	}
	return toItem(item), nil
}

func (s *ItemStore) SetItemFavourite(ctx context.Context, itemID uuid.UUID, favourite bool) (service.Item, error) {
	item, err := s.queries.SetItemFavourite(ctx, db.SetItemFavouriteParams{ID: itemID, Favourite: favourite})
	if err != nil {
		return service.Item{}, fmt.Errorf("failed to set item favourite: %w", mapNotFound(err))
	}
	return toItem(item), nil
}

func (s *ItemStore) SetItemDraft(ctx context.Context, itemID uuid.UUID, draft bool) (service.Item, error) {
	item, err := s.queries.SetItemDraft(ctx, db.SetItemDraftParams{ID: itemID, IsDraft: draft})
	if err != nil {
		return service.Item{}, fmt.Errorf("failed to set item draft: %w", mapNotFound(err))
	}
	return toItem(item), nil
}

func (s *ItemStore) SetItemCareAI(ctx context.Context, itemID uuid.UUID, care string) error {
	n, err := s.queries.SetItemCareAI(ctx, db.SetItemCareAIParams{ID: itemID, CareAi: firstNonEmptyPtr(care)})
	if err != nil {
		return fmt.Errorf("failed to set item care ai: %w", err)
	}
	if n == 0 {
		return service.ErrNotFound
	}
	return nil
}

func (s *ItemStore) DeleteItem(ctx context.Context, itemID uuid.UUID) error {
	return s.queries.DeleteItem(ctx, itemID)
}

type UserStore struct {
	queries *db.Queries
}

func NewUserStore(queries *db.Queries) *UserStore {
	return &UserStore{queries: queries}
}

func (s *UserStore) GetUserByOAuthSub(ctx context.Context, oauthSubject string) (service.User, error) {
	user, err := s.queries.GetUserByOAuthSub(ctx, &oauthSubject)
	if err != nil {
		return service.User{}, mapNotFound(err)
	}
	return toUser(user), nil
}

func (s *UserStore) GetUserByEmail(ctx context.Context, email string) (service.User, error) {
	user, err := s.queries.GetUserByEmail(ctx, email)
	if err != nil {
		return service.User{}, mapNotFound(err)
	}
	return toUser(user), nil
}

func (s *UserStore) UpsertUser(ctx context.Context, email, name, oauthSubject string) (service.User, error) {
	user, err := s.queries.UpsertUser(ctx, db.UpsertUserParams{
		Email:         email,
		Name:          name,
		OauthSubject:  &oauthSubject,
		OauthProvider: toPtr("authentik"),
		IsApproved:    true,
		IsAdmin:       false,
	})
	if err != nil {
		return service.User{}, err
	}
	return toUser(user), nil
}
