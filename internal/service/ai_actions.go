package service

import (
	"context"

	"github.com/gofrs/uuid/v5"
)

type CancelAIJobInput struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	ResourceID uuid.UUID
	Kind       string
}

type AIJobCanceller interface {
	CancelAIJob(ctx context.Context, in CancelAIJobInput) error
}

type AIAction uint8

const (
	AIStyleMatches AIAction = iota + 1
	AIBuyCheck
	AIOutfitRate
	AIItemFit
	AIOutfitName
	AIOutfitSuggest
	AIOutfitGapsRank
	AICalendarFill
	AIHomeSurprise
	AIStylistChat
	AITasteRefresh
	AITripSuggest
	aiActionEnd
)

type AIDisclosure struct {
	Summary   string
	Sends     []string
	NotSent   []string
	MaxPhotos int
	Local     bool
}

var AIActions = map[AIAction]AIDisclosure{
	AIStyleMatches:   styleMatchesDisclosure,
	AIBuyCheck:       buyCheckDisclosure,
	AIOutfitRate:     outfitRateDisclosure,
	AIItemFit:        itemFitDisclosure,
	AIOutfitName:     outfitNameDisclosure,
	AIOutfitSuggest:  outfitSuggestDisclosure,
	AIOutfitGapsRank: outfitGapsDisclosure,
	AICalendarFill:   localOutfitDisclosure,
	AIHomeSurprise:   localOutfitDisclosure,
	AIStylistChat:    stylistChatDisclosure,
	AITasteRefresh:   tasteRefreshDisclosure,
	AITripSuggest:    tripSuggestDisclosure,
}
