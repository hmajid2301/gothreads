package service

import (
	"bytes"
	"cmp"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

type PackingRow struct {
	Piece TripPiece
	Uses  int
	Days  []time.Time
}

type Packing struct {
	Rows                      []PackingRow
	CategoryCounts            map[string]int
	ToPack, Packed, Worn      int
	Shoes, ShoesWorn, ShoeCap int
	OverShoeCap               bool
}

func BuildPacking(trip Trip) Packing {
	uses := make(map[uuid.UUID]int)
	daysByItem := make(map[uuid.UUID][]time.Time)
	for _, day := range trip.Days {
		seen := make(map[uuid.UUID]bool, len(day.ItemIDs))
		for _, id := range day.ItemIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			uses[id]++
			daysByItem[id] = append(daysByItem[id], day.Date)
		}
	}
	packing := Packing{CategoryCounts: make(map[string]int), ShoeCap: trip.Settings.EffectiveShoeCap()}
	for _, piece := range trip.Pieces {
		n := uses[piece.Item.ID]
		if n == 0 && !piece.Extra {
			continue
		}
		packing.Rows = append(packing.Rows, PackingRow{Piece: piece, Uses: n, Days: daysByItem[piece.Item.ID]})
		packing.CategoryCounts[piece.Item.Category]++
		if piece.Item.Category == "Shoes" {
			packing.Shoes++
			if piece.Worn {
				packing.ShoesWorn++
			}
		}
		switch {
		case piece.Worn:
			packing.Worn++
		case piece.Packed:
			packing.Packed++
		default:
			packing.ToPack++
		}
	}
	packing.OverShoeCap = packing.Shoes > packing.ShoeCap
	slices.SortFunc(packing.Rows, func(a, b PackingRow) int {
		item, other := a.Piece.Item, b.Piece.Item
		return cmp.Or(cmp.Compare(item.Category, other.Category), cmp.Compare(item.Name, other.Name), bytes.Compare(item.ID[:], other.ID[:]))
	})
	return packing
}
