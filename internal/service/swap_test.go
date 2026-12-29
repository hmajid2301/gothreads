package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitSwapCandidates(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	item := func(name, category string, opts ...func(*service.Item)) service.Item {
		it := service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: category}
		for _, opt := range opts {
			opt(&it)
		}
		return it
	}
	outerwear := func(kind string) func(*service.Item) { return func(i *service.Item) { i.OuterwearType = kind } }
	accessory := func(kind string) func(*service.Item) { return func(i *service.Item) { i.AccessoryType = kind } }

	tee := item("White tee", "Tops")
	jeans := item("Dark jeans", "Bottoms")
	sneakers := item("Tan sneakers", "Shoes")
	greyTee := item("Grey tee", "Tops")
	stripeTee := item("Stripe tee", "Tops")
	washing := item("Washing tee", "Tops", func(i *service.Item) { i.InWash = true })
	repairing := item("Torn tee", "Tops", func(i *service.Item) { i.AtRepair = true })
	draft := item("Draft tee", "Tops", func(i *service.Item) { i.IsDraft = true })
	chinos := item("Chinos", "Bottoms")
	loafers := item("Loafers", "Shoes")
	chelsea := item("Chelsea Boots", "Shoes")
	bomber := item("Orange bomber", "Outerwear", outerwear("Jacket"))
	denim := item("Denim jacket", "Outerwear", outerwear("Jacket"))
	hoodie := item("Grey hoodie", "Outerwear", outerwear("Hoodie"))
	cap := item("Cap", "Accessories", accessory("Hat"))
	beanie := item("Beanie", "Accessories", accessory("Hat"))
	belt := item("Belt", "Accessories", accessory("Belt"))
	untyped := item("Mystery jacket", "Outerwear")

	wardrobe := []service.Item{tee, jeans, sneakers, greyTee, stripeTee, washing, repairing, draft, chinos, loafers, chelsea, bomber, denim, hoodie, cap, beanie, belt, untyped}
	outfit := []service.Item{tee, jeans, sneakers, bomber, cap}
	lastWorn := map[uuid.UUID]time.Time{
		greyTee.ID: today.AddDate(0, 0, -3),
		loafers.ID: today.AddDate(0, 0, -20),
		chelsea.ID: today.AddDate(0, 0, -2),
	}

	tests := []struct {
		name   string
		piece  service.Item
		precip int
		want   []string
		rain   []string
	}{
		{name: "same category, not in the wash, at repair, a draft or already worn", piece: tee, want: []string{"Stripe tee", "Grey tee"}},
		{name: "least recently worn first", piece: sneakers, want: []string{"Loafers", "Chelsea Boots"}},
		{name: "boots go first when rain is likely", piece: sneakers, precip: 40, want: []string{"Chelsea Boots", "Loafers"}, rain: []string{"Chelsea Boots"}},
		{name: "boots keep their order below the rain threshold", piece: sneakers, precip: 39, want: []string{"Loafers", "Chelsea Boots"}},
		{name: "outerwear keeps its type and is good for rain", piece: bomber, precip: 80, want: []string{"Denim jacket"}, rain: []string{"Denim jacket"}},
		{name: "outerwear without a type matches the whole category", piece: untyped, want: []string{"Orange bomber", "Denim jacket", "Grey hoodie"}},
		{name: "accessories keep their type", piece: cap, want: []string{"Beanie"}},
		{name: "bottoms swap for bottoms", piece: jeans, want: []string{"Chinos"}},
		{name: "nothing to swap in", piece: belt},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			current := outfit
			if tt.piece.ID == untyped.ID {
				current = []service.Item{tee, untyped}
			}

			got := service.SwapCandidates(service.SwapCandidatesInput{
				Piece: tt.piece, Items: wardrobe, Outfit: current, LastWorn: lastWorn, PrecipChance: tt.precip,
			})

			var names, rain []string
			for _, c := range got {
				names = append(names, c.Item.Name)
				if c.Rain {
					rain = append(rain, c.Item.Name)
				}
				assert.Equal(t, lastWorn[c.Item.ID], c.LastWorn)
			}
			assert.Equal(t, tt.want, names)
			assert.Equal(t, tt.rain, rain)
		})
	}
}

func TestUnitSwapCandidatesWashAndWeather(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	item := func(name, category string) service.Item {
		return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: category}
	}
	tee := item("White tee", "Tops")
	greyTee := item("Grey tee", "Tops")
	dueTee := item("Due tee", "Tops")
	dueTee.Laundry = service.Laundry{WearsSinceWash: 4, Threshold: 4}
	loafers := item("Black loafers", "Shoes")
	trainers := item("White trainers", "Shoes")
	boots := item("Brown boots", "Shoes")
	derbies := item("Derbies", "Shoes")
	coat := item("Overcoat", "Outerwear")
	coat.OuterwearType = "Coat"
	jacket := item("Denim jacket", "Outerwear")
	jacket.OuterwearType = "Jacket"
	cardigan := item("Cardigan", "Outerwear")
	cardigan.OutdoorLayer = new(false)
	wardrobe := []service.Item{tee, greyTee, dueTee, loafers, trainers, boots, derbies, coat, cardigan, jacket}
	lastWorn := map[uuid.UUID]time.Time{
		greyTee.ID: today.AddDate(0, 0, -3),
		boots.ID:   today.AddDate(0, 0, -2),
		derbies.ID: today.AddDate(0, 0, -10),
		jacket.ID:  today.AddDate(0, 0, -1),
	}

	tests := []struct {
		name    string
		piece   service.Item
		outfit  []service.Item
		precip       int
		outdoorFirst bool
		want         []string
		washDue      []string
	}{
		{name: "pieces due a wash go last", piece: tee, outfit: []service.Item{tee}, want: []string{"Grey tee", "Due tee"}, washDue: []string{"Due tee"}},
		{name: "dry days keep wear order", piece: loafers, outfit: []service.Item{loafers}, want: []string{"White trainers", "Derbies", "Brown boots"}},
		{name: "rain puts boots first and rain-shy shoes last", piece: loafers, outfit: []service.Item{loafers}, precip: 80, want: []string{"Brown boots", "Derbies", "White trainers"}},
		{name: "adding a layer offers every free layer", piece: service.Item{Category: "Outerwear"}, outfit: []service.Item{tee}, want: []string{"Overcoat", "Cardigan", "Denim jacket"}},
		{name: "outdoor layers first when it's cold", piece: service.Item{Category: "Outerwear"}, outfit: []service.Item{tee}, outdoorFirst: true, want: []string{"Overcoat", "Denim jacket", "Cardigan"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.SwapCandidates(service.SwapCandidatesInput{Piece: tt.piece, Items: wardrobe, Outfit: tt.outfit, LastWorn: lastWorn, PrecipChance: tt.precip, OutdoorFirst: tt.outdoorFirst})

			var names, due []string
			for _, c := range got {
				names = append(names, c.Item.Name)
				if c.WashDue {
					due = append(due, c.Item.Name)
				}
			}
			assert.Equal(t, tt.want, names)
			assert.Equal(t, tt.washDue, due)
		})
	}
}

func TestUnitSwapItemIDs(t *testing.T) {
	t.Parallel()

	a, b, c, d := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	items := []service.Item{{ID: a}, {ID: b}, {ID: c}}

	tests := []struct {
		name string
		in   service.SwapItemIDsInput
		want []uuid.UUID
	}{
		{name: "replaces the piece in the same position", in: service.SwapItemIDsInput{Items: items, From: b, To: d}, want: []uuid.UUID{a, d, c}},
		{name: "first position", in: service.SwapItemIDsInput{Items: items, From: a, To: d}, want: []uuid.UUID{d, b, c}},
		{name: "piece not in the outfit leaves it as is", in: service.SwapItemIDsInput{Items: items, From: d, To: a}, want: []uuid.UUID{a, b, c}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.SwapItemIDs(tt.in))
		})
	}
}

func TestUnitAddItemIDs(t *testing.T) {
	t.Parallel()

	a, b, c := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	tests := []struct {
		name  string
		items []service.Item
		want  []uuid.UUID
	}{
		{name: "appends after the outfit's pieces", items: []service.Item{{ID: a}, {ID: b}}, want: []uuid.UUID{a, b, c}},
		{name: "an empty outfit gets just the piece", want: []uuid.UUID{c}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.AddItemIDs(tt.items, c))
		})
	}
}
