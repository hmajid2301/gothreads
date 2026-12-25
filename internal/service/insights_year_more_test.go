package service_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitBuildYearReviewMoney(t *testing.T) {
	t.Parallel()

	suit := pricedItem("Suit", 50000, date(2024, 3, 1))
	tee := pricedItem("Tee", 2000, date(2024, 3, 1))
	boots := withRepairCost(pricedItem("Boots", 20000, date(2024, 3, 1)), 5000)
	newCoat := pricedItem("New Coat", 30000, date(2026, 2, 1))
	sold := pricedItem("Sold Jacket", 10000, date(2024, 3, 1))
	sold.Archived = true
	sold.Archive = service.ArchiveDetails{Destination: "sold", Amount: &service.Money{Minor: 3500, Currency: "GBP"}, LeftOn: ptr(date(2026, 4, 1))}
	euro := pricedItem("Euro Scarf", 9000, date(2026, 3, 1))
	euro.Price.Currency = "EUR"
	unpriced := yearItem("Gift Socks", "Grey")

	tests := []struct {
		name  string
		in    service.BuildYearReviewInput
		check func(t *testing.T, got *service.YearMoney)
	}{
		{
			name: "average now and as of the previous 31 Dec",
			in: moneyInput(
				[]service.Item{suit, tee, boots, newCoat, sold, euro, unpriced},
				wearsOf(tee, date(2025, 6, 1), 10), wearsOf(suit, date(2025, 6, 1), 2), wearsOf(sold, date(2025, 6, 1), 4),
				wearsOf(tee, date(2026, 5, 1), 10), wearsOf(suit, date(2026, 5, 1), 3), wearsOf(boots, date(2026, 5, 1), 5),
				wearsOf(newCoat, date(2026, 5, 1), 1),
			),
			check: func(t *testing.T, got *service.YearMoney) {
				t.Helper()
				require.NotNil(t, got)
				assert.Equal(t, service.Money{Minor: (50000 + 2000 + 25000 + 30000 + 15) / 31, Currency: "GBP"}, got.PerWear, "the sold jacket left before the end of the year")
				require.NotNil(t, got.Previous)
				assert.Equal(t, service.Money{Minor: (50000 + 2000 + 25000 + 10000 + 8) / 16, Currency: "GBP"}, *got.Previous, "the coat bought this year is not counted")
				assert.Equal(t, service.Money{Minor: 30000, Currency: "GBP"}, got.Spent, "only the GBP coat acquired this year")
				assert.Equal(t, service.Money{Minor: 3500, Currency: "GBP"}, got.GotBack)
				assert.Equal(t, []string{"Tee"}, perWearNames(got.Hardest), "only pieces with 10+ wears")
				assert.Equal(t, []string{"New Coat", "Suit", "Boots"}, perWearNames(got.Paying))
				assert.Equal(t, 5, got.Paying[1].Wears)
				assert.Equal(t, service.Money{Minor: 10000, Currency: "GBP"}, got.Paying[1].PerWear)
			},
		},
		{
			name: "no wears before the year hides the comparison",
			in:   moneyInput([]service.Item{tee}, wearsOf(tee, date(2026, 5, 1), 4)),
			check: func(t *testing.T, got *service.YearMoney) {
				t.Helper()
				require.NotNil(t, got)
				assert.Nil(t, got.Previous)
				assert.Equal(t, service.Money{Minor: 500, Currency: "GBP"}, got.PerWear)
				assert.Empty(t, got.Hardest)
			},
		},
		{
			name: "a past year stops at its 31 Dec",
			in: func() service.BuildYearReviewInput {
				in := moneyInput([]service.Item{tee}, wearsOf(tee, date(2025, 5, 1), 2), wearsOf(tee, date(2026, 5, 1), 8))
				in.Year = 2025
				return in
			}(),
			check: func(t *testing.T, got *service.YearMoney) {
				t.Helper()
				require.NotNil(t, got)
				assert.Equal(t, service.Money{Minor: 1000, Currency: "GBP"}, got.PerWear)
			},
		},
		{
			name: "no priced pieces hides the chapter",
			in:   moneyInput([]service.Item{unpriced}, wearsOf(unpriced, date(2026, 5, 1), 3)),
			check: func(t *testing.T, got *service.YearMoney) {
				t.Helper()
				assert.Nil(t, got)
			},
		},
		{
			name: "a piece worn before its acquired date still counts as owned",
			in: func() service.BuildYearReviewInput {
				late := pricedItem("Late Tee", 1000, date(2026, 6, 1))
				return moneyInput([]service.Item{late}, wearsOf(late, date(2025, 12, 1), 1), wearsOf(late, date(2026, 7, 1), 1))
			}(),
			check: func(t *testing.T, got *service.YearMoney) {
				t.Helper()
				require.NotNil(t, got)
				require.NotNil(t, got.Previous)
				assert.Equal(t, service.Money{Minor: 1000, Currency: "GBP"}, *got.Previous)
			},
		},
		{
			name: "the main currency wins and other-currency spend and resale are left out",
			in: func() service.BuildYearReviewInput {
				eur := func(item service.Item) service.Item {
					item.Price = &service.Money{Minor: item.Price.Minor, Currency: "EUR"}
					return item
				}
				bought := eur(pricedItem("Euro Coat", 40000, date(2026, 2, 1)))
				resold := eur(pricedItem("Euro Blazer", 20000, date(2024, 3, 1)))
				resold.Archived = true
				resold.Archive = service.ArchiveDetails{Destination: "sold", Amount: &service.Money{Minor: 9000, Currency: "EUR"}, LeftOn: ptr(date(2026, 4, 1))}
				gbpShirt := pricedItem("GBP Shirt", 3000, date(2026, 2, 1))
				return moneyInput([]service.Item{bought, resold, gbpShirt, eur(pricedItem("Euro Tee", 1000, date(2024, 3, 1))), eur(pricedItem("Euro Jeans", 5000, date(2024, 3, 1)))},
					wearsOf(bought, date(2026, 5, 1), 2), wearsOf(gbpShirt, date(2026, 5, 1), 3))
			}(),
			check: func(t *testing.T, got *service.YearMoney) {
				t.Helper()
				require.NotNil(t, got)
				assert.Equal(t, "EUR", got.PerWear.Currency, "three euro pieces owned against one in pounds")
				assert.Equal(t, service.Money{Minor: 40000, Currency: "EUR"}, got.Spent, "the GBP shirt is not added in")
				assert.Equal(t, service.Money{Minor: 9000, Currency: "EUR"}, got.GotBack)
				assert.Equal(t, []string{"Euro Coat"}, perWearNames(got.Paying), "unworn euro pieces and the GBP shirt are not ranked")
			},
		},
		{
			name: "nothing worn ten times leaves hardest workers empty and everything paying off",
			in:   moneyInput([]service.Item{suit, tee, boots}, wearsOf(suit, date(2026, 5, 1), 9), wearsOf(tee, date(2026, 6, 1), 2), wearsOf(boots, date(2026, 7, 1), 1)),
			check: func(t *testing.T, got *service.YearMoney) {
				t.Helper()
				require.NotNil(t, got)
				assert.Empty(t, got.Hardest)
				assert.Equal(t, []string{"Boots", "Suit", "Tee"}, perWearNames(got.Paying))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, service.BuildYearReview(tt.in).Money)
		})
	}
}

func TestUnitBuildYearReviewRoad(t *testing.T) {
	t.Parallel()

	tee, runners, hat := yearItem("Tee", "White"), yearItem("Grey Runners", "Grey"), yearItem("Cap", "White")
	runners.Category = "Shoes"
	lisbon := service.TripSpan{ID: uuid.Must(uuid.NewV7()), Destination: "Lisbon", Depart: date(2026, 5, 14), Return: date(2026, 5, 17)}
	leeds := service.TripSpan{ID: uuid.Must(uuid.NewV7()), Destination: "Leeds", Depart: date(2026, 8, 7), Return: date(2026, 8, 9)}
	future := service.TripSpan{ID: uuid.Must(uuid.NewV7()), Destination: "Oslo", Depart: date(2026, 12, 28), Return: date(2027, 1, 2)}
	first, second := yearItem("Grey Runners", "Grey"), yearItem("Grey Runners", "Grey")
	first.ID, second.ID = uuid.FromStringOrNil("00000000-0000-4000-8000-000000000001"), uuid.FromStringOrNil("00000000-0000-4000-8000-000000000002")
	xmas := service.TripSpan{ID: uuid.Must(uuid.NewV7()), Destination: "York", Depart: date(2026, 12, 22), Return: date(2026, 12, 27)}

	tests := []struct {
		name  string
		in    service.BuildYearReviewInput
		check func(t *testing.T, got *service.YearRoad)
	}{
		{
			name: "counts pieces that came along and the ones never worn",
			in: roadInput(
				[]service.Item{tee, runners, hat},
				[]service.TripSpan{lisbon, leeds, future},
				[]service.TripPieceFlag{
					{TripID: lisbon.ID, ItemID: tee.ID, Packed: true}, {TripID: lisbon.ID, ItemID: runners.ID, Packed: true},
					{TripID: lisbon.ID, ItemID: hat.ID, Worn: true},
					{TripID: leeds.ID, ItemID: tee.ID, Packed: true}, {TripID: leeds.ID, ItemID: runners.ID, Packed: true},
					{TripID: leeds.ID, ItemID: hat.ID},
					{TripID: future.ID, ItemID: tee.ID, Packed: true},
				},
				[]service.ItemWear{{ItemID: tee.ID, WornOn: date(2026, 5, 15)}, {ItemID: tee.ID, WornOn: date(2026, 8, 10)}, {ItemID: runners.ID, WornOn: date(2026, 6, 1)}},
			),
			check: func(t *testing.T, got *service.YearRoad) {
				t.Helper()
				require.NotNil(t, got)
				assert.Equal(t, []service.YearTrip{{Span: lisbon, CameAlong: 3, Worn: 2}, {Span: leeds, CameAlong: 2, Worn: 0}}, got.Trips, "future trips and unpacked pieces are left out; wear on departure counts as worn")
				assert.Equal(t, 5, got.CameAlong)
				assert.Equal(t, 3, got.NeverWorn)
				require.NotNil(t, got.Stowaway)
				assert.Equal(t, "Grey Runners", got.Stowaway.Item.Name)
				assert.Equal(t, 2, got.Stowaway.Trips)
			},
		},
		{
			name: "a stowaway needs two trips",
			in: roadInput([]service.Item{tee}, []service.TripSpan{lisbon},
				[]service.TripPieceFlag{{TripID: lisbon.ID, ItemID: tee.ID, Packed: true}}, []service.ItemWear{{ItemID: tee.ID, WornOn: date(2026, 1, 3)}}),
			check: func(t *testing.T, got *service.YearRoad) {
				t.Helper()
				require.NotNil(t, got)
				assert.Equal(t, 1, got.NeverWorn)
				assert.Nil(t, got.Stowaway)
			},
		},
		{
			name: "only future trips hides the chapter",
			in: roadInput([]service.Item{tee}, []service.TripSpan{future}, nil, []service.ItemWear{{ItemID: tee.ID, WornOn: date(2026, 1, 3)}}),
			check: func(t *testing.T, got *service.YearRoad) {
				t.Helper()
				assert.Nil(t, got)
			},
		},
		{
			name: "a trip still under way is left out",
			in: roadInput([]service.Item{tee, runners}, []service.TripSpan{lisbon, xmas},
				[]service.TripPieceFlag{
					{TripID: lisbon.ID, ItemID: tee.ID, Packed: true},
					{TripID: xmas.ID, ItemID: tee.ID, Packed: true}, {TripID: xmas.ID, ItemID: runners.ID, Packed: true},
				},
				[]service.ItemWear{{ItemID: tee.ID, WornOn: date(2026, 5, 15)}}),
			check: func(t *testing.T, got *service.YearRoad) {
				t.Helper()
				require.NotNil(t, got)
				assert.Equal(t, []service.YearTrip{{Span: lisbon, CameAlong: 1, Worn: 1}}, got.Trips)
				assert.Zero(t, got.NeverWorn, "unworn pieces on the current trip are not counted yet")
			},
		},
		{
			name: "only a trip under way hides the chapter",
			in: roadInput([]service.Item{runners}, []service.TripSpan{xmas},
				[]service.TripPieceFlag{{TripID: xmas.ID, ItemID: runners.ID, Packed: true}}, []service.ItemWear{{ItemID: runners.ID, WornOn: date(2026, 1, 3)}}),
			check: func(t *testing.T, got *service.YearRoad) {
				t.Helper()
				assert.Nil(t, got)
			},
		},
		{
			name: "copies with the same name pick the stowaway by ID",
			in: func() service.BuildYearReviewInput {
				var pieces []service.TripPieceFlag
				for _, trip := range []service.TripSpan{lisbon, leeds} {
					pieces = append(pieces, service.TripPieceFlag{TripID: trip.ID, ItemID: second.ID, Packed: true}, service.TripPieceFlag{TripID: trip.ID, ItemID: first.ID, Packed: true})
				}
				return roadInput([]service.Item{second, first}, []service.TripSpan{lisbon, leeds}, pieces, []service.ItemWear{{ItemID: first.ID, WornOn: date(2026, 1, 3)}})
			}(),
			check: func(t *testing.T, got *service.YearRoad) {
				t.Helper()
				require.NotNil(t, got)
				require.NotNil(t, got.Stowaway)
				assert.Equal(t, first.ID, got.Stowaway.Item.ID, "the lower ID wins whatever the input order")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, service.BuildYearReview(tt.in).Road)
		})
	}
}

func TestUnitBuildYearReviewRoadAcrossNewYear(t *testing.T) {
	t.Parallel()

	tee := yearItem("Tee", "White")
	hogmanay := service.TripSpan{ID: uuid.Must(uuid.NewV7()), Destination: "Edinburgh", Depart: date(2025, 12, 30), Return: date(2026, 1, 2)}
	in := roadInput([]service.Item{tee}, []service.TripSpan{hogmanay},
		[]service.TripPieceFlag{{TripID: hogmanay.ID, ItemID: tee.ID, Packed: true}},
		[]service.ItemWear{{ItemID: tee.ID, WornOn: date(2025, 12, 31)}, {ItemID: tee.ID, WornOn: date(2026, 1, 1)}})

	for _, year := range []int{2025, 2026} {
		t.Run(fmt.Sprint(year), func(t *testing.T) {
			t.Parallel()
			in := in
			in.Year = year

			got := service.BuildYearReview(in).Road

			require.NotNil(t, got)
			assert.Equal(t, []service.YearTrip{{Span: hogmanay, CameAlong: 1, Worn: 1}}, got.Trips)
		})
	}
}

func TestUnitBuildYearReviewGoodbyes(t *testing.T) {
	t.Parallel()

	tee := yearItem("Tee", "White")
	left := func(name, why string, on time.Time) service.Item {
		item := yearItem(name, "Grey")
		item.Archived = true
		item.Archive = service.ArchiveDetails{Why: why, Destination: "recycled", LeftOn: ptr(on)}
		return item
	}
	runners := left("Old Runners", "worn_out", date(2026, 3, 1))
	shirt := left("Oxford Shirt", "worn_out", date(2026, 9, 1))
	jeans := left("Slim Jeans", "doesnt_fit", date(2026, 9, 1))
	lastYear := left("Scarf", "worn_out", date(2025, 12, 31))
	noDate := yearItem("Mystery", "Grey")
	noDate.Archived = true

	tests := []struct {
		name  string
		items []service.Item
		check func(t *testing.T, got *service.YearGoodbyes)
	}{
		{
			name:  "pieces that left in the year, newest first",
			items: []service.Item{tee, runners, shirt, jeans, lastYear, noDate},
			check: func(t *testing.T, got *service.YearGoodbyes) {
				t.Helper()
				require.NotNil(t, got)
				assert.Equal(t, 3, got.Count)
				assert.Equal(t, 2, got.WornOut)
				assert.Equal(t, []string{"Oxford Shirt", "Slim Jeans", "Old Runners"}, itemNames(got.Items))
			},
		},
		{
			name:  "nothing left hides the chapter",
			items: []service.Item{tee, lastYear},
			check: func(t *testing.T, got *service.YearGoodbyes) {
				t.Helper()
				assert.Nil(t, got)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := yearInput(dayWears(date(2026, 1, 3), tee))
			in.Items = tt.items
			tt.check(t, service.BuildYearReview(in).Goodbyes)
		})
	}
}

func TestUnitBuildYearReviewNext(t *testing.T) {
	t.Parallel()

	suit := pricedItem("Navy Suit", 49900, date(2024, 3, 1))
	suit.ColorSwatch = "Navy"
	tee := pricedItem("White Tee", 1500, date(2024, 3, 1))
	tee.ColorSwatch = "White"
	jeans := yearItem("Dark Jeans", "Navy")
	boots := yearItem("Brown Boots", "Brown")
	bomber := yearItem("Rust Bomber", "Orange")
	runners := yearItem("Grey Runners", "Grey")
	runners.Category = "Shoes"
	lisbon := service.TripSpan{ID: uuid.Must(uuid.NewV7()), Destination: "Lisbon", Depart: date(2026, 5, 14), Return: date(2026, 5, 17)}
	uniformDays := func() []yearDay {
		var days []yearDay
		for d := range 12 {
			days = append(days, dayWears(date(2026, 3, 2+d), tee, jeans, boots))
		}
		return days
	}

	tests := []struct {
		name  string
		in    service.BuildYearReviewInput
		check func(t *testing.T, got *service.YearNext)
	}{
		{
			name: "all three resolutions",
			in: func() service.BuildYearReviewInput {
				days := append(uniformDays(), dayWears(date(2026, 4, 1), suit, jeans), dayWears(date(2026, 4, 2), suit, bomber))
				in := yearInput(days...)
				in.Items = append(in.Items, runners)
				in.Trips = []service.TripSpan{lisbon}
				in.Pieces = []service.TripPieceFlag{{TripID: lisbon.ID, ItemID: runners.ID, Packed: true}}
				return in
			}(),
			check: func(t *testing.T, got *service.YearNext) {
				t.Helper()
				require.NotNil(t, got)
				require.NotNil(t, got.CostPerWear)
				assert.Equal(t, "Navy Suit", got.CostPerWear.Item.Name)
				assert.Equal(t, service.Money{Minor: 5000, Currency: "GBP"}, got.CostPerWear.Target, "£249.50 a wear drops under £50")
				assert.Equal(t, 8, got.CostPerWear.Wears, "10 wears makes £49.90")
				require.NotNil(t, got.Colour)
				assert.Equal(t, service.ColourResolution{Swatch: "Grey", Pct: 0}, *got.Colour, "owned grey runners never worn")
				require.NotNil(t, got.Packing)
				assert.Equal(t, "Grey Runners", got.Packing.Item.Name)
				assert.Nil(t, got.Uniform)
			},
		},
		{
			name: "a trip still under way suggests no packing change",
			in: func() service.BuildYearReviewInput {
				in := yearInput(uniformDays()...)
				in.Items = append(in.Items, runners)
				xmas := service.TripSpan{ID: uuid.Must(uuid.NewV7()), Destination: "York", Depart: date(2026, 12, 22), Return: date(2026, 12, 27)}
				in.Trips = []service.TripSpan{xmas}
				in.Pieces = []service.TripPieceFlag{{TripID: xmas.ID, ItemID: runners.ID, Packed: true}}
				return in
			}(),
			check: func(t *testing.T, got *service.YearNext) {
				t.Helper()
				require.NotNil(t, got)
				assert.Nil(t, got.Packing)
			},
		},
		{
			name: "a colour worn on one day in 300 keeps its day count",
			in: func() service.BuildYearReviewInput {
				var days []yearDay
				for d := range 300 {
					days = append(days, dayWears(date(2026, 1, 1).AddDate(0, 0, d), jeans))
				}
				return yearInput(append(days, dayWears(date(2026, 11, 1), bomber))...)
			}(),
			check: func(t *testing.T, got *service.YearNext) {
				t.Helper()
				require.NotNil(t, got)
				require.NotNil(t, got.Colour)
				assert.Equal(t, service.ColourResolution{Swatch: "Orange", Days: 1, Pct: 0}, *got.Colour)
			},
		},
		{
			name: "targets step down to £5 and stop there",
			in: func() service.BuildYearReviewInput {
				cheap := pricedItem("Cheap Tee", 1200, date(2024, 3, 1))
				in := yearInput(dayWears(date(2026, 3, 2), cheap), dayWears(date(2026, 3, 3), cheap))
				return in
			}(),
			check: func(t *testing.T, got *service.YearNext) {
				t.Helper()
				require.NotNil(t, got)
				require.NotNil(t, got.CostPerWear)
				assert.Equal(t, service.Money{Minor: 500, Currency: "GBP"}, got.CostPerWear.Target)
				assert.Equal(t, 1, got.CostPerWear.Wears)
			},
		},
		{
			name: "at £5 a wear or less, one colour and no trips: nothing applies and there is no uniform",
			in: func() service.BuildYearReviewInput {
				socks := pricedItem("Socks", 400, date(2024, 3, 1))
				return yearInput(dayWears(date(2026, 3, 2), socks))
			}(),
			check: func(t *testing.T, got *service.YearNext) {
				t.Helper()
				require.NotNil(t, got)
				assert.Nil(t, got.CostPerWear)
				assert.Nil(t, got.Colour)
				assert.Nil(t, got.Packing)
				assert.Nil(t, got.Uniform)
			},
		},
		{
			name: "colours all worn often and cheap wears fall back to the uniform",
			in:   yearInput(uniformDays()...),
			check: func(t *testing.T, got *service.YearNext) {
				t.Helper()
				require.NotNil(t, got)
				assert.Nil(t, got.CostPerWear, "£1.25 a wear")
				assert.Nil(t, got.Colour, "every colour on 10% of days or more")
				assert.ElementsMatch(t, []string{"White Tee", "Dark Jeans", "Brown Boots"}, itemNames(got.Uniform))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, service.BuildYearReview(tt.in).Next)
		})
	}
}

func pricedItem(name string, minor int64, acquired time.Time) service.Item {
	item := yearItem(name, "Navy")
	item.Price = &service.Money{Minor: minor, Currency: "GBP"}
	item.AcquiredOn = ptr(acquired)
	return item
}

func wearsOf(item service.Item, from time.Time, n int) []service.ItemWear {
	out := make([]service.ItemWear, n)
	for i := range out {
		out[i] = service.ItemWear{ItemID: item.ID, WornOn: from.AddDate(0, 0, i)}
	}
	return out
}

func moneyInput(items []service.Item, wears ...[]service.ItemWear) service.BuildYearReviewInput {
	in := service.BuildYearReviewInput{Today: date(2026, 12, 25), Year: 2026, Items: items}
	for _, w := range wears {
		in.ItemWears = append(in.ItemWears, w...)
	}
	return in
}

func roadInput(items []service.Item, trips []service.TripSpan, pieces []service.TripPieceFlag, wears []service.ItemWear) service.BuildYearReviewInput {
	return service.BuildYearReviewInput{Today: date(2026, 12, 25), Year: 2026, Items: items, Trips: trips, Pieces: pieces, ItemWears: wears}
}

func perWearNames(rows []service.ItemPerWear) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Item.Name
	}
	return out
}
