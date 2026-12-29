package service

import (
	"cmp"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

type SwapCandidate struct {
	Item     Item
	LastWorn time.Time
	Rain     bool
	WashDue  bool
	rainShy  bool
	indoor   bool
}

type SwapCandidatesInput struct {
	Piece        Item
	Items        []Item
	Outfit       []Item
	LastWorn     map[uuid.UUID]time.Time
	PrecipChance int
	OutdoorFirst bool
}

func SwapCandidates(in SwapCandidatesInput) []SwapCandidate {
	worn := make(map[uuid.UUID]bool, len(in.Outfit)+1)
	worn[in.Piece.ID] = true
	for _, item := range in.Outfit {
		worn[item.ID] = true
	}
	rainy := in.PrecipChance >= rainPrecipThreshold

	var out []SwapCandidate
	for _, item := range in.Items {
		if worn[item.ID] || item.InWash || item.AtRepair || item.IsDraft || !sameKind(in.Piece, item) {
			continue
		}
		out = append(out, SwapCandidate{
			Item: item, LastWorn: in.LastWorn[item.ID], Rain: rainy && goodForRain(item),
			WashDue: item.Laundry.AtLimit(), rainShy: rainy && RainShy(item), indoor: in.OutdoorFirst && !IsOutdoorLayer(item),
		})
	}
	slices.SortStableFunc(out, func(a, b SwapCandidate) int {
		if c := cmp.Compare(a.penalty(), b.penalty()); c != 0 {
			return c
		}
		if a.indoor != b.indoor {
			return cmp.Compare(boolRank(a.indoor), boolRank(b.indoor))
		}
		switch {
		case a.Rain && !b.Rain:
			return -1
		case b.Rain && !a.Rain:
			return 1
		}
		return a.LastWorn.Compare(b.LastWorn)
	})
	return out
}

func (c SwapCandidate) penalty() int {
	p := 0
	if c.WashDue {
		p += 2
	}
	if c.rainShy {
		p++
	}
	return p
}

func sameKind(piece, item Item) bool {
	if item.Category != piece.Category {
		return false
	}
	if piece.OuterwearType != "" && item.OuterwearType != piece.OuterwearType {
		return false
	}
	return piece.AccessoryType == "" || item.AccessoryType == piece.AccessoryType
}

func goodForRain(item Item) bool {
	return item.Category == "Outerwear" || isBoots(item)
}

type SwapItemIDsInput struct {
	Items []Item
	From  uuid.UUID
	To    uuid.UUID
}

func SwapItemIDs(in SwapItemIDsInput) []uuid.UUID {
	ids := make([]uuid.UUID, len(in.Items))
	for i, item := range in.Items {
		ids[i] = item.ID
		if item.ID == in.From {
			ids[i] = in.To
		}
	}
	return ids
}

func AddItemIDs(items []Item, id uuid.UUID) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(items)+1)
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return append(ids, id)
}
