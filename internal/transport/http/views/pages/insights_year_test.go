package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitInsightsYear(t *testing.T) {
	t.Parallel()

	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	item := func(name string) service.Item { return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: "Tops"} }
	shirt, jeans, boots := item("Chambray Shirt"), item("Dark Jeans"), item("Brown Boots")
	days := &service.YearDays{
		Logged: 312, Run: service.DayRun{Days: 41, From: day(9, 2), To: day(10, 12)},
		Weeks: [][]service.YearDay{{
			{Day: day(1, 1).AddDate(0, 0, -3), Kind: service.YearDayOutside}, {Day: day(1, 1), Kind: service.YearDayLogged},
			{Day: day(1, 2), Kind: service.YearDayNone}, {Day: day(12, 26), Kind: service.YearDayFuture},
		}},
	}
	uniform := &service.YearUniform{
		Items: []service.Item{shirt, jeans, boots}, Days: 23,
		RunnerUp: []service.Item{item("Oxford Shirt"), item("Selvedge Jeans"), item("Derbies")}, RunnerUpDays: 9,
		Monday: &service.ItemPair{A: shirt, B: jeans, Days: 12},
	}
	colour := &service.YearColour{
		Top:    service.SwatchShare{Swatch: "Navy", Wears: 41, Pct: 41},
		Shares: []service.SwatchShare{{Swatch: "Navy", Wears: 41, Pct: 41}, {Swatch: "Green", Wears: 2, Pct: 2}},
		Months: []service.MonthColour{{Month: time.January, Shares: []service.SwatchShare{{Swatch: "Navy", Wears: 3, Pct: 100}}}, {Month: time.February}},
		Peak:   &service.MonthShare{Month: time.November, Pct: 60},
		Least:  &service.SwatchShare{Swatch: "Green", Wears: 2, Pct: 2}, LeastItem: &service.Item{Name: "Waxed Jacket"},
	}

	tests := []struct {
		name    string
		in      service.YearReview
		want    []string
		notWant []string
		rail    int
	}{
		{
			name: "the current year reads so far, with every chapter",
			in:   service.YearReview{Year: 2026, SoFar: true, Years: []int{2025, 2026}, Days: days, Uniform: uniform, Colour: colour},
			want: []string{
				"md:text-4xl\">2026 <mark", ">so far</mark></h1>", "3 chapters", `href="/insights/2025"`, `aria-current="page"`, `href="/insights"`,
				"01 · Days you got dressed", "02 · Your uniform", "03 · Your colour",
				"312", "days logged.", "Your longest run was 41 days, from 2 Sep to 12 Oct.",
				"Thu 1 Jan: logged", "Fri 2 Jan: not logged", "Sat 26 Dec: still to come",
				"Chambray Shirt, Dark Jeans, Brown Boots. 23 days together.", "Runner-up", "Oxford Shirt + Selvedge Jeans + Derbies", "Mondays", "12 Mondays",
				"41%", "navy. It peaked in November, at 60% of that month&#39;s wears.", "Least worn: green, at 2% of wears. The Waxed Jacket carries all of it.",
				"bg-swatch-navy", `style="width: 41%;"`, `style="height: 100%;"`,
				"data-year-review", `x-ref="days"`, `href="#colour"`, "snap-start",
			},
			notWant: []string{"Rated 8+", "Travelling", "Saturdays", "average rating", "Nothing logged"},
			rail:    3,
		},
		{
			name: "a past year is threaded, with the rating line and legend",
			in: service.YearReview{
				Year: 2025, Years: []int{2025, 2026},
				Days: &service.YearDays{Logged: 1, HasRated: true, HasTravel: true, Weeks: days.Weeks},
				Uniform: &service.YearUniform{
					Items: uniform.Items, Days: 3, Rating: &service.UniformRating{Avg: 8.4, Min: 7, Days: 3},
					Saturday: &service.ItemPair{A: shirt, B: boots, Days: 2},
				},
			},
			want:    []string{"md:text-4xl\">2025, <mark", ">threaded</mark></h1>", "2 chapters", "1", "day logged.", "Rated 8+", "Travelling", "Chambray Shirt, Dark Jeans, Brown Boots. 3 days, average rating 8.4, and never lower than 7.", "Saturdays", "Chambray Shirt + Brown Boots"},
			notWant: []string{"so far", "Your longest run", "Your colour", `href="#colour"`, "together.", "Runner-up"},
			rail:    2,
		},
		{
			name:    "a year with nothing logged",
			in:      service.YearReview{Year: 2025, Years: []int{2025, 2026}},
			want:    []string{"2025, threaded", "Nothing logged in 2025.", `href="/insights/2026"`},
			notWant: []string{"chapters", "Days you got dressed", `aria-label="Chapters"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.InsightsYear(tt.in))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			assert.Equal(t, tt.rail*2, strings.Count(html, `:aria-current="current === `), "rail and bar both list each chapter")
			assert.NotContains(t, html, ":class", "htmx snapshots this page for Back, so Alpine toggles attributes, not classes")
		})
	}
}

func TestUnitInsightsYearMoreChapters(t *testing.T) {
	t.Parallel()

	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	gbp := func(minor int64) service.Money { return service.Money{Minor: minor, Currency: "GBP"} }
	item := func(name, category string) service.Item {
		return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: category}
	}
	suit, tee, runners := item("Navy Check Suit", "Outerwear"), item("White Crew Tee", "Tops"), item("Grey Runners", "Shoes")
	left := func(name, why, dest string, amount *service.Money) service.Item {
		i := item(name, "Tops")
		i.Archived = true
		i.Archive = service.ArchiveDetails{Why: why, Destination: dest, Amount: amount, LeftOn: ptr(day(9, 1))}
		return i
	}
	days := &service.YearDays{Logged: 300}
	money := &service.YearMoney{
		PerWear: gbp(94), Previous: ptr(gbp(162)), Spent: gbp(214000), GotBack: gbp(14200),
		Hardest: []service.ItemPerWear{{Item: tee, Wears: 120, PerWear: gbp(12)}},
		Paying:  []service.ItemPerWear{{Item: suit, Wears: 4, PerWear: gbp(12475)}},
	}
	lisbon := service.TripSpan{Destination: "Lisbon", Depart: day(5, 14), Return: day(5, 19)}
	road := &service.YearRoad{
		Trips:     []service.YearTrip{{Span: lisbon, CameAlong: 14, Worn: 11}, {Span: service.TripSpan{Destination: "Leeds", Depart: day(8, 1)}}},
		CameAlong: 14, NeverWorn: 3, Stowaway: &service.Stowaway{Item: runners, Trips: 2},
	}
	goodbyes := &service.YearGoodbyes{Count: 3, WornOut: 1, Items: []service.Item{
		left("Old Runners", "worn_out", "recycled", nil),
		left("Slim Jeans", "doesnt_fit", "sold", ptr(gbp(2200))),
		left("Mystery Scarf", "", "", nil),
	}}
	next := &service.YearNext{
		CostPerWear: &service.CostPerWearResolution{Item: suit, Wears: 6, Target: gbp(5000)},
		Colour:      &service.ColourResolution{Swatch: "Olive", Days: 6, Pct: 2},
		Packing:     &service.PackingResolution{Item: runners, Trips: 2},
	}

	tests := []struct {
		name    string
		in      service.YearReview
		want    []string
		notWant []string
		rail    int
	}{
		{
			name: "every chapter, numbered after the first three",
			in:   service.YearReview{Year: 2026, SoFar: true, Days: days, Money: money, Road: road, Goodbyes: goodbyes, Next: next},
			want: []string{
				"5 chapters", "02 · Money well worn", "03 · On the road", "04 · Goodbyes", "05 · Next year",
				"£0.94", "average cost per wear, down from £1.62.", "You spent £2,140 and got £142 back.",
				"Hardest workers", "White Crew Tee", "£0.12", "Still paying off", "Navy Check Suit", "£124.75",
				"2 trips, 14 pieces packed, 3 never worn.", "Lisbon · May", "11 of 14 worn", `style="width: 79%;"`, "Leeds · Aug", "Nothing packed",
				"The Grey Runners came along every time and never came out.",
				"3 pieces left this year. 1 was worn out, which is the good way to go.",
				"Old Runners · worn out", "recycled", "Slim Jeans · doesn&#39;t fit", "sold £22", "Mystery Scarf",
				"Three things to try in 2027.",
				"Wear the Navy Check Suit 6 more times and it drops under £50 a wear.",
				"One more olive piece: you wore olive on only 2% of days.",
				"Pack one pair of shoes fewer. You never wore the Grey Runners.",
				"bg-primary text-ink", "bg-info text-ink", "bg-primary-light text-ink", "bg-card text-foreground",
				`href="#money"`, `href="#road"`, `href="#goodbyes"`, `href="#next"`,
			},
			notWant: []string{"Same again next year.", "Share my year"},
			rail:    5,
		},
		{
			name: "a past year with sparse data",
			in: service.YearReview{
				Year: 2025, Days: days,
				Money:    &service.YearMoney{PerWear: gbp(300), Previous: ptr(gbp(250)), Spent: gbp(0), GotBack: gbp(0)},
				Road:     &service.YearRoad{Trips: []service.YearTrip{{Span: lisbon, CameAlong: 2, Worn: 2}}, CameAlong: 2},
				Goodbyes: &service.YearGoodbyes{Count: 2, WornOut: 2, Items: []service.Item{left("Slim Jeans", "", "returned", ptr(gbp(6900))), left("Old Scarf", "", "", ptr(gbp(800)))}},
				Next: &service.YearNext{
					CostPerWear: &service.CostPerWearResolution{Item: suit, Wears: 1, Target: gbp(2000)},
					Colour:      &service.ColourResolution{Swatch: "Grey", Pct: 0},
				},
			},
			want: []string{
				"£3.00", "average cost per wear, up from £2.50.", "1 trip, 2 pieces packed, every one worn.",
				"2 pieces left in 2025. 2 were worn out, which is the good way to go.", "returned £69", `<span class="shrink-0 font-semibold">£8</span>`, "Two things to try in 2026.",
				"Wear the Navy Check Suit once more and it drops under £20 a wear.",
				"One more grey piece: you didn&#39;t wear grey once.",
			},
			notWant: []string{"You spent", "Hardest workers", "Still paying off", "never came out", "this year", "Pack one", "more</li>"},
			rail:    5,
		},
		{
			name: "same again, with the uniform",
			in: service.YearReview{
				Year: 2026, Days: days, Money: &service.YearMoney{PerWear: gbp(100), Previous: ptr(gbp(100))},
				Next: &service.YearNext{Uniform: []service.Item{tee, suit, runners}},
			},
			want:    []string{"average cost per wear, the same as last year.", "Same again next year.", `aria-label="White Crew Tee"`},
			notWant: []string{"things to try", "On the road", "Goodbyes"},
			rail:    3,
		},
		{
			name: "a rare colour worn once in 300 days rounds to 0% but still counts the day",
			in: service.YearReview{
				Year: 2026, Days: days,
				Next: &service.YearNext{Colour: &service.ColourResolution{Swatch: "Olive", Days: 1, Pct: 0}},
			},
			want:    []string{"One more olive piece: you wore olive on only 1 day."},
			notWant: []string{"didn&#39;t wear olive once", "0% of days"},
			rail:    2,
		},
		{
			name: "a long goodbyes list stops at eight rows",
			in: service.YearReview{
				Year: 2026, Days: days,
				Goodbyes: &service.YearGoodbyes{Count: 11, Items: func() []service.Item {
					out := make([]service.Item, 11)
					for i := range out {
						out[i] = left(fmt.Sprintf("Tee %02d", i+1), "", "donated", nil)
					}
					return out
				}()},
			},
			want:    []string{"Tee 01", "Tee 08", "+3 more", "11 pieces left in 2026."},
			notWant: []string{"Tee 09", "Tee 11"},
			rail:    2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.InsightsYear(tt.in))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			assert.Equal(t, tt.rail*2, strings.Count(html, `:aria-current="current === `))
		})
	}
}
