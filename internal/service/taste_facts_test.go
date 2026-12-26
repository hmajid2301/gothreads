package service

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
)

func TestUnitAggregateTaste(t *testing.T) {
	t.Parallel()

	oxford := tasteTestItem("Navy oxford shirt", "Navy", "smart_casual")
	loafers := tasteTestItem("Brown loafers", "Brown", "smart")
	chinos := tasteTestItem("Navy chinos", "Navy", "smart_casual")
	tee := tasteTestItem("White tee", "White", "casual")
	suit := tasteTestItem("Charcoal suit", "Grey", "formal")
	office := tasteTestOutfit("Office Monday", oxford, chinos, loafers)
	weekend := tasteTestOutfit("Weekend tee", tee, chinos)
	wedding := tasteTestOutfit("", suit)
	party := tasteTestOutfit("", tee)
	party.ID = uuid.NewV5(uuid.NamespaceOID, "party")
	data := func(signals ...TasteSignalRow) TasteSignalData {
		return TasteSignalData{
			Signals: signals,
			Items:   tasteTestItems(oxford, loafers, chinos, tee, suit),
			Outfits: tasteTestOutfits(office, weekend, wedding, party),
		}
	}

	tests := []struct {
		name string
		data TasteSignalData
		want TasteFacts
	}{
		{name: "no signals", data: data(), want: TasteFacts{}},
		{
			name: "swapped-out items, colours and formalities need two swaps",
			data: data(
				itemSignal(TasteSwapOut, loafers, 1), itemSignal(TasteSwapOut, loafers, 1), itemSignal(TasteSwapOut, loafers, 1),
				itemSignal(TasteSwapOut, oxford, 1), itemSignal(TasteSwapOut, oxford, 1),
				itemSignal(TasteSwapOut, tee, 1),
			),
			want: TasteFacts{
				SwappedOutItems:       []TasteCount{{Label: "Brown loafers", Count: 3}, {Label: "Navy oxford shirt", Count: 2}},
				SwappedOutColours:     []TasteCount{{Label: "Brown", Count: 3}, {Label: "Navy", Count: 2}},
				SwappedOutFormalities: []TasteCount{{Label: "Smart", Count: 3}, {Label: "Smart casual", Count: 2}},
				ColourLeanings:        []TasteCount{{Label: "Brown", Count: -3}},
				FormalityLeanings:     []TasteCount{{Label: "Smart", Count: -3}},
			},
		},
		{
			name: "outfits skipped at least three times",
			data: data(
				outfitSignal(TasteSkipSuggestion, office, 1), outfitSignal(TasteSkipSuggestion, office, 1), outfitSignal(TasteSkipSuggestion, office, 1),
				outfitSignal(TasteSkipSuggestion, weekend, 1), outfitSignal(TasteSkipSuggestion, weekend, 1),
			),
			want: TasteFacts{
				SkippedOutfits:    []TasteCount{{Label: "Office Monday", Count: 3}},
				ColourLeanings:    []TasteCount{{Label: "Navy", Count: -5}, {Label: "Brown", Count: -3}},
				FormalityLeanings: []TasteCount{{Label: "Smart casual", Count: -5}, {Label: "Smart", Count: -3}},
			},
		},
		{
			name: "best-rated outfits use the latest rating of seven or more",
			data: data(
				outfitSignal(TasteRating, office, 4), outfitSignal(TasteRating, office, -1),
				outfitSignal(TasteRating, weekend, 2),
				outfitSignal(TasteRating, wedding, 5),
			),
			want: TasteFacts{
				BestRatedOutfits:  []TasteCount{{Label: "Untitled outfit", Count: 10}, {Label: "Weekend tee", Count: 7}},
				ColourLeanings:    []TasteCount{{Label: "Grey", Count: 5}},
				FormalityLeanings: []TasteCount{{Label: "Formal", Count: 5}},
			},
		},
		{
			name: "outfits sharing a name keep their own ratings",
			data: data(outfitSignal(TasteRating, wedding, 5), outfitSignal(TasteRating, party, 3)),
			want: TasteFacts{
				BestRatedOutfits:  []TasteCount{{Label: "Untitled outfit", Count: 10}, {Label: "Untitled outfit", Count: 8}},
				ColourLeanings:    []TasteCount{{Label: "Grey", Count: 5}, {Label: "White", Count: 3}},
				FormalityLeanings: []TasteCount{{Label: "Formal", Count: 5}, {Label: "Casual", Count: 3}},
			},
		},
		{
			name: "duel winners and leanings from picks, duels and re-rolls",
			data: data(
				outfitSignal(TasteDuelWin, weekend, 1), outfitSignal(TasteDuelWin, weekend, 1), outfitSignal(TasteDuelWin, office, 1),
				outfitSignal(TasteDuelLoss, wedding, 1),
				outfitSignal(TastePickSuggestion, weekend, 1),
				outfitSignal(TasteReroll, wedding, 2),
				itemSignal(TasteSwapIn, tee, 1),
			),
			want: TasteFacts{
				DuelWinners:       []TasteCount{{Label: "Weekend tee", Count: 2}, {Label: "Office Monday", Count: 1}},
				ColourLeanings:    []TasteCount{{Label: "Navy", Count: 4}, {Label: "White", Count: 4}, {Label: "Grey", Count: -3}},
				FormalityLeanings: []TasteCount{{Label: "Casual", Count: 4}, {Label: "Smart casual", Count: 4}, {Label: "Formal", Count: -3}},
			},
		},
		{
			name: "signals pointing at unknown items or outfits are ignored",
			data: data(
				TasteSignalRow{Kind: TasteSwapOut, ItemID: uuid.Must(uuid.NewV4()), Weight: 1},
				TasteSignalRow{Kind: TasteSwapOut, ItemID: uuid.Must(uuid.NewV4()), Weight: 1},
				TasteSignalRow{Kind: TasteRating, OutfitID: uuid.Must(uuid.NewV4()), Weight: 5},
				TasteSignalRow{Kind: TasteSkipSuggestion, Weight: 1},
			),
			want: TasteFacts{},
		},
		{
			name: "ties sort by name",
			data: data(
				outfitSignal(TasteDuelWin, office, 1), outfitSignal(TasteDuelWin, weekend, 1), outfitSignal(TasteDuelWin, wedding, 1),
				outfitSignal(TasteDuelWin, office, 1), outfitSignal(TasteDuelWin, weekend, 1), outfitSignal(TasteDuelWin, wedding, 1),
			),
			want: TasteFacts{
				DuelWinners:       []TasteCount{{Label: "Office Monday", Count: 2}, {Label: "Untitled outfit", Count: 2}, {Label: "Weekend tee", Count: 2}},
				ColourLeanings:    []TasteCount{{Label: "Navy", Count: 4}},
				FormalityLeanings: []TasteCount{{Label: "Smart casual", Count: 4}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := AggregateTaste(tt.data)

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitAggregateTasteCapsLists(t *testing.T) {
	t.Parallel()

	var items []TasteItem
	var signals []TasteSignalRow
	for _, name := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		item := tasteTestItem(name, "", "")
		items = append(items, item)
		signals = append(signals, itemSignal(TasteSwapOut, item, 1), itemSignal(TasteSwapOut, item, 1))
	}

	got := AggregateTaste(TasteSignalData{Signals: signals, Items: tasteTestItems(items...)})

	assert.Equal(t, []TasteCount{{Label: "A", Count: 2}, {Label: "B", Count: 2}, {Label: "C", Count: 2}, {Label: "D", Count: 2}, {Label: "E", Count: 2}}, got.SwappedOutItems)
}

func TestUnitTasteFactsLines(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		facts TasteFacts
		want  []string
	}{
		{name: "empty", facts: TasteFacts{}, want: nil},
		{
			name: "every fact",
			facts: TasteFacts{
				SwappedOutItems:       []TasteCount{{Label: "Brown loafers", Count: 3}, {Label: "Navy oxford shirt", Count: 2}},
				SwappedOutColours:     []TasteCount{{Label: "Brown", Count: 3}},
				SwappedOutFormalities: []TasteCount{{Label: "Smart", Count: 3}},
				SkippedOutfits:        []TasteCount{{Label: "Office Monday", Count: 4}},
				BestRatedOutfits:      []TasteCount{{Label: "Weekend tee", Count: 9}},
				DuelWinners:           []TasteCount{{Label: "Weekend tee", Count: 2}},
				ColourLeanings:        []TasteCount{{Label: "Navy", Count: 4}, {Label: "Brown", Count: -3}},
				FormalityLeanings:     []TasteCount{{Label: "Formal", Count: -3}},
			},
			want: []string{
				"Pieces swapped out of planned outfits most: Brown loafers (3 times), Navy oxford shirt (2 times)",
				"Colours swapped out most: Brown (3 times)",
				"Formality swapped out most: Smart (3 times)",
				"Suggested outfits skipped 3 or more times: Office Monday (4 times)",
				"Best-rated outfits: Weekend tee (9/10)",
				"Outfits that won head-to-head picks: Weekend tee (2 wins)",
				"Colours leaned towards: Navy (+4)",
				"Colours leaned away from: Brown (-3)",
				"Formality leaned away from: Formal (-3)",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.facts.Lines())
			assert.Equal(t, len(tt.want) == 0, tt.facts.Empty())
		})
	}
}

var tasteTestTime = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func tasteTestItem(name, colour, formality string) TasteItem {
	return TasteItem{ID: uuid.NewV5(uuid.NamespaceOID, name), Name: name, Colour: colour, Formality: formality}
}

func tasteTestOutfit(name string, items ...TasteItem) TasteOutfit {
	o := TasteOutfit{ID: uuid.NewV5(uuid.NamespaceURL, name), Name: name}
	for _, it := range items {
		o.ItemIDs = append(o.ItemIDs, it.ID)
	}
	return o
}

func tasteTestItems(items ...TasteItem) map[uuid.UUID]TasteItem {
	m := make(map[uuid.UUID]TasteItem, len(items))
	for _, it := range items {
		m[it.ID] = it
	}
	return m
}

func tasteTestOutfits(outfits ...TasteOutfit) map[uuid.UUID]TasteOutfit {
	m := make(map[uuid.UUID]TasteOutfit, len(outfits))
	for _, o := range outfits {
		m[o.ID] = o
	}
	return m
}

func itemSignal(kind string, item TasteItem, weight int) TasteSignalRow {
	return TasteSignalRow{Kind: kind, ItemID: item.ID, Weight: weight, CreatedAt: tasteTestTime}
}

func outfitSignal(kind string, outfit TasteOutfit, weight int) TasteSignalRow {
	return TasteSignalRow{Kind: kind, OutfitID: outfit.ID, Weight: weight, CreatedAt: tasteTestTime}
}
