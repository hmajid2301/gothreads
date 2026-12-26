package ogcard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"time"

	"github.com/disintegration/imaging"
	"github.com/gofrs/uuid/v5"
	_ "golang.org/x/image/webp"
	"golang.org/x/sync/singleflight"

	"gothreads/internal/service"
	"gothreads/internal/service/imageprocessing"
)

const (
	maxSourcePixels = 40_000_000
	defaultRenders  = 2
	renderTimeout   = 30 * time.Second
	maxArtSide      = 1200
)

type ImageStore interface {
	GetImage(ctx context.Context, key string) ([]byte, string, error)
	PutImage(ctx context.Context, key string, data []byte, contentType string) error
	DeletePrefix(ctx context.Context, prefix string) (int, error)
}

type Service struct {
	logger   *slog.Logger
	store    ImageStore
	renderer *Renderer
	flight   singleflight.Group
	renders  chan struct{}
}

type NewServiceInput struct {
	Logger     *slog.Logger
	Store      ImageStore
	Renderer   *Renderer
	MaxRenders int
}

func NewService(in NewServiceInput) *Service {
	renders := in.MaxRenders
	if renders <= 0 {
		renders = defaultRenders
	}
	return &Service{logger: in.Logger, store: in.Store, renderer: in.Renderer, renders: make(chan struct{}, renders)}
}

type PNGInput struct {
	OwnerID  uuid.UUID
	OutfitID uuid.UUID
	Card     Card
}

type PNG struct {
	Data []byte
	// Degraded is set when a stored photo could not be read; the render is not cached and must not be.
	Degraded bool
}

func Key(in PNGInput) string {
	return fmt.Sprintf("og/%s/%s/%s.png", in.OwnerID, in.OutfitID, in.Card.Version())
}

func (s *Service) PurgeOwner(ctx context.Context, ownerID uuid.UUID) error {
	if _, err := s.store.DeletePrefix(ctx, fmt.Sprintf("og/%s/", ownerID)); err != nil {
		return fmt.Errorf("failed to purge og cards for %s: %w", ownerID, err)
	}
	return nil
}

func (s *Service) PNG(ctx context.Context, in PNGInput) (PNG, error) {
	key := Key(in)
	// Concurrent unfurls of one link share a single render that outlives any one client's request.
	res, err, _ := s.flight.Do(key, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), renderTimeout)
		defer cancel()
		return s.render(ctx, key, in)
	})
	if err != nil {
		return PNG{}, err
	}
	return res.(PNG), nil
}

func (s *Service) render(ctx context.Context, key string, in PNGInput) (PNG, error) {
	data, _, err := s.store.GetImage(ctx, key)
	if err == nil {
		return PNG{Data: data}, nil
	}
	if !errors.Is(err, service.ErrNotFound) {
		s.logger.WarnContext(ctx, "failed to read cached og card", slog.String("key", key), slog.Any("error", err))
	}

	select {
	case s.renders <- struct{}{}:
		defer func() { <-s.renders }()
	case <-ctx.Done():
		return PNG{}, fmt.Errorf("failed to wait for og card render slot: %w", ctx.Err())
	}

	art, degraded := s.art(ctx, in.Card)
	data, err = Encode(s.renderer.Render(in.Card, art))
	if err != nil {
		return PNG{}, fmt.Errorf("failed to render og card for outfit %s: %w", in.OutfitID, err)
	}
	if degraded {
		return PNG{Data: data, Degraded: true}, nil
	}
	if err := s.store.PutImage(ctx, key, data, "image/png"); err != nil {
		s.logger.WarnContext(ctx, "failed to cache og card", slog.String("key", key), slog.Any("error", err))
	}
	return PNG{Data: data}, nil
}

func (s *Service) art(ctx context.Context, card Card) (Art, bool) {
	degraded := false
	if card.HeroKey != "" {
		hero, ok := s.firstOf(ctx, &degraded, imageprocessing.ThumbnailKey(card.HeroKey, imageprocessing.ThumbnailWidth), card.HeroKey)
		if ok {
			return Art{Hero: hero}, degraded
		}
	}
	var art Art
	for _, piece := range card.Pieces {
		var img image.Image
		if piece.ImageKey != "" {
			img, _ = s.firstOf(ctx, &degraded, imageprocessing.ThumbnailKey(piece.ImageKey, imageprocessing.ThumbnailWidth), piece.ImageKey)
		}
		art.Pieces = append(art.Pieces, img)
	}
	return art, degraded
}

func (s *Service) firstOf(ctx context.Context, degraded *bool, keys ...string) (image.Image, bool) {
	for _, key := range keys {
		img, err := s.load(ctx, key)
		if err != nil {
			*degraded = true
			s.logger.WarnContext(ctx, "failed to read og card image", slog.String("key", key), slog.Any("error", err))
			return nil, false
		}
		if img != nil {
			return img, true
		}
	}
	return nil, false
}

// load returns a nil image for anything that will stay missing (absent, undecodable or oversized)
// and an error only for storage failures that may recover.
func (s *Service) load(ctx context.Context, key string) (image.Image, error) {
	data, _, err := s.store.GetImage(ctx, key)
	if errors.Is(err, service.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		s.logger.WarnContext(ctx, "failed to decode og card image", slog.String("key", key), slog.Any("error", err))
		return nil, nil
	}
	if cfg.Width*cfg.Height > maxSourcePixels {
		s.logger.WarnContext(ctx, "skipped oversized og card image", slog.String("key", key), slog.Int("width", cfg.Width), slog.Int("height", cfg.Height))
		return nil, nil
	}
	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		s.logger.WarnContext(ctx, "failed to decode og card image", slog.String("key", key), slog.Any("error", err))
		return nil, nil
	}
	if b := img.Bounds(); b.Dx() > maxArtSide || b.Dy() > maxArtSide {
		img = imaging.Fit(img, maxArtSide, maxArtSide, imaging.Lanczos)
	}
	return img, nil
}
