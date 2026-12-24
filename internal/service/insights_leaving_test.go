package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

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
}

func leftItem(in leftItemInput) service.Item {
	leftOn := in.leftOn
	return service.Item{
		ID: uuid.Must(uuid.NewV7()), Name: "Gone", Category: in.category, Archived: true, WearCount: in.wears,
		AcquiredOn: in.acquired, CreatedAt: in.created,
		Archive: service.ArchiveDetails{Destination: in.dest, Why: in.why, Amount: in.amount, LeftOn: &leftOn},
	}
}
