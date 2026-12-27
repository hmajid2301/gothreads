package pages

import (
	"fmt"
	"math"
	"strings"
	"time"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

type yearChapter struct {
	id    string
	title string
	fill  components.IconTileFill
}

func yearChapters(in service.YearReview) []yearChapter {
	var out []yearChapter
	if in.Days != nil {
		out = append(out, yearChapter{id: "days", title: "Days you got dressed", fill: components.IconTileSecondary})
	}
	if in.Uniform != nil {
		out = append(out, yearChapter{id: "uniform", title: "Your uniform", fill: components.IconTileAccent})
	}
	if in.Colour != nil {
		out = append(out, yearChapter{id: "colour", title: "Your colour", fill: components.IconTileHighlight})
	}
	if in.Money != nil {
		out = append(out, yearChapter{id: "money", title: "Money well worn", fill: components.IconTilePrimary})
	}
	if in.Road != nil {
		out = append(out, yearChapter{id: "road", title: "On the road", fill: components.IconTileInfo})
	}
	if in.Weather != nil {
		out = append(out, yearChapter{id: "weather", title: "Your weather", fill: components.IconTileInfo})
	}
	if in.Goodbyes != nil {
		out = append(out, yearChapter{id: "goodbyes", title: "Goodbyes", fill: components.IconTilePrimaryLight})
	}
	if in.Next != nil {
		out = append(out, yearChapter{id: "next", title: "Next year"})
	}
	return out
}

func chapterNumber(i int) string {
	return fmt.Sprintf("%02d", i+1)
}

func chapterEyebrow(chapters []yearChapter, id string) string {
	for i, c := range chapters {
		if c.id == id {
			return fmt.Sprintf("%s · %s", chapterNumber(i), c.title)
		}
	}
	return ""
}

func yearTitle(in service.YearReview) string {
	if in.SoFar {
		return fmt.Sprintf("%d so far", in.Year)
	}
	return fmt.Sprintf("%d, threaded", in.Year)
}

func yearChaptersLabel(n int) string {
	if n == 0 {
		return ""
	}
	return plural(n, "chapter")
}

func yearTitleHead(in service.YearReview) string {
	if in.SoFar {
		return fmt.Sprint(in.Year)
	}
	return fmt.Sprintf("%d,", in.Year)
}

func yearTitleTail(in service.YearReview) string {
	if in.SoFar {
		return "so far"
	}
	return "threaded"
}

func yearChaptersState(chapters []yearChapter) string {
	ids := make([]string, len(chapters))
	for i, c := range chapters {
		ids[i] = fmt.Sprintf("'%s'", c.id)
	}
	first := ""
	if len(chapters) > 0 {
		first = chapters[0].id
	}
	return fmt.Sprintf(
		"{ current: '%s', ids: [%s], track() { const last = this.ids[this.ids.length - 1]; let at = this.ids[0]; for (const id of this.ids) { if (this.$refs[id].getBoundingClientRect().top < 200) at = id } if (this.$refs[last].getBoundingClientRect().bottom <= innerHeight) at = last; this.current = at } }",
		first, strings.Join(ids, ", "),
	)
}

func chapterCurrent(id string) string {
	return fmt.Sprintf("current === '%s' ? 'location' : false", id)
}

func daysLoggedLabel(d *service.YearDays) string {
	if d.Logged == 1 {
		return "day logged."
	}
	return "days logged."
}

func dayRunLine(run service.DayRun) string {
	return fmt.Sprintf("Your longest run was %s, from %s to %s.", plural(run.Days, "day"), run.From.Format("2 Jan"), run.To.Format("2 Jan"))
}

func heatmapLabel(in service.YearReview) string {
	return fmt.Sprintf("Calendar of %d: %s logged", in.Year, plural(in.Days.Logged, "day"))
}

func weekMonthLabel(week []service.YearDay) string {
	for _, d := range week {
		if d.Kind != service.YearDayOutside && d.Day.Day() == 1 {
			return d.Day.Format("Jan")
		}
	}
	return ""
}

func yearCellTitle(d service.YearDay) string {
	label := map[service.YearDayKind]string{
		service.YearDayFuture:     "still to come",
		service.YearDayNone:       "not logged",
		service.YearDayLogged:     "logged",
		service.YearDayRated:      "rated 8+",
		service.YearDayTravelling: "travelling",
	}[d.Kind]
	return fmt.Sprintf("%s: %s", d.Day.Format("Mon 2 Jan"), label)
}

func itemList(items []service.Item) string {
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.Name
	}
	return strings.Join(names, ", ")
}

func itemPlus(items ...service.Item) string {
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.Name
	}
	return strings.Join(names, " + ")
}

func uniformLine(u *service.YearUniform) string {
	if u.Rating == nil {
		return fmt.Sprintf("%s. %s together.", itemList(u.Items), plural(u.Days, "day"))
	}
	return fmt.Sprintf("%s. %s, average rating %.1f, and never lower than %d.", itemList(u.Items), plural(u.Days, "day"), u.Rating.Avg, u.Rating.Min)
}

func monthInitial(m time.Month) string {
	return m.String()[:1]
}

func colourSentence(c *service.YearColour) string {
	s := fmt.Sprintf("%s.", strings.ToLower(c.Top.Swatch))
	if c.Peak != nil {
		s = fmt.Sprintf("%s It peaked in %s, at %d%% of that month's wears.", s, c.Peak.Month, c.Peak.Pct)
	}
	return s
}

func leastWornLine(c *service.YearColour) string {
	s := fmt.Sprintf("Least worn: %s, at %d%% of wears.", strings.ToLower(c.Least.Swatch), c.Least.Pct)
	if c.LeastItem != nil {
		s = fmt.Sprintf("%s The %s carries all of it.", s, c.LeastItem.Name)
	}
	return s
}

func colourBarLabel(c *service.YearColour) string {
	parts := make([]string, len(c.Shares))
	for i, s := range c.Shares {
		parts[i] = fmt.Sprintf("%s %d%%", strings.ToLower(s.Swatch), s.Pct)
	}
	return fmt.Sprintf("Year by colour: %s", strings.Join(parts, ", "))
}

func shareStyle(property string, pct int) string {
	return fmt.Sprintf("%s: %d%%", property, pct)
}

func moneyLine(m *service.YearMoney) string {
	s := "average cost per wear"
	if p := m.Previous; p != nil {
		switch {
		case m.PerWear.Minor < p.Minor:
			s = fmt.Sprintf("%s, down from %s", s, components.MoneyPerWear(*p))
		case m.PerWear.Minor > p.Minor:
			s = fmt.Sprintf("%s, up from %s", s, components.MoneyPerWear(*p))
		default:
			s = fmt.Sprintf("%s, the same as last year", s)
		}
	}
	return fmt.Sprintf("%s.", s)
}

func spentLine(m *service.YearMoney) string {
	if m.Spent.Minor == 0 && m.GotBack.Minor == 0 {
		return ""
	}
	return fmt.Sprintf("You spent %s and got %s back.", components.MoneyTotal(m.Spent), components.MoneyTotal(m.GotBack))
}

func roadHeadline(r *service.YearRoad) string {
	trips := plural(len(r.Trips), "trip")
	switch {
	case r.CameAlong == 0:
		return fmt.Sprintf("%s.", trips)
	case r.NeverWorn == 0:
		return fmt.Sprintf("%s, %s packed, every one worn.", trips, plural(r.CameAlong, "piece"))
	default:
		return fmt.Sprintf("%s, %s packed, %d never worn.", trips, plural(r.CameAlong, "piece"), r.NeverWorn)
	}
}

func tripLabel(t service.YearTrip) string {
	return fmt.Sprintf("%s · %s", t.Span.Destination, t.Span.Depart.Format("Jan"))
}

func tripWornPct(t service.YearTrip) int {
	return int(math.Round(float64(t.Worn*100) / float64(t.CameAlong)))
}

func stowawayLine(r *service.YearRoad) string {
	s := r.Stowaway
	if s.Trips == len(r.Trips) {
		return fmt.Sprintf("The %s came along every time and never came out.", s.Item.Name)
	}
	return fmt.Sprintf("The %s came along on %s and never came out.", s.Item.Name, plural(s.Trips, "trip"))
}

func goodbyesLine(in service.YearReview) string {
	g := in.Goodbyes
	when := fmt.Sprintf("in %d", in.Year)
	if in.SoFar {
		when = "this year"
	}
	s := fmt.Sprintf("%s left %s.", plural(g.Count, "piece"), when)
	switch g.WornOut {
	case 0:
		return s
	case 1:
		return fmt.Sprintf("%s 1 was worn out, which is the good way to go.", s)
	default:
		return fmt.Sprintf("%s %d were worn out, which is the good way to go.", s, g.WornOut)
	}
}

func goodbyeName(item service.Item) string {
	if why := service.ArchiveWhyLabel(item.Archive.Why); why != "" {
		return fmt.Sprintf("%s · %s", item.Name, strings.ToLower(why))
	}
	return item.Name
}

func goodbyeWhere(item service.Item) string {
	dest := strings.ToLower(service.ArchiveDestinationLabel(item.Archive.Destination))
	a := item.Archive.Amount
	switch {
	case a == nil:
		return dest
	case dest == "":
		return components.MoneyTotal(*a)
	default:
		return fmt.Sprintf("%s %s", dest, components.MoneyTotal(*a))
	}
}

const maxGoodbyeRows = 8

func goodbyeRows(g *service.YearGoodbyes) []service.Item {
	return g.Items[:min(len(g.Items), maxGoodbyeRows)]
}

func goodbyesMore(g *service.YearGoodbyes) int {
	return max(len(g.Items)-maxGoodbyeRows, 0)
}

type resolution struct {
	text string
	fill components.IconTileFill
}

func resolutions(next *service.YearNext) []resolution {
	var out []resolution
	if r := next.CostPerWear; r != nil {
		times := fmt.Sprintf("%d more times", r.Wears)
		if r.Wears == 1 {
			times = "once more"
		}
		out = append(out, resolution{text: fmt.Sprintf("Wear the %s %s and it drops under %s a wear.", r.Item.Name, times, components.MoneyTotal(r.Target))})
	}
	if r := next.Colour; r != nil {
		colour := strings.ToLower(r.Swatch)
		why := fmt.Sprintf("you wore %s on only %d%% of days", colour, r.Pct)
		switch {
		case r.Days == 0:
			why = fmt.Sprintf("you didn't wear %s once", colour)
		case r.Pct == 0:
			why = fmt.Sprintf("you wore %s on only %s", colour, plural(r.Days, "day"))
		}
		out = append(out, resolution{text: fmt.Sprintf("One more %s piece: %s.", colour, why)})
	}
	if r := next.Packing; r != nil {
		out = append(out, resolution{text: fmt.Sprintf("Pack one %s fewer. You never wore the %s.", categorySingular(r.Item.Category), r.Item.Name)})
	}
	fills := []components.IconTileFill{components.IconTilePrimary, components.IconTileSecondary, components.IconTileHighlight}
	for i := range out {
		out[i].fill = fills[i]
	}
	return out
}

func resolutionsHeadline(in service.YearReview, n int) string {
	count := []string{"One thing", "Two things", "Three things"}[n-1]
	return fmt.Sprintf("%s to try in %d.", count, in.Year+1)
}

func categorySingular(category string) string {
	switch category {
	case "Outerwear":
		return "layer"
	case "Tops":
		return "top"
	case "Bottoms":
		return "pair of trousers"
	case "Dresses":
		return "dress"
	case "Shoes":
		return "pair of shoes"
	case "Accessories":
		return "accessory"
	default:
		return "piece"
	}
}

func weatherHeadline(w *service.YearWeather) string {
	return fmt.Sprintf("You’re a %s man.", service.CompactRecordedTemperature(w.MedianHighC, w.Units))
}

func weatherMedianLine(w *service.YearWeather) string {
	return fmt.Sprintf("%s was the median daily high on days you logged a wear.", service.ExplicitRecordedTemperature(w.MedianHighC, w.Units))
}

func weatherCoverageLine(w *service.YearWeather) string {
	return fmt.Sprintf("Weather for %d of %d logged days.", w.Covered, w.Logged)
}

func weatherColdest(w *service.YearWeather) string {
	return fmt.Sprintf("%s · %s", service.ExplicitRecordedTemperature(w.Coldest.TempMinC, w.Units), w.Coldest.Day.Format("2 Jan"))
}
