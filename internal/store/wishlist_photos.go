package store

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func (s *WishlistStore) SetWantLinkBrand(ctx context.Context, in service.SetWantLinkBrandInput) error {
	count, err := s.queries.SetWantLinkBrand(ctx, db.SetWantLinkBrandParams{WantID: in.Key.WantID, LinkID: in.Key.LinkID, Brand: in.Brand})
	if err != nil {
		return fmt.Errorf("failed to set wishlist listing brand: %w", err)
	}
	if count == 0 {
		return service.ErrNotFound
	}
	return nil
}

func (s *WishlistStore) AddWantPhoto(ctx context.Context, in service.AddWantPhotoInput) (uuid.UUID, error) {
	id, err := s.queries.AddWantPhoto(ctx, db.AddWantPhotoParams{
		WantID: in.WantID, LinkID: wishlistPhotoLink(in.LinkID), Data: in.Image.Data, ContentType: in.Image.ContentType,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to add wishlist photo: %w", mapNotFound(err))
	}
	return id, nil
}

func (s *WishlistStore) GetWantPhoto(ctx context.Context, key service.WantPhotoKey) (service.WantLinkImage, error) {
	photo, err := s.queries.GetWantPhoto(ctx, db.GetWantPhotoParams{WantID: key.WantID, LinkID: wishlistPhotoLink(key.LinkID), PhotoID: key.PhotoID})
	if err != nil {
		return service.WantLinkImage{}, fmt.Errorf("failed to get wishlist photo: %w", mapNotFound(err))
	}
	return service.WantLinkImage{Data: photo.Data, ContentType: photo.ContentType}, nil
}

func (s *WishlistStore) RemoveWantPhoto(ctx context.Context, key service.WantPhotoKey) error {
	count, err := s.queries.RemoveWantPhoto(ctx, db.RemoveWantPhotoParams{WantID: key.WantID, LinkID: wishlistPhotoLink(key.LinkID), PhotoID: key.PhotoID})
	if err != nil {
		return fmt.Errorf("failed to remove wishlist photo: %w", err)
	}
	if count == 0 {
		return service.ErrNotFound
	}
	return nil
}

func wishlistPhotoLink(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func appendWantPhoto(want *service.Want, photo db.ListWantPhotosRow) {
	if !photo.LinkID.Valid {
		want.PhotoIDs = append(want.PhotoIDs, photo.ID)
		return
	}
	for i := range want.Links {
		if want.Links[i].ID == photo.LinkID.UUID {
			want.Links[i].PhotoIDs = append(want.Links[i].PhotoIDs, photo.ID)
			return
		}
	}
}
