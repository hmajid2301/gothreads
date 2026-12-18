package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/disintegration/imaging"
	"github.com/gofrs/uuid/v5"
)

const (
	wishlistPreviewTimeout = 8 * time.Second
	wishlistListingTimeout = 4 * time.Second
	wishlistPreviewSize    = 320
	wishlistPreviewBytes   = 256 << 10
	wishlistPreviewPixels  = 16_000_000
)

var ErrWantPreviewUnavailable = errors.New("wishlist preview unavailable")

func (s *WishlistService) AddLinks(ctx context.Context, in AddWantLinksInput) error {
	links, err := s.store.AddWantLinks(ctx, in)
	if err != nil {
		return fmt.Errorf("failed to save wishlist candidates: %w", err)
	}
	s.previewLinks(ctx, in.WantID, links)
	return nil
}

func (s *WishlistService) RefreshLink(ctx context.Context, key WantLinkKey) error {
	link, err := s.store.GetWantLink(ctx, key)
	if err != nil {
		return fmt.Errorf("failed to resolve wishlist link: %w", err)
	}
	fetchCtx, cancel := context.WithTimeout(ctx, wishlistPreviewTimeout)
	defer cancel()
	preview := s.loadLinkPreview(fetchCtx, SetWantLinkPreviewInput{Key: key, URL: link.URL})
	if !hasWishlistPreview(preview) {
		return ErrWantPreviewUnavailable
	}
	return s.store.SetWantLinkPreview(ctx, preview)
}

func (s *WishlistService) previewLinks(ctx context.Context, wantID uuid.UUID, links []WantLink) {
	if len(links) == 0 || s.reader == nil {
		return
	}
	fetchCtx, cancel := context.WithTimeout(ctx, wishlistPreviewTimeout)
	defer cancel()
	previews := make([]SetWantLinkPreviewInput, len(links))
	jobs := make(chan int, len(links))
	for i := range links {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	for range min(4, len(links)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if fetchCtx.Err() != nil {
					return
				}
				link := links[i]
				key := WantLinkKey{WantID: wantID, LinkID: link.ID}
				listingCtx, done := context.WithTimeout(fetchCtx, wishlistListingTimeout)
				previews[i] = s.loadLinkPreview(listingCtx, SetWantLinkPreviewInput{Key: key, URL: link.URL})
				done()
			}
		}()
	}
	wg.Wait()
	for i, preview := range previews {
		if !hasWishlistPreview(preview) {
			continue
		}
		if err := s.store.SetWantLinkPreview(ctx, preview); err != nil {
			s.logger.WarnContext(ctx, "failed to save wishlist preview", slog.String("link_id", preview.Key.LinkID.String()), slog.Any("error", err))
			continue
		}
		links[i].Title, links[i].Price = preview.Title, preview.Price
		if links[i].Brand == "" {
			links[i].Brand = preview.Brand
		}
		links[i].HasPreviewImage = preview.Image != nil
		if preview.Price != nil {
			now := time.Now()
			links[i].CheckedAt = &now
		}
	}
}

func (s *WishlistService) loadLinkPreview(ctx context.Context, preview SetWantLinkPreviewInput) SetWantLinkPreviewInput {
	if s.reader == nil {
		return preview
	}
	details, err := s.reader.Scrape(ctx, preview.URL)
	if err != nil {
		return preview
	}
	preview.Title = strings.TrimSpace(details.Title)
	if title := []rune(preview.Title); len(title) > 160 {
		preview.Title = string(title[:160])
	}
	preview.Brand = truncateRunes(strings.TrimSpace(details.Brand), 100)
	preview.Price = details.Price
	if s.images != nil && len(details.ImageURLs) > 0 {
		data, _, err := s.images.FetchImage(ctx, details.ImageURLs[0])
		if err == nil {
			preview.Image = wishlistThumbnail(data)
		}
	}
	return preview
}

func hasWishlistPreview(preview SetWantLinkPreviewInput) bool {
	return preview.Title != "" || preview.Brand != "" || preview.Image != nil || preview.Price != nil
}

func wishlistThumbnail(data []byte) *WantLinkImage {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > wishlistPreviewPixels/cfg.Height {
		return nil
	}
	img, err := imaging.Decode(bytes.NewReader(data), imaging.AutoOrientation(true))
	if err != nil {
		return nil
	}
	var buf bytes.Buffer
	img = imaging.Fit(img, wishlistPreviewSize, wishlistPreviewSize, imaging.Box)
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 82}); err != nil || buf.Len() > wishlistPreviewBytes {
		return nil
	}
	return &WantLinkImage{Data: buf.Bytes(), ContentType: "image/jpeg"}
}
