package service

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
	aiActionEnd
)

type AIDisclosure struct {
	Sends     []string
	NotSent   []string
	MaxPhotos int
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
}
