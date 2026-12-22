package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/carelabel"
)

var (
	ErrCareIconsNoSource = errors.New("no care notes or label photo to read")
	ErrCareIconsNotFound = errors.New("no care instructions found")
)

type SuggestCareIconsInput struct {
	ItemID uuid.UUID
	Notes  string
	Photo  string
}

func (s *ItemService) SuggestCareIcons(ctx context.Context, in SuggestCareIconsInput) ([]carelabel.Instruction, error) {
	notes := strings.TrimSpace(in.Notes)
	if notes == "" && in.Photo == "" {
		return nil, ErrCareIconsNoSource
	}
	item, err := s.GetItem(ctx, in.ItemID)
	if err != nil {
		return nil, err
	}
	if s.care == nil {
		return nil, ErrCareUnavailable
	}

	materials := make([]string, len(item.Materials))
	for i, m := range item.Materials {
		materials[i] = m.String()
	}
	req := ai.CareIconsInput{Item: ai.CareItem{Name: item.Name, Category: item.Category, Materials: materials}, Notes: notes}

	visionCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if in.Photo != "" {
		key, err := carePhotoKey(item, carePhotoChoice{Owner: identity.GetFromContext(ctx).UserID, Photo: in.Photo})
		if err != nil {
			return nil, err
		}
		var batch aiPhotoBatch
		if !batch.appendImage(visionCtx, storedAIPhoto{Reader: s.photos, Key: key, Label: "Selected care label photo"}) {
			return nil, fmt.Errorf("failed to read care label photo: %w", ErrCareUnavailable)
		}
		req.Notes = ""
		req.Photo = &batch.photos[0]
	}

	rows, err := s.care.ReadCareIcons(visionCtx, req)
	switch {
	case errors.Is(err, ai.ErrNoCareInstructions):
		return nil, ErrCareIconsNotFound
	case err != nil:
		return nil, fmt.Errorf("failed to suggest care icons: %w: %w", ErrCareUnavailable, err)
	}
	return rows, nil
}
