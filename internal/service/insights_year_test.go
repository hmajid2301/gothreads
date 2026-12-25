package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitReviewYears(t *testing.T) {
	t.Parallel()

	today := date(2026, 12, 25)

	tests := []struct {
		name        string
		itemWears   []service.ItemWear
		outfitWears []service.OutfitWear
		want        []int
	}{
		{name: "starts at the first item wear", itemWears: []service.ItemWear{{WornOn: date(2025, 3, 1)}, {WornOn: date(2022, 12, 31)}}, want: []int{2022, 2023, 2024, 2025, 2026}},
		{name: "an outfit wear counts", outfitWears: []service.OutfitWear{{WornOn: date(2025, 1, 1)}}, want: []int{2025, 2026}},
		{name: "the earlier of item and outfit wears", itemWears: []service.ItemWear{{WornOn: date(2025, 6, 1)}}, outfitWears: []service.OutfitWear{{WornOn: date(2024, 2, 1)}}, want: []int{2024, 2025, 2026}},
		{name: "wears only this year", itemWears: []service.ItemWear{{WornOn: date(2026, 1, 1)}}, want: []int{2026}},
		{name: "no wears is just this year", want: []int{2026}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.ReviewYears(service.ReviewYearsInput{Today: today, ItemWears: tt.itemWears, OutfitWears: tt.outfitWears}))
		})
	}
}

func TestUnitReviewSoFar(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		today time.Time
		year  int
		want  bool
	}{
		{name: "current year before 31 Dec", today: date(2026, 12, 25), year: 2026, want: true},
		{name: "current year on 31 Dec", today: date(2026, 12, 31), year: 2026, want: false},
		{name: "a past year", today: date(2026, 3, 1), year: 2025, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.ReviewSoFar(tt.today, tt.year))
		})
	}
}

func TestUnitBuildYearReviewDays(t *testing.T) {
	t.Parallel()

	tee := yearItem("Tee", "White")
	loved := service.Outfit{ID: uuid.Must(uuid.NewV4()), Name: "Loved", ManualRating: ptr(8)}
	fine := service.Outfit{ID: uuid.Must(uuid.NewV4()), Name: "Fine", ManualRating: ptr(7)}

	tests := []struct {
		name  string
		in    service.BuildYearReviewInput
		check func(t *testing.T, got service.YearReview)
	}{
		{
			name: "nothing logged in the year",
			in: service.BuildYearReviewInput{
				Today: date(2026, 12, 25), Year: 2025, Items: []service.Item{tee},
				ItemWears: []service.ItemWear{{ItemID: tee.ID, WornOn: date(2026, 1, 3)}},
			},
			check: func(t *testing.T, got service.YearReview) {
				t.Helper()
				assert.Nil(t, got.Days)
				assert.Equal(t, 2025, got.Year)
				assert.False(t, got.SoFar)
			},
		},
		{
			name: "counts days in the year and finds the latest longest run",
			in: service.BuildYearReviewInput{
				Today: date(2026, 12, 25), Year: 2026, Items: []service.Item{tee},
				ItemWears: []service.ItemWear{
					{ItemID: tee.ID, WornOn: date(2025, 12, 30)}, {ItemID: tee.ID, WornOn: date(2025, 12, 31)},
					{ItemID: tee.ID, WornOn: date(2026, 1, 1)}, {ItemID: tee.ID, WornOn: date(2026, 1, 2)},
					{ItemID: tee.ID, WornOn: date(2026, 9, 2)}, {ItemID: tee.ID, WornOn: date(2026, 9, 3)},
					{ItemID: tee.ID, WornOn: date(2026, 9, 3)},
				},
				OutfitWears: []service.OutfitWear{{OutfitID: fine.ID, WornOn: date(2026, 5, 5)}},
			},
			check: func(t *testing.T, got service.YearReview) {
				t.Helper()
				require.NotNil(t, got.Days)
				assert.True(t, got.SoFar)
				assert.Equal(t, 5, got.Days.Logged)
				assert.Equal(t, service.DayRun{Days: 2, From: date(2026, 9, 2), To: date(2026, 9, 3)}, got.Days.Run)
			},
		},
		{
			name: "cells: rated, travelling, future and outside the year",
			in: service.BuildYearReviewInput{
				Today: date(2026, 12, 25), Year: 2026, Items: []service.Item{tee}, Outfits: []service.Outfit{loved, fine},
				ItemWears: []service.ItemWear{{ItemID: tee.ID, WornOn: date(2026, 1, 5)}, {ItemID: tee.ID, WornOn: date(2026, 6, 10)}},
				OutfitWears: []service.OutfitWear{
					{OutfitID: loved.ID, WornOn: date(2026, 3, 3)}, {OutfitID: fine.ID, WornOn: date(2026, 3, 4)},
					{OutfitID: loved.ID, WornOn: date(2026, 6, 11)},
				},
				Trips: []service.TripSpan{{Depart: date(2026, 6, 10), Return: date(2026, 6, 12)}},
			},
			check: func(t *testing.T, got service.YearReview) {
				t.Helper()
				require.NotNil(t, got.Days)
				assert.True(t, got.Days.HasRated)
				assert.True(t, got.Days.HasTravel)
				weeks := got.Days.Weeks
				assert.Len(t, weeks, 53)
				assert.Equal(t, date(2025, 12, 29), weeks[0][0].Day, "weeks start on the Monday on or before 1 Jan")
				assert.Equal(t, service.YearDayOutside, weeks[0][0].Kind)
				assert.Equal(t, service.YearDayNone, weeks[0][3].Kind, "1 Jan not logged")
				kinds := map[time.Time]service.YearDayKind{}
				for _, week := range weeks {
					for _, d := range week {
						kinds[d.Day] = d.Kind
					}
				}
				assert.Equal(t, service.YearDayLogged, kinds[date(2026, 1, 5)])
				assert.Equal(t, service.YearDayRated, kinds[date(2026, 3, 3)])
				assert.Equal(t, service.YearDayLogged, kinds[date(2026, 3, 4)], "a 7 is not rated 8+")
				assert.Equal(t, service.YearDayTravelling, kinds[date(2026, 6, 10)])
				assert.Equal(t, service.YearDayTravelling, kinds[date(2026, 6, 11)], "travelling beats rated")
				assert.Equal(t, service.YearDayTravelling, kinds[date(2026, 6, 12)], "travelling without a log")
				assert.Equal(t, service.YearDayNone, kinds[date(2026, 12, 25)])
				assert.Equal(t, service.YearDayFuture, kinds[date(2026, 12, 26)])
				assert.Equal(t, service.YearDayOutside, kinds[date(2027, 1, 3)])
			},
		},
		{
			name: "a leap year that starts on Monday has 53 columns and no rated legend",
			in: service.BuildYearReviewInput{
				Today: date(2026, 12, 25), Year: 2024, Items: []service.Item{tee}, Outfits: []service.Outfit{fine},
				OutfitWears: []service.OutfitWear{{OutfitID: fine.ID, WornOn: date(2024, 2, 29)}},
			},
			check: func(t *testing.T, got service.YearReview) {
				t.Helper()
				require.NotNil(t, got.Days)
				assert.Len(t, got.Days.Weeks, 53)
				assert.Equal(t, date(2024, 1, 1), got.Days.Weeks[0][0].Day)
				assert.False(t, got.Days.HasRated)
				assert.False(t, got.Days.HasTravel)
			},
		},
		{
			name: "a leap year that starts on Sunday has 54 columns",
			in: service.BuildYearReviewInput{
				Today: date(2026, 12, 25), Year: 2012, Items: []service.Item{tee},
				ItemWears: []service.ItemWear{{ItemID: tee.ID, WornOn: date(2012, 2, 2)}},
			},
			check: func(t *testing.T, got service.YearReview) {
				t.Helper()
				require.NotNil(t, got.Days)
				assert.Len(t, got.Days.Weeks, 54)
				assert.Equal(t, date(2011, 12, 26), got.Days.Weeks[0][0].Day)
				assert.Equal(t, service.YearDayNone, got.Days.Weeks[0][6].Kind, "1 Jan 2012 sits alone in the first column")
				assert.Equal(t, service.YearDayNone, got.Days.Weeks[53][0].Kind, "31 Dec 2012 is a Monday")
				assert.Equal(t, service.YearDayOutside, got.Days.Weeks[53][1].Kind)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, service.BuildYearReview(tt.in))
		})
	}
}

func TestUnitBuildYearReviewUniform(t *testing.T) {
	t.Parallel()

	shirt, jeans, boots := yearItem("Chambray Shirt", "Light blue"), yearItem("Dark Jeans", "Navy"), yearItem("Brown Boots", "Brown")
	tee, chinos, trainers := yearItem("White Tee", "White"), yearItem("Stone Chinos", "Beige"), yearItem("Court Trainers", "White")
	coat := yearItem("Navy Coat", "Navy")
	group := uuid.Must(uuid.NewV4())
	teeA, teeB := yearItem("Grey Tee", "Grey"), yearItem("Grey Tee", "Grey")
	teeA.GroupID, teeB.GroupID = &group, &group
	rated := func(n int) service.Outfit {
		return service.Outfit{ID: uuid.Must(uuid.NewV4()), ManualRating: ptr(n)}
	}
	r9, r8, r7 := rated(9), rated(8), rated(7)

	tests := []struct {
		name  string
		in    service.BuildYearReviewInput
		check func(t *testing.T, got *service.YearUniform)
	}{
		{
			name: "fewer than 3 days sharing a triple hides the chapter",
			in:   yearInput(dayWears(date(2026, 1, 5), shirt, jeans, boots), dayWears(date(2026, 1, 6), shirt, jeans, boots)),
			check: func(t *testing.T, got *service.YearUniform) {
				t.Helper()
				assert.Nil(t, got)
			},
		},
		{
			name: "the triple worn on most days, with a near-duplicate skipped for runner-up",
			in: yearInput(
				dayWears(date(2026, 1, 5), shirt, jeans, boots, coat),
				dayWears(date(2026, 1, 6), shirt, jeans, boots, coat),
				dayWears(date(2026, 1, 12), shirt, jeans, boots),
				dayWears(date(2026, 1, 10), tee, chinos, trainers),
				dayWears(date(2026, 1, 17), tee, chinos, trainers),
			),
			check: func(t *testing.T, got *service.YearUniform) {
				t.Helper()
				require.NotNil(t, got)
				assert.Equal(t, 3, got.Days)
				assert.ElementsMatch(t, []string{"Chambray Shirt", "Dark Jeans", "Brown Boots"}, itemNames(got.Items))
				assert.Equal(t, 2, got.RunnerUpDays)
				assert.ElementsMatch(t, []string{"White Tee", "Stone Chinos", "Court Trainers"}, itemNames(got.RunnerUp))
				require.NotNil(t, got.Monday)
				assert.Equal(t, 2, got.Monday.Days)
				require.NotNil(t, got.Saturday)
				assert.Equal(t, 2, got.Saturday.Days)
				assert.Subset(t, []string{"White Tee", "Stone Chinos", "Court Trainers"}, []string{got.Saturday.A.Name, got.Saturday.B.Name}, "the three pairs tie, so any pair from the Saturday triple")
				assert.Nil(t, got.Rating)
			},
		},
		{
			name: "a tie goes to the most recent triple",
			in: yearInput(
				dayWears(date(2026, 1, 5), shirt, jeans, boots), dayWears(date(2026, 1, 6), shirt, jeans, boots), dayWears(date(2026, 1, 7), shirt, jeans, boots),
				dayWears(date(2026, 2, 5), tee, chinos, trainers), dayWears(date(2026, 2, 6), tee, chinos, trainers), dayWears(date(2026, 2, 7), tee, chinos, trainers),
			),
			check: func(t *testing.T, got *service.YearUniform) {
				t.Helper()
				require.NotNil(t, got)
				assert.ElementsMatch(t, []string{"White Tee", "Stone Chinos", "Court Trainers"}, itemNames(got.Items))
				assert.ElementsMatch(t, []string{"Chambray Shirt", "Dark Jeans", "Brown Boots"}, itemNames(got.RunnerUp))
			},
		},
		{
			name: "the trio reads top to bottom",
			in: func() service.BuildYearReviewInput {
				top, bottom, shoe := yearItem("Oxford", "White"), yearItem("Chinos", "Beige"), yearItem("Loafers", "Brown")
				top.Category, bottom.Category, shoe.Category = "Tops", "Bottoms", "Shoes"
				return yearInput(dayWears(date(2026, 3, 2), shoe, top, bottom), dayWears(date(2026, 3, 3), bottom, shoe, top), dayWears(date(2026, 3, 4), top, shoe, bottom))
			}(),
			check: func(t *testing.T, got *service.YearUniform) {
				t.Helper()
				require.NotNil(t, got)
				assert.Equal(t, []string{"Oxford", "Chinos", "Loafers"}, itemNames(got.Items))
			},
		},
		{
			name: "copies of one garment count as one item",
			in: yearInput(
				dayWears(date(2026, 1, 5), teeA, jeans, boots), dayWears(date(2026, 1, 6), teeB, jeans, boots), dayWears(date(2026, 1, 7), teeA, jeans, boots),
			),
			check: func(t *testing.T, got *service.YearUniform) {
				t.Helper()
				require.NotNil(t, got)
				assert.Equal(t, 3, got.Days)
				assert.ElementsMatch(t, []string{"Grey Tee", "Dark Jeans", "Brown Boots"}, itemNames(got.Items))
			},
		},
		{
			name: "two rated days are not enough for a rating line",
			in: withOutfits(yearInput(
				dayWears(date(2026, 1, 5), shirt, jeans, boots), dayWears(date(2026, 1, 6), shirt, jeans, boots), dayWears(date(2026, 1, 7), shirt, jeans, boots),
			), []service.Outfit{r9, r8}, []service.OutfitWear{{OutfitID: r9.ID, WornOn: date(2026, 1, 5)}, {OutfitID: r8.ID, WornOn: date(2026, 1, 6)}}),
			check: func(t *testing.T, got *service.YearUniform) {
				t.Helper()
				require.NotNil(t, got)
				assert.Nil(t, got.Rating)
			},
		},
		{
			name: "three rated days give the average and the minimum",
			in: withOutfits(yearInput(
				dayWears(date(2026, 1, 5), shirt, jeans, boots), dayWears(date(2026, 1, 6), shirt, jeans, boots), dayWears(date(2026, 1, 7), shirt, jeans, boots),
				dayWears(date(2026, 1, 8), shirt, jeans, boots),
			), []service.Outfit{r9, r8, r7, {ID: uuid.Must(uuid.NewV4())}}, []service.OutfitWear{
				{OutfitID: r9.ID, WornOn: date(2026, 1, 5)}, {OutfitID: r8.ID, WornOn: date(2026, 1, 6)}, {OutfitID: r7.ID, WornOn: date(2026, 1, 7)},
				{OutfitID: r9.ID, WornOn: date(2026, 2, 7)},
			}),
			check: func(t *testing.T, got *service.YearUniform) {
				t.Helper()
				require.NotNil(t, got)
				require.NotNil(t, got.Rating)
				assert.Equal(t, 3, got.Rating.Days)
				assert.Equal(t, 7, got.Rating.Min)
				assert.InDelta(t, 8.0, got.Rating.Avg, 0.001)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, service.BuildYearReview(tt.in).Uniform)
		})
	}
}

func TestUnitBuildYearReviewColour(t *testing.T) {
	t.Parallel()

	navy, grey := yearItem("Navy Jumper", "Navy"), yearItem("Grey Tee", "Grey")
	matched := service.Item{ID: uuid.Must(uuid.NewV4()), Name: "Olive Jacket", Color: "olive green"}
	gone := yearItem("Old Navy Coat", "Navy")
	gone.Archived = true
	plain := service.Item{ID: uuid.Must(uuid.NewV4()), Name: "No colour"}

	tests := []struct {
		name  string
		in    service.BuildYearReviewInput
		check func(t *testing.T, got *service.YearColour)
	}{
		{
			name: "no swatches hides the chapter",
			in:   yearInput(dayWears(date(2026, 1, 5), plain)),
			check: func(t *testing.T, got *service.YearColour) {
				t.Helper()
				assert.Nil(t, got)
			},
		},
		{
			name: "shares by wear, by month, with the peak and the least worn",
			in: yearInput(
				dayWears(date(2026, 1, 5), navy, plain), dayWears(date(2026, 1, 6), navy, gone),
				dayWears(date(2026, 2, 5), grey, navy), dayWears(date(2026, 2, 6), matched, grey),
				dayWears(date(2026, 3, 1), grey),
				dayWears(date(2025, 12, 31), matched),
			),
			check: func(t *testing.T, got *service.YearColour) {
				t.Helper()
				require.NotNil(t, got)
				assert.Equal(t, service.SwatchShare{Swatch: "Navy", Wears: 4, Pct: 50}, got.Top, "archived wears count; no-colour wears don't")
				assert.Equal(t, []service.SwatchShare{
					{Swatch: "Navy", Wears: 4, Pct: 50}, {Swatch: "Grey", Wears: 3, Pct: 38}, {Swatch: "Green", Wears: 1, Pct: 13},
				}, got.Shares)
				require.Len(t, got.Months, 12)
				assert.Equal(t, []service.SwatchShare{{Swatch: "Navy", Wears: 3, Pct: 100}}, got.Months[0].Shares)
				assert.Equal(t, []service.SwatchShare{
					{Swatch: "Navy", Wears: 1, Pct: 25}, {Swatch: "Grey", Wears: 2, Pct: 50}, {Swatch: "Green", Wears: 1, Pct: 25},
				}, got.Months[1].Shares)
				assert.Empty(t, got.Months[3].Shares)
				require.NotNil(t, got.Peak)
				assert.Equal(t, service.MonthShare{Month: time.January, Pct: 100}, *got.Peak)
				require.NotNil(t, got.Least)
				assert.Equal(t, "Green", got.Least.Swatch)
				require.NotNil(t, got.LeastItem)
				assert.Equal(t, "Olive Jacket", got.LeastItem.Name)
			},
		},
		{
			name: "one colour has no least worn",
			in:   yearInput(dayWears(date(2026, 1, 5), navy), dayWears(date(2026, 1, 6), gone)),
			check: func(t *testing.T, got *service.YearColour) {
				t.Helper()
				require.NotNil(t, got)
				assert.Nil(t, got.Least)
				assert.Nil(t, got.LeastItem)
				assert.Nil(t, got.Peak, "one month has no peak worth naming")
			},
		},
		{
			name: "one item carries the least worn colour",
			in:   yearInput(dayWears(date(2026, 1, 5), navy), dayWears(date(2026, 1, 6), navy), dayWears(date(2026, 1, 7), navy, gone), dayWears(date(2026, 2, 1), grey)),
			check: func(t *testing.T, got *service.YearColour) {
				t.Helper()
				require.NotNil(t, got)
				require.NotNil(t, got.Least)
				assert.Equal(t, "Grey", got.Least.Swatch)
				require.NotNil(t, got.LeastItem)
				assert.Equal(t, "Grey Tee", got.LeastItem.Name)
			},
		},
		{
			name: "two items share the least worn colour",
			in: yearInput(
				dayWears(date(2026, 1, 5), navy), dayWears(date(2026, 1, 6), navy), dayWears(date(2026, 1, 7), navy),
				dayWears(date(2026, 2, 1), grey), dayWears(date(2026, 2, 2), yearItem("Grey Socks", "Grey")),
			),
			check: func(t *testing.T, got *service.YearColour) {
				t.Helper()
				require.NotNil(t, got)
				require.NotNil(t, got.Least)
				assert.Equal(t, "Grey", got.Least.Swatch)
				assert.Nil(t, got.LeastItem)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.check(t, service.BuildYearReview(tt.in).Colour)
		})
	}
}

func TestUnitBuildInsightsReviewLink(t *testing.T) {
	t.Parallel()

	tee := yearItem("Tee", "White")
	gone := yearItem("Old Tee", "White")
	gone.Archived = true

	tests := []struct {
		name        string
		today       time.Time
		itemWears   []service.ItemWear
		outfitWears []service.OutfitWear
		want        service.ReviewLink
	}{
		{name: "December highlights this year", today: date(2026, 12, 25), want: service.ReviewLink{Year: 2026, Highlight: true, SoFar: true}},
		{name: "31 December is threaded", today: date(2026, 12, 31), want: service.ReviewLink{Year: 2026, Highlight: true}},
		{name: "mid-year is a quiet link", today: date(2026, 6, 1), want: service.ReviewLink{Year: 2026, SoFar: true}},
		{
			name: "January points at last year when it has wears", today: date(2027, 1, 10),
			itemWears: []service.ItemWear{{ItemID: gone.ID, WornOn: date(2026, 3, 3)}},
			want:      service.ReviewLink{Year: 2026, Highlight: true},
		},
		{
			name: "January counts outfit wears too", today: date(2027, 1, 10),
			outfitWears: []service.OutfitWear{{WornOn: date(2026, 12, 31)}},
			want:        service.ReviewLink{Year: 2026, Highlight: true},
		},
		{
			name: "January without last year's wears stays on this year", today: date(2027, 1, 10),
			itemWears: []service.ItemWear{{ItemID: tee.ID, WornOn: date(2027, 1, 2)}, {ItemID: tee.ID, WornOn: date(2025, 5, 5)}},
			want:      service.ReviewLink{Year: 2027, Highlight: true, SoFar: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := service.BuildInsights(service.BuildInsightsInput{
				Today: tt.today, Range: service.InsightsRange90d, Items: []service.Item{tee}, ArchivedItems: []service.Item{gone},
				ItemWears: tt.itemWears, OutfitWears: tt.outfitWears,
			})
			assert.Equal(t, tt.want, got.Review)
		})
	}
}

func ptr[T any](v T) *T {
	return &v
}

func yearItem(name, swatch string) service.Item {
	return service.Item{ID: uuid.Must(uuid.NewV4()), Name: name, ColorSwatch: swatch, CreatedAt: date(2026, 1, 1)}
}

type yearDay struct {
	on    time.Time
	items []service.Item
}

func dayWears(on time.Time, items ...service.Item) yearDay {
	return yearDay{on: on, items: items}
}

func yearInput(days ...yearDay) service.BuildYearReviewInput {
	in := service.BuildYearReviewInput{Today: date(2026, 12, 25), Year: 2026}
	seen := map[uuid.UUID]bool{}
	for _, d := range days {
		for _, item := range d.items {
			if !seen[item.ID] {
				seen[item.ID] = true
				in.Items = append(in.Items, item)
			}
			in.ItemWears = append(in.ItemWears, service.ItemWear{ItemID: item.ID, WornOn: d.on})
		}
	}
	return in
}

func withOutfits(in service.BuildYearReviewInput, outfits []service.Outfit, wears []service.OutfitWear) service.BuildYearReviewInput {
	in.Outfits, in.OutfitWears = outfits, wears
	return in
}
