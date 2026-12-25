package pages

import (
	"fmt"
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

func yearTitleHead(in service.YearReview) string {
	if in.SoFar {
		return fmt.Sprintf("%d ", in.Year)
	}
	return fmt.Sprintf("%d, ", in.Year)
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
