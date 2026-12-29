package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitRepairsPage(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	d := func(days int) *time.Time { v := today.AddDate(0, 0, days); return &v }
	row := func(desc string, mut func(*service.Repair)) service.Repair {
		r := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: uuid.Must(uuid.NewV7()), ItemName: "Brown Work Boots", Kind: "shoe_repair", Description: desc, DroppedOn: d(-5)}
		mut(&r)
		return r
	}
	late := row("Resole", func(r *service.Repair) { r.DueOn, r.DoneBy, r.Cost = d(-1), "The Camden Cobbler", &service.Money{Minor: 8500, Currency: "GBP"} })
	tomorrow := row("Heel tips", func(r *service.Repair) { r.DueOn = d(1) })
	dueToday := row("Polish", func(r *service.Repair) { r.DueOn = d(0) })
	noDue := row("Stretch", func(*service.Repair) {})
	done := row("Laces", func(r *service.Repair) { r.DoneOn = d(-2) })

	tests := []struct {
		name    string
		in      pages.RepairsPageInput
		want    []string
		notWant []string
	}{
		{
			name: "open rows say when they are back and how to act",
			in: pages.RepairsPageInput{
				Ledger:    service.BuildRepairLedger(service.RepairLedgerInput{Repairs: []service.Repair{late, tomorrow, dueToday, noDue}, Today: today}),
				Conflicts: map[uuid.UUID][]service.RepairConflict{tomorrow.ID: {{Date: d(1), URL: "/calendar?view=week&date=2026-12-13"}, {Date: d(3)}, {Date: d(4)}}},
			},
			want: []string{
				"Care", "4 away · 1 overdue", `data-log-repair="header"`, `hx-get="/repairs/new"`,
				`id="repairs-overdue"`, "1 day late", "The Camden Cobbler · dropped 7 Dec · due 11 Dec · £85",
				`id="repairs-away"`, "back tomorrow", "due back today", "no due date",
				"⚠ Planned for Sun 13 Dec and 2 more days on your calendar", `href="/calendar?view=week&amp;date=2026-12-13"`,
				fmt.Sprintf(`hx-get="/repairs/%s/collect?from=repairs"`, late.ID),
				fmt.Sprintf(`hx-get="/repairs/%s/edit?from=repairs"`, late.ID),
				fmt.Sprintf(`hx-delete="/repairs/%s?from=repairs"`, late.ID),
				`x-cloak role="menu"`,
			},
			notWant: []string{`id="repairs-done"`, "Everything"},
		},
		{
			name: "all adds a done section",
			in:   pages.RepairsPageInput{Ledger: service.BuildRepairLedger(service.RepairLedgerInput{Repairs: []service.Repair{noDue, done}, Show: service.RepairShowAll, Today: today})},
			want: []string{`id="repairs-done"`, ">Done</h2>", "done 10 Dec", "1 away"},
		},
		{
			name:    "empty away without history has one action",
			in:      pages.RepairsPageInput{Ledger: service.BuildRepairLedger(service.RepairLedgerInput{Today: today})},
			want:    []string{"Nothing away", "Everything&#39;s home", `data-log-repair="empty"`},
			notWant: []string{"See ", "Overdue"},
		},
		{
			name: "empty done",
			in:   pages.RepairsPageInput{Ledger: service.BuildRepairLedger(service.RepairLedgerInput{Show: service.RepairShowDone, Today: today})},
			want: []string{"Nothing collected yet"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.in.Today = today

			html := render(t, pages.RepairsPage(tt.in))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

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
	dropped, due := today.AddDate(0, 0, -3), today.AddDate(0, 0, 2)
	open := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: item.ID, Kind: "repair", Description: "Resole", DoneBy: "Cobbler & Co", DroppedOn: &dropped, DueOn: &due}
	done := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: item.ID, Kind: "care", Description: "Polish", DoneOn: &today}
	shops := []service.RepairShop{{Name: "Cobbler & Co", TurnaroundDays: 10}, {Name: "Tailor Joe", TurnaroundDays: 7}}

	tests := []struct {
		name    string
		in      components.RepairFormInput
		want    []string
		notWant []string
	}{
		{
			name: "new away defaults drop-off to today and due back to a week",
			in:   components.RepairFormInput{Item: item, Mode: service.RepairModeAway, Today: today},
			want: []string{
				"Log a repair</h2>", `name="dropped_on" value="2026-12-12"`, `name="due_on" value="2026-12-19"`, "/repairs/conflicts", `hx-trigger="load, change from:closest form"`,
				"Tailoring / alteration", "Shoe repair", "Dry clean / professional clean", `<option value="EUR" selected`, "who = 'Me'",
				`@click="mode = 'away'" aria-pressed="true"`, `@click="mode = 'done'" aria-pressed="false"`, `x-show="mode === 'done'"`,
			},
			notWant: []string{"Which item?"},
		},
		{
			name: "new done enables done on and an optional drop-off",
			in:   components.RepairFormInput{Item: item, Mode: service.RepairModeDone, Today: today},
			want: []string{
				`@click="mode = 'done'" aria-pressed="true"`, `name="done_on" value="2026-12-12" max="2026-12-13" required :disabled`,
				`name="dropped_on" value="" max="2026-12-13" :disabled`, "Dropped off (optional)", `name="due_on" value="2026-12-19" x-model="due" disabled`,
			},
		},
		{
			name: "past shops become chips that set the due date from their turnaround",
			in:   components.RepairFormInput{Item: item, Mode: service.RepairModeAway, Today: today, Shops: shops},
			want: []string{"Where (optional)", `data-shop="Cobbler &amp; Co" data-due="2026-12-22"`, `data-shop="Tailor Joe" data-due="2026-12-19"`, `data-shop="Me"`},
		},
		{
			name:    "editing an open repair keeps it away",
			in:      components.RepairFormInput{Item: item, Repair: &open, Mode: service.RepairModeAway, Today: today, Shops: shops},
			want:    []string{"Edit repair</h2>", `name="dropped_on" value="2026-12-09"`, `name="due_on" value="2026-12-14"`, `data-shop="Cobbler &amp; Co" aria-pressed="true"`},
			notWant: []string{`data-repair-mode`, `name="mode"`, `name="done_on"`, "data-due="},
		},
		{
			name:    "editing a done repair keeps it done",
			in:      components.RepairFormInput{Item: item, Repair: &done, Mode: service.RepairModeDone, Today: today},
			want:    []string{"Edit repair</h2>", `name="done_on" value="2026-12-12"`},
			notWant: []string{`data-repair-mode`, `name="due_on"`, "/repairs/conflicts"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, components.RepairForm(tt.in))

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitRepairPhotoTiles(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	item := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Boots"}
	repair := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: item.ID, Kind: "care", Description: "Polish", DoneOn: &today}
	photos := func(n int) []service.RepairPhoto {
		out := make([]service.RepairPhoto, n)
		for i := range out {
			out[i] = service.RepairPhoto{ID: uuid.Must(uuid.NewV7()), Stage: service.RepairPhotoAfter, ImageURL: "/images/after.png"}
		}
		return out
	}

	tests := []struct {
		name    string
		photos  int
		want    []string
		notWant []string
	}{
		{
			name: "before and after tiles upload on pick",
			want: []string{
				`data-repair-photo-upload="before"`, `data-repair-photo-upload="after"`, "＋ Before", "＋ After",
				`name="stage" value="before"`, `name="stage" value="after"`, `hx-trigger="change"`,
				fmt.Sprintf(`hx-post="/repairs/%s/photos"`, repair.ID),
			},
			notWant: []string{`type="radio" name="stage"`, `aria-label="Repair photos"`},
		},
		{
			name:    "tiles go once the photo limit is reached",
			photos:  service.MaxRepairPhotos,
			want:    []string{`aria-label="Repair photos"`, "After photo"},
			notWant: []string{"data-repair-photo-upload"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := repair
			r.Photos = photos(tt.photos)

			html := render(t, pages.RepairsPanel(pages.RepairsPanelInput{Item: item, Repairs: []service.Repair{r}, Today: today}))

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

			entries := entry(tt.day, tt.st)
			cell := render(t, pages.DayCell(pages.DayCellInput{Day: tt.day, Today: today, InMonth: true, Entries: entries}))
			pane := render(t, pages.DayPane(pages.DayPaneInput{Day: tt.day, Cutoff: today, Entries: entries, Conflicts: pages.DayConflicts(service.DayWarningsInput{Entries: entries, Day: tt.day, Today: today})}))

			assert.Equal(t, tt.want, strings.Contains(cell, "problem with this plan: Blazer at repair"))
			assert.Equal(t, tt.want, strings.Contains(pane, "Blazer · at repair"))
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
