package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/store/db"
)

const MaxItemPhotos = 8

var ErrItemPhotoLimit = errors.New("item photo limit reached")

type ItemPhoto struct {
	ID        uuid.UUID
	ImageURL  string
	CreatedAt time.Time
}

type CreateItemPhotoParams struct {
	ItemID    uuid.UUID
	ImageURL  string
	UploadKey string
	MaxPhotos int
}

type AddItemPhotoInput struct {
	UserID    uuid.UUID
	ItemID    uuid.UUID
	ImageData []byte
}

func (s *ItemService) AddItemPhoto(ctx context.Context, input AddItemPhotoInput) (ItemPhoto, error) {
	item, err := s.GetItem(ctx, input.ItemID)
	if err != nil {
		return ItemPhoto{}, err
	}
	if len(item.Photos) >= MaxItemPhotos {
		return ItemPhoto{}, ErrItemPhotoLimit
	}

	processed, err := imageprocessing.ProcessImage(input.ImageData)
	if err != nil {
		return ItemPhoto{}, fmt.Errorf("failed to process item photo: %w", err)
	}

	key, imageData, contentType := "", processed, ""
	if clean, err := s.rembg.RemoveBackground(ctx, processed); err == nil {
		key = fmt.Sprintf("items/%s/photos/%s/%s.png", input.UserID.String(), input.ItemID.String(), uuid.Must(uuid.NewV7()).String())
		imageData, contentType = clean, "image/png"
	} else {
		media := imageprocessing.DetectMedia(processed)
		key = fmt.Sprintf("items/%s/photos/%s/%s%s", input.UserID.String(), input.ItemID.String(), uuid.Must(uuid.NewV7()).String(), media.Extension)
		contentType = media.ContentType
	}

	if err := s.putUploadCandidate(ctx, candidateImage{userID: input.UserID, key: key, data: imageData, contentType: contentType, itemEdit: true}); err != nil {
		return ItemPhoto{}, fmt.Errorf("failed to upload item photo: %w", err)
	}

	photo, err := s.transactions.CreateItemPhoto(ctx, CreateItemPhotoParams{ItemID: input.ItemID, UploadKey: key, MaxPhotos: MaxItemPhotos})
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ItemPhoto{}, ErrItemPhotoLimit
		}
		return ItemPhoto{}, fmt.Errorf("failed to save item photo: %w", err)
	}
	if item.ImageURL == "" {
		if err := s.SetItemPhotoAsCover(ctx, input.ItemID, photo.ID); err != nil {
			return ItemPhoto{}, err
		}
	}
	return photo, nil
}

type DeleteItemPhotoInput struct {
	ItemID, PhotoID uuid.UUID
}

func (s *ItemService) DeleteItemPhoto(ctx context.Context, itemID, photoID uuid.UUID) error {
	if err := s.transactions.DeleteItemPhoto(ctx, DeleteItemPhotoInput{ItemID: itemID, PhotoID: photoID}); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrItemNotFound
		}
		return fmt.Errorf("failed to delete item photo: %w", err)
	}
	return nil
}

func (s *ItemService) SetItemPhotoAsCover(ctx context.Context, itemID, photoID uuid.UUID) error {
	if _, err := s.queries.SwapItemPhotoWithCover(ctx, db.SwapItemPhotoWithCoverParams{ItemID: itemID, ID: photoID}); err != nil {
		if isRowNotFound(err) {
			return ErrItemNotFound
		}
		return fmt.Errorf("failed to set item photo as cover: %w", err)
	}
	s.queueEmbed(ctx, itemID)
	return nil
}
