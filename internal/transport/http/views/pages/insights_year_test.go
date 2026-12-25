package pages_test

import (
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
				"<span class=\"lg:block\">2026 </span><mark", ">so far</mark></h1>", "3 chapters", `href="/insights/2025"`, `aria-current="page"`, `href="/insights"`,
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
			want:    []string{"<span class=\"lg:block\">2025, </span><mark", ">threaded</mark>", "2 chapters", "1", "day logged.", "Rated 8+", "Travelling", "Chambray Shirt, Dark Jeans, Brown Boots. 3 days, average rating 8.4, and never lower than 7.", "Saturdays", "Chambray Shirt + Brown Boots"},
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
		})
	}
}
