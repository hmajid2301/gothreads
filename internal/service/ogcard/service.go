package ogcard

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"log/slog"

	"github.com/disintegration/imaging"
	"github.com/gofrs/uuid/v5"
	_ "golang.org/x/image/webp"

	"gothreads/internal/service/imageprocessing"
)

type ImageStore interface {
	GetImage(ctx context.Context, key string) ([]byte, string, error)
	PutImage(ctx context.Context, key string, data []byte, contentType string) error
}

type Service struct {
	logger   *slog.Logger
	store    ImageStore
	renderer *Renderer
}

type NewServiceInput struct {
	Logger   *slog.Logger
	Store    ImageStore
	Renderer *Renderer
}

func NewService(in NewServiceInput) *Service {
	return &Service{logger: in.Logger, store: in.Store, renderer: in.Renderer}
}

type PNGInput struct {
	OwnerID  uuid.UUID
	OutfitID uuid.UUID
	Card     Card
}

func Key(in PNGInput) string {
	return fmt.Sprintf("og/%s/%s/%s.png", in.OwnerID, in.OutfitID, in.Card.Version())
}

func (s *Service) PNG(ctx context.Context, in PNGInput) ([]byte, error) {
	key := Key(in)
	if data, _, err := s.store.GetImage(ctx, key); err == nil {
		return data, nil
	}

	data, err := Encode(s.renderer.Render(in.Card, s.art(ctx, in.Card)))
	if err != nil {
		return nil, fmt.Errorf("failed to render og card for outfit %s: %w", in.OutfitID, err)
	}
	if err := s.store.PutImage(ctx, key, data, "image/png"); err != nil {
		s.logger.WarnContext(ctx, "failed to cache og card", slog.String("key", key), slog.Any("error", err))
	}
	return data, nil
}

func (s *Service) art(ctx context.Context, card Card) Art {
	if card.HeroKey != "" {
		if hero, ok := s.load(ctx, card.HeroKey); ok {
			return Art{Hero: hero}
		}
	}
	var art Art
	for _, piece := range card.Pieces {
		var img image.Image
		if piece.ImageKey != "" {
			if thumb, ok := s.load(ctx, imageprocessing.ThumbnailKey(piece.ImageKey, imageprocessing.ThumbnailWidth)); ok {
				img = thumb
			} else if full, ok := s.load(ctx, piece.ImageKey); ok {
				img = full
			}
		}
		art.Pieces = append(art.Pieces, img)
	}
	return art
}

func (s *Service) load(ctx context.Context, key string) (image.Image, bool) {
	data, _, err := s.store.GetImage(ctx, key)
	if err != nil {
		return nil, false
	}
	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		s.logger.WarnContext(ctx, "failed to decode og card image", slog.String("key", key), slog.Any("error", err))
		return nil, false
	}
	return img, true
}
