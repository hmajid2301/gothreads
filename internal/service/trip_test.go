package service

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"
)

func TestUnitTripPacking(t *testing.T) {
	t.Parallel()

	trainers := TripPiece{Item: Item{ID: uuid.FromStringOrNil("00000000-0000-0000-0000-000000000001"), Name: "Trainers", Category: "Shoes"}, Worn: true}
	loafers := TripPiece{Item: Item{ID: uuid.FromStringOrNil("00000000-0000-0000-0000-000000000002"), Name: "Loafers", Category: "Shoes"}}
	sandals := TripPiece{Item: Item{ID: uuid.FromStringOrNil("00000000-0000-0000-0000-000000000003"), Name: "Sandals", Category: "Shoes"}, Extra: true}
	reclassified := sandals
	reclassified.Item.Category = "Accessories"
	reclassified.Packed = true
	tied := sandals
	tied.Item.ID = uuid.FromStringOrNil("00000000-0000-0000-0000-000000000004")
	depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name   string
		pieces []TripPiece
		want   Packing
	}{
		{
			name: "a pair counts once even when used on three days", pieces: []TripPiece{trainers, loafers},
			want: Packing{Rows: []PackingRow{{Piece: loafers, Uses: 1, Days: []time.Time{depart.AddDate(0, 0, 2)}}, {Piece: trainers, Uses: 3, Days: []time.Time{depart, depart.AddDate(0, 0, 1), depart.AddDate(0, 0, 2)}}}, CategoryCounts: map[string]int{"Shoes": 2}, ToPack: 1, Worn: 1, Shoes: 2, ShoesWorn: 1, ShoeCap: 2},
		},
		{
			name: "an extra counts toward the shoe cap even with no uses", pieces: []TripPiece{trainers, sandals, loafers},
			want: Packing{Rows: []PackingRow{{Piece: loafers, Uses: 1, Days: []time.Time{depart.AddDate(0, 0, 2)}}, {Piece: sandals}, {Piece: trainers, Uses: 3, Days: []time.Time{depart, depart.AddDate(0, 0, 1), depart.AddDate(0, 0, 2)}}}, CategoryCounts: map[string]int{"Shoes": 3}, ToPack: 2, Worn: 1, Shoes: 3, ShoesWorn: 1, ShoeCap: 2, OverShoeCap: true},
		},
		{
			name: "reclassification changes the shoe count and packed rows need no packing", pieces: []TripPiece{trainers, reclassified, loafers},
			want: Packing{Rows: []PackingRow{{Piece: reclassified}, {Piece: loafers, Uses: 1, Days: []time.Time{depart.AddDate(0, 0, 2)}}, {Piece: trainers, Uses: 3, Days: []time.Time{depart, depart.AddDate(0, 0, 1), depart.AddDate(0, 0, 2)}}}, CategoryCounts: map[string]int{"Accessories": 1, "Shoes": 2}, ToPack: 1, Packed: 1, Worn: 1, Shoes: 2, ShoesWorn: 1, ShoeCap: 2},
		},
		{
			name: "identical category and name sort by item ID", pieces: []TripPiece{tied, trainers, sandals, loafers},
			want: Packing{Rows: []PackingRow{{Piece: loafers, Uses: 1, Days: []time.Time{depart.AddDate(0, 0, 2)}}, {Piece: sandals}, {Piece: tied}, {Piece: trainers, Uses: 3, Days: []time.Time{depart, depart.AddDate(0, 0, 1), depart.AddDate(0, 0, 2)}}}, CategoryCounts: map[string]int{"Shoes": 4}, ToPack: 3, Worn: 1, Shoes: 4, ShoesWorn: 1, ShoeCap: 2, OverShoeCap: true},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			trip := Trip{Settings: TripSettings{Bag: TripBagCarryOn}, Pieces: tt.pieces, Days: []TripDay{
				{Date: depart, ItemIDs: []uuid.UUID{trainers.Item.ID, trainers.Item.ID}},
				{Date: depart.AddDate(0, 0, 1), ItemIDs: []uuid.UUID{trainers.Item.ID}},
				{Date: depart.AddDate(0, 0, 2), Title: "Dinner", ItemIDs: []uuid.UUID{trainers.Item.ID, loafers.Item.ID}},
			}}
			require.Equal(t, tt.want, BuildPacking(trip))
		})
	}

	for _, tt := range []struct {
		name string
		days []TripDay
		want PackingRow
	}{
		{
			name: "a confirmed day counts toward uses",
			days: []TripDay{{Date: depart, OutfitID: uuid.FromStringOrNil("00000000-0000-0000-0000-0000000000a1"), Status: OutfitDayPlanned, ItemIDs: []uuid.UUID{loafers.Item.ID}}},
			want: PackingRow{Piece: loafers, Uses: 1, Days: []time.Time{depart}},
		},
		{
			name: "a proposed day counts toward uses",
			days: []TripDay{{Date: depart, Title: "Walk", Proposed: true, ItemIDs: []uuid.UUID{loafers.Item.ID}}},
			want: PackingRow{Piece: loafers, Uses: 1, Days: []time.Time{depart}},
		},
		{
			name: "confirmed and proposed days both count",
			days: []TripDay{
				{Date: depart, OutfitID: uuid.FromStringOrNil("00000000-0000-0000-0000-0000000000a1"), Status: OutfitDayWorn, ItemIDs: []uuid.UUID{loafers.Item.ID}},
				{Date: depart.AddDate(0, 0, 1), Title: "Walk", Proposed: true, ItemIDs: []uuid.UUID{loafers.Item.ID}},
			},
			want: PackingRow{Piece: loafers, Uses: 2, Days: []time.Time{depart, depart.AddDate(0, 0, 1)}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			trip := Trip{Settings: TripSettings{Bag: TripBagCarryOn}, Pieces: []TripPiece{loafers}, Days: tt.days}

			require.Equal(t, []PackingRow{tt.want}, BuildPacking(trip).Rows)
		})
	}
}

func TestUnitTripSettings(t *testing.T) {
	t.Parallel()

	depart := time.Date(2027, time.June, 12, 0, 0, 0, 0, time.UTC)
	base := TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 13), Bag: TripBagPersonalItem}
	zero, three := 0, 3
	for _, tt := range []struct {
		name   string
		change func(*TripSettings)
		cap    int
	}{
		{name: "14 days and personal item", cap: 1},
		{name: "15 days", change: func(s *TripSettings) { s.Return = s.Return.AddDate(0, 0, 1) }},
		{name: "reversed dates", change: func(s *TripSettings) { s.Return = s.Depart.AddDate(0, 0, -1) }},
		{name: "missing departure", change: func(s *TripSettings) { s.Depart = time.Time{} }},
		{name: "missing destination", change: func(s *TripSettings) { s.Destination = " \t\n" }},
		{name: "unknown bag", change: func(s *TripSettings) { s.Bag = "duffel" }},
		{name: "zero cap", change: func(s *TripSettings) { s.ShoeCap = &zero }},
		{name: "carry-on", change: func(s *TripSettings) { s.Bag = TripBagCarryOn }, cap: 2},
		{name: "checked bag", change: func(s *TripSettings) { s.Bag = TripBagChecked }, cap: 2},
		{name: "override", change: func(s *TripSettings) { s.ShoeCap = &three }, cap: 3},
		{name: "same-day local dates", change: func(s *TripSettings) {
			s.Depart = time.Date(2027, time.June, 12, 23, 0, 0, 0, time.FixedZone("west", -7*60*60))
			s.Return = depart
		}, cap: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			settings := base
			if tt.change != nil {
				tt.change(&settings)
			}
			normalized, err := normalizeTripSettings(settings)
			if tt.cap == 0 {
				require.ErrorIs(t, err, ErrInvalidTripSettings)
				return
			}
			require.NoError(t, err)
			require.Equal(t, depart, normalized.Depart)
			require.Equal(t, tt.cap, normalized.EffectiveShoeCap())
		})
	}
}
