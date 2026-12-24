package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitLeaving(t *testing.T) {
	t.Parallel()

	since := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	inRange := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		items []service.Item
		check func(t *testing.T, got *service.LeavingSummary)
	}{
		{
			name:  "nothing in range",
			items: []service.Item{leftItem(leftItemInput{leftOn: since.AddDate(0, 0, -1)}), {Name: "No date", Archived: true}},
			check: func(t *testing.T, got *service.LeavingSummary) {
				t.Helper()
				assert.Nil(t, got)
			},
		},
		{
			name: "range cut on left on",
			items: []service.Item{
				leftItem(leftItemInput{leftOn: since}),
				leftItem(leftItemInput{leftOn: since.AddDate(0, 0, -1)}),
			},
			check: func(t *testing.T, got *service.LeavingSummary) {
				t.Helper()
				assert.Equal(t, 1, got.Count)
			},
		},
		{
			name: "recovered money per currency",
			items: []service.Item{
				leftItem(leftItemInput{leftOn: inRange, dest: "sold", amount: &service.Money{Minor: 3500, Currency: "GBP"}}),
				leftItem(leftItemInput{leftOn: inRange, dest: "returned", amount: &service.Money{Minor: 8500, Currency: "GBP"}}),
				leftItem(leftItemInput{leftOn: inRange, dest: "sold", amount: &service.Money{Minor: 3000, Currency: "EUR"}}),
			},
			check: func(t *testing.T, got *service.LeavingSummary) {
				t.Helper()
				assert.Equal(t, []service.Money{{Minor: 12000, Currency: "GBP"}, {Minor: 3000, Currency: "EUR"}}, got.Recovered)
			},
		},
		{
			name: "counts include none",
			items: []service.Item{
				leftItem(leftItemInput{leftOn: inRange, dest: "donated", why: "doesnt_fit"}),
				leftItem(leftItemInput{leftOn: inRange, dest: "donated"}),
				leftItem(leftItemInput{leftOn: inRange, why: "worn_out"}),
			},
			check: func(t *testing.T, got *service.LeavingSummary) {
				t.Helper()
				assert.Equal(t, []service.ReasonCount{
					{Value: "donated", Label: "Donated", Count: 2},
					{Value: "none", Label: "No destination", Count: 1},
				}, got.ByDest)
				assert.Equal(t, []service.ReasonCount{
					{Value: "worn_out", Label: "Worn out", Count: 1},
					{Value: "doesnt_fit", Label: "Doesn't fit", Count: 1},
					{Value: "none", Label: "No reason given", Count: 1},
				}, got.ByWhy)
			},
		},
		{
			name: "kept days use acquired, else created, clamped at zero",
			items: []service.Item{
				leftItem(leftItemInput{leftOn: inRange, category: "Tops", acquired: new(inRange.AddDate(0, 0, -100))}),
				leftItem(leftItemInput{leftOn: inRange, category: "Tops", created: inRange.AddDate(0, 0, -200)}),
				leftItem(leftItemInput{leftOn: inRange, category: "Outerwear", acquired: new(inRange.AddDate(0, 0, 30))}),
			},
			check: func(t *testing.T, got *service.LeavingSummary) {
				t.Helper()
				assert.Equal(t, []service.CategoryKept{
					{Category: "Outerwear", AvgDays: 0, Count: 1},
					{Category: "Tops", AvgDays: 150, Count: 2},
				}, got.KeptDays)
			},
		},
		{
			name: "average wears and unworn",
			items: []service.Item{
				leftItem(leftItemInput{leftOn: inRange, wears: 0}),
				leftItem(leftItemInput{leftOn: inRange, wears: 3}),
				leftItem(leftItemInput{leftOn: inRange, wears: 6}),
			},
			check: func(t *testing.T, got *service.LeavingSummary) {
				t.Helper()
				assert.InDelta(t, 3.0, got.AvgWears, 0.001)
				assert.Equal(t, 1, got.LeftUnworn)
				assert.Empty(t, got.Recovered)
			},
		},
		{
			name: "recent holds at most five, newest first, with net and per wear",
			items: []service.Item{
				named(leftItem(leftItemInput{leftOn: inRange.AddDate(0, 0, 1), wears: 10, price: &service.Money{Minor: 8000, Currency: "GBP"}, dest: "sold", amount: &service.Money{Minor: 3000, Currency: "GBP"}}), "Coat"),
				named(leftItem(leftItemInput{leftOn: inRange.AddDate(0, 0, 2)}), "Unpriced"),
				named(leftItem(leftItemInput{leftOn: inRange, price: &service.Money{Minor: 2000, Currency: "GBP"}}), "Unworn"),
				named(leftItem(leftItemInput{leftOn: inRange.AddDate(0, 0, 3)}), "Newest"),
				named(leftItem(leftItemInput{leftOn: inRange.AddDate(0, 0, -1)}), "Oldest"),
				named(leftItem(leftItemInput{leftOn: inRange.AddDate(0, 0, 1)}), "Boots"),
			},
			check: func(t *testing.T, got *service.LeavingSummary) {
				t.Helper()
				names := make([]string, len(got.Recent))
				for i, r := range got.Recent {
					names[i] = r.Item.Name
				}
				assert.Equal(t, []string{"Newest", "Unpriced", "Boots", "Coat", "Unworn"}, names)
				assert.Nil(t, got.Recent[0].Net, "no price, no net")
				assert.Nil(t, got.Recent[0].PerWear)
				coat := got.Recent[3]
				require.NotNil(t, coat.Net)
				assert.Equal(t, service.Money{Minor: 5000, Currency: "GBP"}, coat.Net.Net)
				require.NotNil(t, coat.PerWear)
				assert.Equal(t, service.Money{Minor: 500, Currency: "GBP"}, *coat.PerWear)
				require.NotNil(t, got.Recent[4].Net)
				assert.Nil(t, got.Recent[4].PerWear, "no wears, no per wear")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.Leaving(tt.items, since)

			tt.check(t, got)
		})
	}
}

type leftItemInput struct {
	leftOn   time.Time
	dest     string
	why      string
	amount   *service.Money
	category string
	acquired *time.Time
	created  time.Time
	wears    int
	price    *service.Money
}

func leftItem(in leftItemInput) service.Item {
	leftOn := in.leftOn
	return service.Item{
		ID: uuid.Must(uuid.NewV7()), Name: "Gone", Category: in.category, Archived: true, WearCount: in.wears, Price: in.price,
		AcquiredOn: in.acquired, CreatedAt: in.created,
		Archive: service.ArchiveDetails{Destination: in.dest, Why: in.why, Amount: in.amount, LeftOn: &leftOn},
	}
}

func named(item service.Item, name string) service.Item {
	item.Name = name
	return item
}
