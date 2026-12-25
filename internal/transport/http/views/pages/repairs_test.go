package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitItemDetailRepairs(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	past, later := today.AddDate(0, 0, -2), today.AddDate(0, 0, 3)
	base := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blazer", Category: "Outerwear"}

	tests := []struct {
		name    string
		item    func() service.Item
		tab     string
		want    []string
		notWant []string
	}{
		{
			name: "overview lazily loads the repairs panel in care and repairs",
			item: func() service.Item { return base },
			want: []string{`id="care-repairs"`, "Care &amp; repairs", `hx-get="/items/` + base.ID.String() + `/repairs"`, `hx-trigger="revealed"`, `id="repair-modal"`},
		},
		{
			name:    "at repair badge without overdue",
			item:    func() service.Item { it := base; it.AtRepair, it.RepairDueOn, it.RepairNextDueOn = true, &later, &later; return it },
			want:    []string{`id="item-status"`, "data-at-repair"},
			notWant: []string{"data-overdue"},
		},
		{
			name: "overdue badge",
			item: func() service.Item { it := base; it.AtRepair, it.RepairDueOn, it.RepairNextDueOn = true, &later, &past; return it },
			want: []string{"data-at-repair", "data-overdue"},
		},
		{
			name:    "no badges when not at repair",
			item:    func() service.Item { return base },
			notWant: []string{"data-at-repair", "data-overdue"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemDetailPage(pages.ItemDetailInput{Item: tt.item(), Tab: tt.tab, Today: today.Format(time.DateOnly)}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitRepairForm(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Boots", Price: &service.Money{Minor: 12000, Currency: "EUR"}}

	tests := []struct {
		name    string
		mode    string
		want    []string
		notWant []string
	}{
		{
			name: "away asks for drop-off, due date and affected days",
			mode: service.RepairModeAway,
			want: []string{
				"s away now</h2>", `name="dropped_on" value="2026-12-12"`, `name="due_on"`, "/repairs/conflicts", `hx-trigger="load, change from:closest form"`,
				"Tailoring / alteration", "Shoe repair", "Dry clean / professional clean", `<option value="EUR" selected`, "who = 'Me'",
			},
			notWant: []string{`name="done_on"`},
		},
		{
			name:    "done asks for done on and an optional drop-off",
			mode:    service.RepairModeDone,
			want:    []string{"Already done", `name="done_on" value="2026-12-12"`, `name="dropped_on" value=""`, "Dropped off (optional)"},
			notWant: []string{"/repairs/conflicts", `name="due_on"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, components.RepairForm(components.RepairFormInput{Item: item, Mode: tt.mode, Today: today}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitWardrobeRepairBadges(t *testing.T) {
	t.Parallel()

	y, m, d := time.Now().UTC().Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	past, later := today.AddDate(0, 0, -2), today.AddDate(0, 0, 3)
	item := func(mut func(*service.Item)) service.Item {
		it := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Coat", Category: "Outerwear"}
		mut(&it)
		return it
	}

	tests := []struct {
		name    string
		view    pages.WardrobeView
		want    []string
		notWant []string
	}{
		{
			name: "overdue beats at repair beats in the wash",
			view: pages.WardrobeView{Counts: service.FacetCounts{AtRepair: 1}, Items: []service.Item{
				item(func(it *service.Item) { it.AtRepair, it.InWash, it.RepairNextDueOn = true, true, &past }),
				item(func(it *service.Item) { it.AtRepair, it.InWash, it.RepairNextDueOn = true, true, &later }),
				item(func(it *service.Item) { it.InWash = true }),
			}},
			want: []string{`data-status-badge="overdue"`, `data-status-badge="at repair"`, `data-status-badge="in the wash"`, `type="checkbox" name="repair" value="1"`},
		},
		{
			name:    "no filter chip when nothing is at repair",
			view:    pages.WardrobeView{Items: []service.Item{item(func(*service.Item) {})}},
			notWant: []string{`name="repair"`, "data-status-badge"},
		},
		{
			name: "active filter chip",
			view: pages.WardrobeView{Filter: service.ItemFilter{AtRepair: true}},
			want: []string{"At repair", `type="checkbox" name="repair" value="1" checked`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Wardrobe(tt.view))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitHomeRepairs(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	due := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	overdue := func(name string) service.Repair {
		return service.Repair{ID: uuid.Must(uuid.NewV7()), ItemName: name, DoneBy: "Tailor Joe", DueOn: &due}
	}

	tests := []struct {
		name    string
		view    pages.HomeView
		want    []string
		notWant []string
	}{
		{
			name: "overdue banner with a collect button",
			view: pages.HomeView{Today: today, Repairs: &pages.HomeRepairs{Overdue: []service.Repair{overdue("Blazer")}}},
			want: []string{`id="home-repairs"`, "Collect your Blazer from Tailor Joe, due 10 Dec", "/collect?from=home", `href="/repairs"`},
		},
		{
			name:    "caps the banner at three lines",
			view:    pages.HomeView{Today: today, Repairs: &pages.HomeRepairs{Overdue: []service.Repair{overdue("A"), overdue("B"), overdue("C"), overdue("D")}}},
			want:    []string{"+1 more"},
			notWant: []string{"Collect your D"},
		},
		{
			name:    "nothing open shows nothing",
			view:    pages.HomeView{Today: today},
			notWant: []string{`id="home-repairs"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Home(tt.view))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitCalendarRepairWarnings(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	due := today.AddDate(0, 0, 3)
	away := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blazer", AtRepair: true, RepairDueOn: &due}
	entry := func(day time.Time, status service.OutfitDayStatus) []service.OutfitDay {
		return []service.OutfitDay{{ID: uuid.Must(uuid.NewV7()), Day: day, Status: status, OutfitName: "Office", Items: []service.Item{away}}}
	}

	tests := []struct {
		name string
		day  time.Time
		st   service.OutfitDayStatus
		want bool
	}{
		{name: "planned day while away", day: today.AddDate(0, 0, 1), st: service.OutfitDayPlanned, want: true},
		{name: "planned day on the due date", day: due, st: service.OutfitDayPlanned, want: true},
		{name: "planned day after the due date", day: due.AddDate(0, 0, 1), st: service.OutfitDayPlanned},
		{name: "worn past day", day: today.AddDate(0, 0, -1), st: service.OutfitDayWorn},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cell := render(t, pages.DayCell(pages.DayCellInput{Day: tt.day, Today: today, InMonth: true, Entries: entry(tt.day, tt.st)}))
			pane := render(t, pages.DayPane(pages.DayPaneInput{Day: tt.day, Cutoff: today, Entries: entry(tt.day, tt.st)}))

			for _, html := range []string{cell, pane} {
				assert.Equal(t, tt.want, strings.Contains(html, "⚠ Blazer at repair"))
			}
		})
	}
}

func TestUnitTripRepairWarnings(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	due := today.AddDate(0, 0, 3)
	away := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blazer", Category: "Outerwear", AtRepair: true, RepairDueOn: &due}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops"}
	depart := today.AddDate(0, 0, 2)
	trip := service.Trip{
		ID:       uuid.Must(uuid.NewV7()),
		Settings: service.TripSettings{Destination: "Lisbon", Depart: depart, Return: depart.AddDate(0, 0, 3)},
		Days: []service.TripDay{
			{Date: depart, ItemIDs: []uuid.UUID{away.ID, tee.ID}, Status: service.OutfitDayPlanned},
			{Date: depart.AddDate(0, 0, 2), ItemIDs: []uuid.UUID{away.ID, tee.ID}, Status: service.OutfitDayPlanned},
		},
		Pieces: []service.TripPiece{{Item: away}, {Item: tee}},
	}

	html := render(t, pages.TripWorkspace(pages.TripView{Trip: trip, Today: today, Packing: service.BuildPacking(trip)}))

	assert.Equal(t, 1, strings.Count(html, "⚠ Blazer at repair"), "only the day before the due date warns")
	assert.Contains(t, html, "⚠ Blazer is at repair until 15 Dec")
	assert.NotContains(t, html, "⚠ Tee")
}

func TestUnitInsightsRepairs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		repairs *service.RepairsSummary
		want    []string
		notWant []string
	}{
		{
			name: "shows spend, count and most repaired",
			repairs: &service.RepairsSummary{
				Count: 3, Spend: []service.Money{{Minor: 2500, Currency: "GBP"}},
				Top: []service.RepairCount{{ItemID: uuid.Must(uuid.NewV7()), ItemName: "Boots", Count: 2}},
			},
			want: []string{`id="repairs-insight"`, "3 repairs", "Spent £25", "Most repaired", "Boots", "2 repairs"},
		},
		{name: "hidden without repairs", notWant: []string{`id="repairs-insight"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.Insights(pages.InsightsView{Insights: service.Insights{Range: service.InsightsRange90d, RangeDays: 90, Repairs: tt.repairs}}))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}
