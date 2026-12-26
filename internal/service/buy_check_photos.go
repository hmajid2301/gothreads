package service

import (
	"cmp"
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service/ai"
)

const maxBuyWardrobeCovers = 3

var buyCheckDisclosure = AIDisclosure{
	Sends: []string{
		"Product details, price and size chart; wardrobe item details, wear counts and pairing estimates.",
		"Your saved sizes, body measurements and sizing notes, when available.",
		fmt.Sprintf("If available, this product’s cover and up to %d wardrobe covers for comparison.", maxBuyWardrobeCovers),
	},
	NotSent:   []string{"Wishlist reference, fit, outfit or calendar photos."},
	MaxPhotos: 1 + maxBuyWardrobeCovers,
}

type purchasePhotoFacts struct {
	Facts buyFacts
	Input ai.PurchaseInput
}

func (s *BuyCheckService) comparePhotoSimilarity(ctx context.Context, in purchasePhotoFacts) ([]uuid.UUID, bool) {
	if s.photos == nil || len(in.Input.SameCategory) == 0 {
		return nil, false
	}
	owner := identity.GetFromContext(ctx).UserID
	if owner == uuid.Nil {
		return nil, false
	}
	ctx, cancel := optionalJobPhotoContext(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return nil, false
	}
	batch := s.purchaseCover(ctx, in.Facts)
	if len(batch.photos) == 0 {
		return nil, false
	}
	items := make(map[string]Item, len(in.Facts.Items))
	for _, item := range in.Facts.Items {
		if !item.Archived && !item.IsDraft && item.UserID == owner {
			items[item.ID.String()] = item
		}
	}
	request := ai.PurchasePhotoInput{Product: ai.PurchaseProduct{Title: in.Input.Product.Title, Category: in.Input.Product.Category}}
	allowed := make(map[string]uuid.UUID)
	for _, candidate := range in.Input.SameCategory[:min(len(in.Input.SameCategory), maxBuyWardrobeCovers)] {
		item, ok := items[candidate.ID]
		if ok && batch.appendImage(ctx, storedAIPhoto{Reader: s.photos, Key: itemCoverKey(item, owner), Label: fmt.Sprintf("Wardrobe cover %s", item.ID)}) {
			request.Candidates = append(request.Candidates, candidate)
			allowed[candidate.ID] = item.ID
		}
	}
	if len(allowed) == 0 {
		return nil, false
	}
	request.Photos = batch.photos
	ids, err := s.ai.ComparePurchasePhotos(ctx, request)
	if err != nil || ids == nil {
		return nil, false
	}
	result := make([]uuid.UUID, 0, len(allowed))
	seen := make(map[string]bool)
	for _, id := range ids {
		item, ok := allowed[id]
		if !ok {
			return nil, false
		}
		if !seen[id] {
			result = append(result, item)
			seen[id] = true
		}
	}
	return result, true
}

func (s *BuyCheckService) purchaseCover(ctx context.Context, facts buyFacts) aiPhotoBatch {
	var batch aiPhotoBatch
	const label = "Chosen product cover"
	if s.linkPreviews != nil && facts.Link.HasPreviewImage {
		image, err := s.linkPreviews.GetWantLinkImage(ctx, WantLinkKey{WantID: facts.Want.ID, LinkID: facts.Link.ID})
		if err == nil && batch.appendData(image.Data, label) {
			return batch
		}
	}
	if s.productImages != nil && len(facts.Product.ImageURLs) > 0 && ctx.Err() == nil {
		data, _, err := s.productImages.FetchImage(ctx, facts.Product.ImageURLs[0])
		if err == nil {
			batch.appendData(data, label)
		}
	}
	return batch
}

func (s *BuyCheckService) embeddingSimilarity(ctx context.Context, facts buyFacts) ([]uuid.UUID, bool) {
	category := cmp.Or(facts.Want.Category, facts.Product.Category)
	if s.lookAlikes == nil || category == "" {
		return nil, false
	}
	data := s.purchaseCoverData(ctx, facts)
	if len(data) == 0 {
		return nil, false
	}
	ids, err := s.lookAlikes.SimilarToProduct(ctx, SimilarToProductInput{Image: data, Category: category})
	if err != nil {
		return nil, false
	}
	return ids, true
}

func (s *BuyCheckService) purchaseCoverData(ctx context.Context, facts buyFacts) []byte {
	if s.linkPreviews != nil && facts.Link.HasPreviewImage {
		image, err := s.linkPreviews.GetWantLinkImage(ctx, WantLinkKey{WantID: facts.Want.ID, LinkID: facts.Link.ID})
		if err == nil && len(image.Data) > 0 {
			return image.Data
		}
	}
	if s.productImages != nil && len(facts.Product.ImageURLs) > 0 && ctx.Err() == nil {
		if data, _, err := s.productImages.FetchImage(ctx, facts.Product.ImageURLs[0]); err == nil {
			return data
		}
	}
	return nil
}
