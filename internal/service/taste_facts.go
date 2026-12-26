package service

import (
	"time"

	"github.com/gofrs/uuid/v5"
)

type TasteCount struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

type TasteFacts struct {
	SwappedOutItems       []TasteCount `json:"swapped_out_items,omitempty"`
	SwappedOutColours     []TasteCount `json:"swapped_out_colours,omitempty"`
	SwappedOutFormalities []TasteCount `json:"swapped_out_formalities,omitempty"`
	SkippedOutfits        []TasteCount `json:"skipped_outfits,omitempty"`
	BestRatedOutfits      []TasteCount `json:"best_rated_outfits,omitempty"`
	DuelWinners           []TasteCount `json:"duel_winners,omitempty"`
	ColourLeanings        []TasteCount `json:"colour_leanings,omitempty"`
	FormalityLeanings     []TasteCount `json:"formality_leanings,omitempty"`
}

type TasteSignalRow struct {
	Kind      string
	ItemID    uuid.UUID
	OutfitID  uuid.UUID
	Weight    int
	CreatedAt time.Time
}

type TasteItem struct {
	ID        uuid.UUID
	Name      string
	Colour    string
	Formality string
}

type TasteOutfit struct {
	ID      uuid.UUID
	Name    string
	ItemIDs []uuid.UUID
}

type TasteSignalData struct {
	Signals []TasteSignalRow
	Items   map[uuid.UUID]TasteItem
	Outfits map[uuid.UUID]TasteOutfit
}
