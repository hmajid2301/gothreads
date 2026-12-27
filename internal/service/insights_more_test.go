package service_test

import (
	"slices"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitBuildInsightsRhythm(t *testing.T) {
	t.Parallel()

	tee := insightItem("Tee", "Tops", "white", 3, nil)
	jeans := insightItem("Jeans", "Bottoms", "navy", 2, nil)
	work := service.Outfit{ID: uuid.Must(uuid.NewV4()), Name: "Work"}

	tests := []struct {
		name         string
		in           service.BuildInsightsInput
		wantWeekdays [7]int
		wantRepeat   service.OutfitRepeat
		wantBusiest  time.Weekday
		wantHasDay   bool
	}{
		{
			name: "empty range",
			in:   service.BuildInsightsInput{Today: day(0), Range: service.InsightsRange30d, Items: []service.Item{tee}},
		},
		{
			name: "dressed days by weekday and saved outfit share",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items:   []service.Item{tee, jeans},
				Outfits: []service.Outfit{work},
				ItemWears: []service.ItemWear{
					wear(tee, 0), wear(jeans, 0), wear(tee, -7), wear(jeans, -1), wear(tee, -40),
				},
				OutfitWears: []service.OutfitWear{{OutfitID: work.ID, WornOn: day(-7)}, {OutfitID: work.ID, WornOn: day(-14)}},
			},
			wantWeekdays: [7]int{0, 1, 3, 0, 0, 0, 0},
			wantRepeat:   service.OutfitRepeat{SavedDays: 2, NewDays: 2},
			wantBusiest:  time.Wednesday,
			wantHasDay:   true,
		},
		{
			name: "a tie names no busiest weekday",
			in: service.BuildInsightsInput{
				Today: day(0), Range: service.InsightsRange30d,
				Items:     []service.Item{tee},
				ItemWears: []service.ItemWear{wear(tee, 0), wear(tee, -1), wear(tee, -7), wear(tee, -8)},
			},
			wantWeekdays: [7]int{0, 2, 2, 0, 0, 0, 0},
			wantRepeat:   service.OutfitRepeat{NewDays: 4},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildInsights(tt.in)

			assert.Equal(t, tt.wantWeekdays, got.Weekdays)
			assert.Equal(t, tt.wantRepeat, got.OutfitRepeat)
			assert.Equal(t, tt.wantHasDay, got.Facts.HasWeekday)
			if tt.wantHasDay {
				assert.Equal(t, tt.wantBusiest, got.Facts.BusiestWeekday)
			}
		})
	}
}

func TestUnitOutfitRepeatSavedPct(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   service.OutfitRepeat
		want int
	}{
		{name: "no days", in: service.OutfitRepeat{}, want: 0},
		{name: "half", in: service.OutfitRepeat{SavedDays: 2, NewDays: 2}, want: 50},
		{name: "rounds down", in: service.OutfitRepeat{SavedDays: 1, NewDays: 2}, want: 33},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.in.SavedPct())
		})
	}
}

func TestUnitBuildInsightsInOut(t *testing.T) {
	t.Parallel()

	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	eur := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "EUR"} }
	createdAt := func(name string, at time.Time, price *service.Money) service.Item {
		item := insightItem(name, "Tops", "", 0, price)
		item.CreatedAt = at
		return item
	}
	added := func(name string, offset int, price *service.Money) service.Item {
		return createdAt(name, day(offset).Add(9*time.Hour), price)
	}
	acquiredOn := func(item service.Item, offset int) service.Item {
		on := day(offset)
		item.AcquiredOn = &on
		return item
	}
	leftOn := func(item service.Item, offset int) service.Item {
		on := day(offset)
		item.Archived, item.Archive.LeftOn = true, &on
		return item
	}
	draft := added("Draft", -2, gbp(9900))
	draft.IsDraft = true
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)
	losAngeles, err := time.LoadLocation("America/Los_Angeles")
	require.NoError(t, err)

	tests := []struct {
		name string
		in   service.BuildInsightsInput
		want service.InOut
	}{
		{
			name: "nothing in range",
			in:   service.BuildInsightsInput{Items: []service.Item{added("Old", -100, gbp(500))}},
			want: service.InOut{},
		},
		{
			name: "added by acquired date or created date, spend per currency, drafts skipped",
			in: service.BuildInsightsInput{
				Items: []service.Item{
					acquiredOn(added("Coat", -200, gbp(30000)), -3), draft, added("Tee", -1, gbp(1500)), added("Socks", -2, nil), added("Old", -100, gbp(500)),
				},
				ArchivedItems: []service.Item{leftOn(added("Old tee", -300, gbp(1000)), -5), leftOn(added("Returned shirt", -10, eur(5000)), -8)},
			},
			want: service.InOut{
				Added: 4, Left: 2,
				Spend: []service.Money{{Minor: 31500, Currency: "GBP"}, {Minor: 5000, Currency: "EUR"}},
			},
		},
		{
			name: "created on the first day of the range counts",
			in:   service.BuildInsightsInput{Items: []service.Item{added("Tee", -29, nil)}},
			want: service.InOut{Added: 1},
		},
		{
			name: "created the day before the range doesn't",
			in:   service.BuildInsightsInput{Items: []service.Item{added("Tee", -30, nil)}},
			want: service.InOut{},
		},
		{
			name: "created before UTC midnight but on the first local day counts",
			in: service.BuildInsightsInput{
				Location: tokyo,
				Items:    []service.Item{createdAt("Tee", day(-30).Add(20*time.Hour), nil)},
			},
			want: service.InOut{Added: 1},
		},
		{
			name: "created just before local midnight on the day before the range doesn't",
			in: service.BuildInsightsInput{
				Location: losAngeles,
				Items:    []service.Item{createdAt("Tee", day(-29).Add(7*time.Hour), nil)},
			},
			want: service.InOut{},
		},
		{
			name: "an old acquired date beats a recent created date",
			in:   service.BuildInsightsInput{Items: []service.Item{acquiredOn(added("Coat", -1, gbp(30000)), -200)}},
			want: service.InOut{},
		},
		{
			name: "a recent acquired date beats an old created date",
			in:   service.BuildInsightsInput{Items: []service.Item{acquiredOn(added("Coat", -200, gbp(30000)), -29)}},
			want: service.InOut{Added: 1, Spend: []service.Money{{Minor: 30000, Currency: "GBP"}}},
		},
		{
			name: "left on the first day of the range and tomorrow count, the day before doesn't",
			in: service.BuildInsightsInput{
				ArchivedItems: []service.Item{
					leftOn(added("Tee", -300, nil), -29), leftOn(added("Shirt", -300, nil), 1), leftOn(added("Jumper", -300, nil), -30),
				},
			},
			want: service.InOut{Left: 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.in.Today, tt.in.Range = day(0), service.InsightsRange30d
			got := service.BuildInsights(tt.in)

			assert.Equal(t, tt.want, got.InOut)
			assert.Equal(t, tt.want.Added-tt.want.Left, got.InOut.Net())
			leaving := 0
			if got.Leaving != nil {
				leaving = got.Leaving.Count
			}
			assert.Equal(t, tt.want.Left, leaving, "In vs out and Leaving agree on what left")
		})
	}
}

func TestUnitBuildInsightsBrandsAndMaterials(t *testing.T) {
	t.Parallel()

	pct := func(n int) *int { return &n }
	branded := func(name, brand string, materials ...service.Material) service.Item {
		item := insightItem(name, "Tops", "", 0, nil)
		item.Brand = brand
		item.Materials = materials
		return item
	}
	tee := branded("Tee", "Uniqlo", service.Material{Name: "cotton"})
	jeans := branded("Jeans", "Levi's", service.Material{Name: "Cotton", Percent: pct(98)}, service.Material{Name: "Elastane", Percent: pct(2)})
	knit := branded("Knit", "Uniqlo", service.Material{Name: "Wool"}, service.Material{Name: "Nylon"}, service.Material{Name: "Viscose", Part: "lining"})
	boots := branded("Boots", "Red Wing", service.Material{Name: "Leather"})
	cap := branded("Cap", "", service.Material{Name: "Linen"})
	draft := branded("Draft polo", "Uniqlo", service.Material{Name: "Silk"})
	draft.IsDraft = true
	trucker := branded("Trucker", "levi’s", service.Material{Name: "Cotton"})
	chinos := branded("Chinos", " Levi's ", service.Material{Name: "Cotton"})

	tests := []struct {
		name          string
		in            service.BuildInsightsInput
		wantByWears   []service.BrandCount
		wantByPieces  []service.BrandCount
		wantMaterials []service.MaterialShare
		wantTopBrand  string
		wantTopMat    string
		wantTotal     int
	}{
		{
			name: "no wears still counts pieces",
			in:   service.BuildInsightsInput{Items: []service.Item{tee, knit, cap}},
			wantByPieces: []service.BrandCount{
				{Brand: "Uniqlo", Pieces: 2},
			},
			wantTotal: 3,
		},
		{
			name: "drafts count for neither pieces nor the wardrobe",
			in:   service.BuildInsightsInput{Items: []service.Item{tee, draft}, ItemWears: []service.ItemWear{wear(draft, -1)}},
			wantByPieces: []service.BrandCount{
				{Brand: "Uniqlo", Pieces: 1},
			},
			wantTotal: 1,
		},
		{
			name: "a brand typed several ways is one row under its most common spelling",
			in: service.BuildInsightsInput{
				Items:     []service.Item{jeans, trucker, chinos},
				ItemWears: []service.ItemWear{wear(trucker, -1)},
			},
			wantByWears:   []service.BrandCount{{Brand: "Levi's", Wears: 1, Pieces: 3}},
			wantByPieces:  []service.BrandCount{{Brand: "Levi's", Wears: 1, Pieces: 3}},
			wantMaterials: []service.MaterialShare{{Name: "Cotton", Percent: 100}},
			wantTopBrand:  "Levi's",
			wantTopMat:    "Cotton",
			wantTotal:     3,
		},
		{
			name: "brands by wears and pieces, materials weighted by wears",
			in: service.BuildInsightsInput{
				Items: []service.Item{tee, jeans, knit, boots, cap},
				ItemWears: []service.ItemWear{
					wear(jeans, 0), wear(jeans, -1), wear(jeans, -2), wear(tee, -1), wear(knit, -3), wear(knit, -4), wear(cap, -1), wear(boots, -90),
				},
			},
			wantByWears: []service.BrandCount{
				{Brand: "Levi's", Wears: 3, Pieces: 1},
				{Brand: "Uniqlo", Wears: 3, Pieces: 2},
			},
			wantByPieces: []service.BrandCount{
				{Brand: "Uniqlo", Wears: 3, Pieces: 2},
				{Brand: "Levi's", Wears: 3, Pieces: 1},
				{Brand: "Red Wing", Pieces: 1},
			},
			wantMaterials: []service.MaterialShare{
				{Name: "Cotton", Percent: 57},
				{Name: "Linen", Percent: 14},
				{Name: "Nylon", Percent: 14},
				{Name: "Wool", Percent: 14},
				{Name: "Elastane", Percent: 1},
			},
			wantTopBrand: "Levi's",
			wantTopMat:   "Cotton",
			wantTotal:    5,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.in.Today, tt.in.Range = day(0), service.InsightsRange30d
			got := service.BuildInsights(tt.in)

			assert.Equal(t, tt.wantByWears, got.Brands.ByWears)
			assert.Equal(t, tt.wantByPieces, got.Brands.ByPieces)
			assert.Equal(t, tt.wantMaterials, got.Materials)
			assert.Equal(t, tt.wantTopBrand, got.Facts.TopBrand)
			assert.Equal(t, tt.wantTopMat, got.Facts.TopMaterial)
			assert.Equal(t, tt.wantTotal, got.TotalItems)
		})
	}
}

func TestUnitBuildInsightsMaterials(t *testing.T) {
	t.Parallel()

	pct := func(n int) *int { return &n }
	made := func(name string, materials ...service.Material) service.Item {
		item := insightItem(name, "Tops", "", 0, nil)
		item.Materials = materials
		return item
	}
	worn := func(item service.Item, times int) []service.ItemWear {
		out := make([]service.ItemWear, times)
		for i := range out {
			out[i] = wear(item, -1)
		}
		return out
	}
	tail := []string{"Cotton", "Wool", "Linen", "Silk", "Cashmere", "Nylon", "Hemp"}
	var tailItems []service.Item
	var tailWears []service.ItemWear
	for i, name := range tail {
		item := made(name, service.Material{Name: name})
		tailItems = append(tailItems, item)
		tailWears = append(tailWears, worn(item, len(tail)-i)...)
	}
	jeans := made("Jeans", service.Material{Name: "Cotton", Percent: pct(99)}, service.Material{Name: "Elastane", Percent: pct(1)})
	stretch := made("Stretch jeans", service.Material{Name: "Cotton", Percent: pct(998)}, service.Material{Name: "Elastane", Percent: pct(2)})
	thirds := []service.Item{
		made("Shirt", service.Material{Name: "Cotton"}), made("Knit", service.Material{Name: "Wool"}), made("Tee", service.Material{Name: "Linen"}),
	}

	tests := []struct {
		name  string
		items []service.Item
		wears []service.ItemWear
		want  []service.MaterialShare
	}{
		{
			name:  "the tail past five folds into Other",
			items: tailItems,
			wears: tailWears,
			want: []service.MaterialShare{
				{Name: "Cotton", Percent: 25},
				{Name: "Wool", Percent: 21},
				{Name: "Linen", Percent: 18},
				{Name: "Silk", Percent: 14},
				{Name: "Cashmere", Percent: 11},
				{Name: "Other", Percent: 11},
			},
		},
		{
			name:  "a small share that rounds to one is kept",
			items: []service.Item{jeans},
			wears: worn(jeans, 3),
			want:  []service.MaterialShare{{Name: "Cotton", Percent: 99}, {Name: "Elastane", Percent: 1}},
		},
		{
			name:  "a share that rounds to zero is dropped",
			items: []service.Item{stretch},
			wears: worn(stretch, 3),
			want:  []service.MaterialShare{{Name: "Cotton", Percent: 100}},
		},
		{
			name:  "even thirds still add up to 100",
			items: thirds,
			wears: slices.Concat(worn(thirds[0], 1), worn(thirds[1], 1), worn(thirds[2], 1)),
			want:  []service.MaterialShare{{Name: "Cotton", Percent: 34}, {Name: "Linen", Percent: 33}, {Name: "Wool", Percent: 33}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildInsights(service.BuildInsightsInput{Today: day(0), Range: service.InsightsRange30d, Items: tt.items, ItemWears: tt.wears})

			assert.Equal(t, tt.want, got.Materials)
			total := 0
			for _, m := range got.Materials {
				total += m.Percent
			}
			assert.Equal(t, 100, total)
		})
	}
}

func TestUnitBuildInsightsGhosts(t *testing.T) {
	t.Parallel()

	coat := insightItem("Coat", "Outerwear", "", 1, nil)
	scarf := insightItem("Scarf", "Accessories", "", 1, nil)
	shirt := insightItem("Shirt", "Tops", "", 0, nil)

	tests := []struct {
		name     string
		items    []service.Item
		lastWorn map[uuid.UUID]time.Time
		wantName []string
		wantDays []int
	}{
		{
			name:     "never worn first, then the longest unworn",
			items:    []service.Item{coat, scarf, shirt},
			lastWorn: map[uuid.UUID]time.Time{coat.ID: day(-45), scarf.ID: day(-120)},
			wantName: []string{"Shirt", "Scarf", "Coat"},
			wantDays: []int{0, 120, 45},
		},
		{
			name:     "all dormant, longest unworn first",
			items:    []service.Item{coat, scarf},
			lastWorn: map[uuid.UUID]time.Time{coat.ID: day(-31), scarf.ID: day(-365)},
			wantName: []string{"Scarf", "Coat"},
			wantDays: []int{365, 31},
		},
		{
			name:     "a zero last-worn date counts as never worn",
			items:    []service.Item{coat, shirt},
			lastWorn: map[uuid.UUID]time.Time{coat.ID: {}, shirt.ID: day(-60)},
			wantName: []string{"Coat", "Shirt"},
			wantDays: []int{0, 60},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildInsights(service.BuildInsightsInput{Today: day(0), Range: service.InsightsRange30d, Items: tt.items, LastWorn: tt.lastWorn})

			var names []string
			var days []int
			for _, g := range got.Ghosts {
				names = append(names, g.Item.Name)
				days = append(days, g.DaysUnworn)
			}
			assert.Equal(t, tt.wantName, names)
			assert.Equal(t, tt.wantDays, days)
		})
	}
}
