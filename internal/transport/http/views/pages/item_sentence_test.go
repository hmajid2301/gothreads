package pages_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitItemSentence(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	monday := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	gbp := func(minor int64) *service.NetCost {
		return &service.NetCost{Net: service.Money{Minor: minor, Currency: "GBP"}}
	}

	tests := []struct {
		name string
		in   pages.ItemSentenceInput
		want string
	}{
		{name: "never worn", in: pages.ItemSentenceInput{Net: gbp(14000), Today: today}, want: "Not worn yet."},
		{
			name: "once today",
			in:   pages.ItemSentenceInput{WearCount: 1, FirstWorn: today, LastWorn: today, Today: today},
			want: "Worn once, today.",
		},
		{
			name: "twice with a weekday",
			in:   pages.ItemSentenceInput{WearCount: 2, FirstWorn: time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), LastWorn: monday, Today: today},
			want: "Worn twice since November 2026, most recently on Monday.",
		},
		{
			name: "well worn with a price still to pay off",
			in:   pages.ItemSentenceInput{WearCount: 23, FirstWorn: time.Date(2025, 3, 2, 0, 0, 0, 0, time.UTC), LastWorn: monday, Net: gbp(14000), Today: today},
			want: "Worn 23 times since March 2025, most recently on Monday. £6.09 a wear, so 117 more and it's paid itself off.",
		},
		{
			name: "a few wears to go are spelt out",
			in:   pages.ItemSentenceInput{WearCount: 9, FirstWorn: monday, LastWorn: monday, Net: gbp(1400), Today: today},
			want: "Worn 9 times since December 2026, most recently on Monday. £1.56 a wear, so five more and it's paid itself off.",
		},
		{
			name: "archived or sold drops the wears to go",
			in:   pages.ItemSentenceInput{WearCount: 9, FirstWorn: monday, LastWorn: monday, Net: gbp(1400), Today: today, Retired: true},
			want: "Worn 9 times since December 2026, most recently on Monday. £1.56 a wear.",
		},
		{
			name: "paid off",
			in:   pages.ItemSentenceInput{WearCount: 10, FirstWorn: monday, LastWorn: monday, Net: gbp(800), Today: today},
			want: "Worn 10 times since December 2026, most recently on Monday. £0.80 a wear, and it's paid itself off.",
		},
		{
			name: "no price drops the cost",
			in:   pages.ItemSentenceInput{WearCount: 3, FirstWorn: monday, LastWorn: monday, Today: today},
			want: "Worn 3 times since December 2026, most recently on Monday.",
		},
		{
			name: "a week ago uses the date",
			in:   pages.ItemSentenceInput{WearCount: 2, FirstWorn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), LastWorn: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), Today: today},
			want: "Worn twice since December 2026, most recently on 9 Dec.",
		},
		{
			name: "another year shows the year",
			in:   pages.ItemSentenceInput{WearCount: 1, FirstWorn: time.Date(2025, 12, 20, 0, 0, 0, 0, time.UTC), LastWorn: time.Date(2025, 12, 20, 0, 0, 0, 0, time.UTC), Today: today},
			want: "Worn once, on 20 Dec 2025.",
		},
		{
			name: "a count without wear dates",
			in:   pages.ItemSentenceInput{WearCount: 4, Today: today},
			want: "Worn 4 times.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, pages.ItemSentenceText(tt.in))
		})
	}
}
