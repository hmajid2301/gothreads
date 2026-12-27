package service_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitInboxStuckWash(t *testing.T) {
	t.Parallel()

	tokyo, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)
	tee := washing("White Tee", 5)
	shirt := washing("Oxford Shirt", 6)
	jeans := washing("Dark Jeans", 8)
	fresh := washing("Grey Tee", 4)
	archived := washing("Old Tee", 9)
	archived.Archived = true
	noDate := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Socks", InWash: true}
	lateNight := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Night Tee", InWash: true, InWashSince: ptr(time.Date(2026, 12, 20, 16, 0, 0, 0, time.UTC))}

	tests := []struct {
		name         string
		items        []service.Item
		loc          *time.Location
		wantKey      string
		wantHeadline string
		wantEvidence string
		wantLabel    string
		wantItems    []string
	}{
		{name: "4 days is not stuck", items: []service.Item{fresh}},
		{
			name: "5 days is stuck", items: []service.Item{tee},
			wantKey: "stuck_wash:2026-12-20", wantHeadline: "White Tee has been in the wash for 5 days",
			wantEvidence: "Since Sun 20 Dec", wantLabel: "Mark washed", wantItems: []string{"White Tee"},
		},
		{
			name: "groups everything 5 days or older", items: []service.Item{tee, fresh, jeans, shirt},
			wantKey: "stuck_wash:2026-12-17", wantHeadline: "3 things have been in the wash for 5+ days",
			wantEvidence: "Oldest since Thu 17 Dec", wantLabel: "Mark all washed", wantItems: []string{"Dark Jeans", "Oxford Shirt", "White Tee"},
		},
		{name: "no wash date", items: []service.Item{noDate}},
		{name: "archived items are ignored", items: []service.Item{archived}},
		{name: "counts days in the user's zone", items: []service.Item{lateNight}, loc: tokyo},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := service.BuildInbox(service.BuildInboxInput{Today: inboxToday, Location: tt.loc, Items: tt.items})

			cards := cardsFor(view.Cards, "stuck_wash")
			if tt.wantKey == "" {
				assert.Empty(t, cards)
				return
			}
			require.Len(t, cards, 1)
			card := cards[0]
			assert.Equal(t, tt.wantKey, card.Key)
			assert.Equal(t, tt.wantHeadline, card.Headline)
			assert.Equal(t, tt.wantEvidence, card.Evidence)
			assert.Equal(t, service.InsightAction{Label: tt.wantLabel, Post: "/items/bulk", Record: "marked_washed", ClearsOnSuccess: true}, card.Action)
			assert.Equal(t, tt.wantItems, refNames(card.Items))
			assert.Equal(t, fmt.Sprint(len(tt.wantItems)), card.Badge)
		})
	}
}

func TestUnitInboxNeverWorn(t *testing.T) {
	t.Parallel()

	knit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Burgundy Cable Knit", AcquiredOn: ptr(inboxToday.AddDate(0, 0, -30)), CreatedAt: inboxToday}

	tests := []struct {
		name         string
		item         service.Item
		wantHeadline string
		wantEvidence string
	}{
		{name: "bought 29 days ago", item: with(knit, func(i *service.Item) { i.AcquiredOn = ptr(inboxToday.AddDate(0, 0, -29)) })},
		{name: "bought 30 days ago", item: knit, wantHeadline: "Burgundy Cable Knit hasn't been worn yet", wantEvidence: "bought 30 days ago"},
		{
			name: "falls back to when it was added",
			item: with(knit, func(i *service.Item) { i.AcquiredOn, i.CreatedAt = nil, inboxToday.AddDate(0, 0, -75).Add(10*time.Hour) }),
			wantHeadline: "Burgundy Cable Knit hasn't been worn yet", wantEvidence: "added 2 months ago",
		},
		{name: "acquired date wins over an older created date", item: with(knit, func(i *service.Item) {
			i.AcquiredOn, i.CreatedAt = ptr(inboxToday.AddDate(0, 0, -10)), inboxToday.AddDate(0, 0, -60)
		})},
		{name: "worn once", item: with(knit, func(i *service.Item) { i.WearCount = 1 })},
		{name: "draft", item: with(knit, func(i *service.Item) { i.IsDraft = true })},
		{name: "archived", item: with(knit, func(i *service.Item) { i.Archived = true })},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := service.BuildInbox(service.BuildInboxInput{Today: inboxToday, Items: []service.Item{tt.item}})

			cards := cardsFor(view.Cards, "never_worn")
			if tt.wantHeadline == "" {
				assert.Empty(t, cards)
				return
			}
			require.Len(t, cards, 1)
			assert.Equal(t, fmt.Sprintf("never_worn:%s", knit.ID), cards[0].Key)
			assert.Equal(t, tt.wantHeadline, cards[0].Headline)
			assert.Equal(t, tt.wantEvidence, cards[0].Evidence)
			assert.Equal(t, "0×", cards[0].Badge)
			assert.Equal(t, service.InsightAction{
				Label: "Style it", Href: fmt.Sprintf("/outfits/new?items=%s", knit.ID), Record: "styled", ClearsOnSuccess: true,
			}, cards[0].Action)
		})
	}
}

func TestUnitInboxHighCPW(t *testing.T) {
	t.Parallel()

	suit := service.Item{
		ID: uuid.Must(uuid.NewV7()), Name: "Navy Check Suit", Formality: "formal", WearCount: 2,
		Price: &service.Money{Minor: 4000, Currency: "GBP"}, CreatedAt: inboxToday.AddDate(-1, 0, 0),
	}
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Shirt", Formality: "formal", CreatedAt: inboxToday.AddDate(-1, 0, 0), WearCount: 50}
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Formality: "casual", CreatedAt: inboxToday.AddDate(-1, 0, 0), WearCount: 50}
	plan := func(daysAhead int, status service.OutfitDayStatus, items ...service.Item) service.OutfitDay {
		return service.OutfitDay{Day: inboxToday.AddDate(0, 0, daysAhead), Status: status, Items: items}
	}
	recent := func(n, daysAgo int) []service.ItemWear {
		out := make([]service.ItemWear, n)
		for i := range out {
			out[i] = service.ItemWear{ItemID: suit.ID, WornOn: inboxToday.AddDate(0, 0, -daysAgo)}
		}
		return out
	}

	styleIt := service.InsightAction{Label: "Style it", Href: fmt.Sprintf("/outfits/new?items=%s", suit.ID), Record: "styled", ClearsOnSuccess: true}
	tests := []struct {
		name         string
		item         service.Item
		wears        []service.ItemWear
		planned      []service.OutfitDay
		wantHeadline string
		wantEvidence string
		wantAction   service.InsightAction
	}{
		{name: "£19.99 a wear", item: with(suit, func(i *service.Item) { i.Price.Minor = 3998 })},
		{name: "£20 a wear", item: suit, wantHeadline: "Navy Check Suit costs £20 a wear", wantEvidence: "No wears in the last 90 days", wantAction: styleIt},
		{name: "never worn is left to never_worn", item: with(suit, func(i *service.Item) { i.WearCount = 0 })},
		{name: "unpriced", item: with(suit, func(i *service.Item) { i.Price = nil })},
		{name: "4 wears in 90 days", item: with(suit, func(i *service.Item) { i.WearCount, i.Price.Minor = 4, 40000 }), wears: recent(4, 89)},
		{
			name: "3 wears in 90 days", item: with(suit, func(i *service.Item) { i.WearCount, i.Price.Minor = 3, 40000 }), wears: recent(3, 89),
			wantHeadline: "Navy Check Suit costs £133 a wear", wantEvidence: "3 wears in the last 90 days", wantAction: styleIt,
		},
		{
			name: "wears 90 days ago are outside the window", item: with(suit, func(i *service.Item) { i.WearCount, i.Price.Minor = 4, 40000 }), wears: recent(4, 90),
			wantHeadline: "Navy Check Suit costs £100 a wear", wantEvidence: "No wears in the last 90 days", wantAction: styleIt,
		},
		{
			name: "names a planned day of the same formality", item: suit, planned: []service.OutfitDay{plan(3, service.OutfitDayPlanned, tee), plan(6, service.OutfitDayPlanned, shirt, tee)},
			wantHeadline: "Navy Check Suit costs £20 a wear", wantEvidence: "Formal day on Thu 31 Dec",
			wantAction: service.InsightAction{Label: "Plan it", Href: "/calendar?date=2026-12-31", Record: "planned", ClearsOnSuccess: true},
		},
		{
			name: "an occasion named after the formality counts", item: suit,
			planned:      []service.OutfitDay{{Day: inboxToday.AddDate(0, 0, 2), Status: service.OutfitDayPlanned, Items: []service.Item{tee}, Occasions: []service.Occasion{{Name: "Formal"}}}},
			wantHeadline: "Navy Check Suit costs £20 a wear", wantEvidence: "Formal day on Sun 27 Dec",
			wantAction: service.InsightAction{Label: "Plan it", Href: "/calendar?date=2026-12-27", Record: "planned", ClearsOnSuccess: true},
		},
		{
			name: "days 14 or more ahead, worn days and days with the item are skipped", item: suit,
			planned:      []service.OutfitDay{plan(14, service.OutfitDayPlanned, shirt), plan(0, service.OutfitDayWorn, shirt), plan(1, service.OutfitDayPlanned, suit, shirt)},
			wantHeadline: "Navy Check Suit costs £20 a wear", wantEvidence: "No wears in the last 90 days", wantAction: styleIt,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := service.BuildInbox(service.BuildInboxInput{
				Today: inboxToday, Items: []service.Item{tt.item, shirt, tee}, ItemWears: tt.wears, Planned: tt.planned,
			})

			cards := cardsFor(view.Cards, "high_cpw")
			if tt.wantHeadline == "" {
				assert.Empty(t, cards)
				return
			}
			require.Len(t, cards, 1)
			assert.Equal(t, fmt.Sprintf("high_cpw:%s:2026-12", suit.ID), cards[0].Key)
			assert.Equal(t, tt.wantHeadline, cards[0].Headline)
			assert.Equal(t, tt.wantEvidence, cards[0].Evidence)
			assert.Equal(t, tt.wantAction, cards[0].Action)
			assert.Equal(t, "£", cards[0].Badge)
		})
	}
}

func TestUnitInboxKeys(t *testing.T) {
	t.Parallel()

	suit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Suit", WearCount: 1, Price: &service.Money{Minor: 50000, Currency: "GBP"}}
	tee := washing("Tee", 6)
	older := washing("Jeans", 9)

	keys := func(today time.Time, items ...service.Item) []string {
		var out []string
		for _, c := range service.BuildInbox(service.BuildInboxInput{Today: today, Items: items}).Cards {
			out = append(out, c.Key)
		}
		return out
	}

	assert.Equal(t, keys(inboxToday, suit, tee), keys(inboxToday, suit, tee), "stable across runs")
	assert.Equal(t, []string{"stuck_wash:2026-12-19", fmt.Sprintf("high_cpw:%s:2026-12", suit.ID)}, keys(inboxToday, suit, tee))
	assert.Equal(t, []string{"stuck_wash:2026-12-16"}, keys(inboxToday, tee, older)[:1], "an older wash day is a new epoch")
	assert.Contains(t, keys(inboxToday.AddDate(0, 0, 8), suit), fmt.Sprintf("high_cpw:%s:2027-01", suit.ID), "a new month is a new epoch")
}

func TestUnitInboxPriorityAndSuppression(t *testing.T) {
	t.Parallel()

	old := inboxToday.AddDate(0, 0, -100)
	var items []service.Item
	for i := range 3 {
		items = append(items,
			service.Item{ID: uuid.Must(uuid.NewV7()), Name: fmt.Sprintf("Knit %d", i), CreatedAt: old.AddDate(0, 0, -i)},
			service.Item{ID: uuid.Must(uuid.NewV7()), Name: fmt.Sprintf("Suit %d", i), CreatedAt: old, WearCount: 1, Price: &service.Money{Minor: int64(10000 * (i + 1)), Currency: "GBP"}},
		)
	}
	items = append(items, washing("Tee", 6))

	tests := []struct {
		name       string
		suppressed func(all []service.Insight) map[string]bool
		want       []string
	}{
		{name: "priority order, cost per wear capped at one and last", want: []string{"stuck_wash", "Knit 2", "Knit 1", "Suit 2"}},
		{
			name: "a suppressed card lets the next one surface",
			suppressed: func(all []service.Insight) map[string]bool {
				return map[string]bool{all[0].Key: true, cardFor(all, "Knit 2").Key: true, cardFor(all, "Suit 2").Key: true}
			},
			want: []string{"Knit 1", "Knit 0", "Suit 1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			in := service.BuildInboxInput{Today: inboxToday, Items: items}
			if tt.suppressed != nil {
				in.Suppressed = tt.suppressed(service.BuildInbox(in).Cards)
			}

			var got []string
			for _, c := range service.BuildInbox(in).Cards {
				if c.Rule == "stuck_wash" {
					got = append(got, c.Rule)
					continue
				}
				got = append(got, c.Items[0].Name)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitFindInsight(t *testing.T) {
	t.Parallel()

	tee := washing("Tee", 6)
	in := service.BuildInboxInput{Today: inboxToday, Items: []service.Item{tee}, Suppressed: map[string]bool{"stuck_wash:2026-12-19": true}}

	card, ok := service.FindInsight(in, "stuck_wash:2026-12-19")
	require.True(t, ok, "suppressed cards can still be found")
	assert.Equal(t, "Tee has been in the wash for 6 days", card.Headline)
	assert.Equal(t, []service.ItemRef{{ID: tee.ID, Name: "Tee", Note: "6 days"}}, card.Items)

	_, ok = service.FindInsight(in, "stuck_wash:2026-12-01")
	assert.False(t, ok)
}

func TestUnitInboxRepairDue(t *testing.T) {
	t.Parallel()

	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Brown Work Boots", Category: "Shoes", CreatedAt: inboxToday.AddDate(-2, 0, 0), WearCount: 300}
	resoledOn := inboxToday.AddDate(0, 0, -200)
	resole := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: boots.ID, Kind: "shoe_repair", DoneBy: "The Camden Cobbler", DoneOn: ptr(resoledOn)}
	older := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: boots.ID, Kind: "shoe_repair", DoneOn: ptr(resoledOn.AddDate(-1, 0, 0))}
	open := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: boots.ID, Kind: "shoe_repair", DroppedOn: ptr(inboxToday)}
	clean := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: boots.ID, Kind: "cleaning", DoneOn: ptr(inboxToday.AddDate(0, 0, -10))}
	wears := func(n int, from time.Time) []service.ItemWear {
		out := make([]service.ItemWear, n)
		for i := range out {
			out[i] = service.ItemWear{ItemID: boots.ID, WornOn: from.AddDate(0, 0, i%150)}
		}
		return out
	}
	after := resoledOn.AddDate(0, 0, 1)

	tests := []struct {
		name         string
		item         service.Item
		repairs      []service.Repair
		wears        []service.ItemWear
		wantKey      string
		wantEvidence string
	}{
		{name: "99 wears since the resole", item: boots, repairs: []service.Repair{resole}, wears: wears(99, after)},
		{
			name: "100 wears since the resole", item: boots, repairs: []service.Repair{resole}, wears: wears(100, after),
			wantKey: fmt.Sprintf("repair_due:%s:%s", boots.ID, resole.ID), wantEvidence: "100 wears since the last resole",
		},
		{name: "wears on the resole day don't count", item: boots, repairs: []service.Repair{resole}, wears: append(wears(99, after), service.ItemWear{ItemID: boots.ID, WornOn: resoledOn})},
		{
			name: "counts from the latest resole", item: boots, repairs: []service.Repair{older, resole, clean}, wears: append(wears(120, after), wears(50, older.DoneOn.AddDate(0, 0, 1))...),
			wantKey: fmt.Sprintf("repair_due:%s:%s", boots.ID, resole.ID), wantEvidence: "120 wears since the last resole",
		},
		{name: "never resoled", item: boots, repairs: []service.Repair{clean}, wears: wears(140, after)},
		{name: "at repair now", item: with(boots, func(i *service.Item) { i.AtRepair = true }), repairs: []service.Repair{resole, open}, wears: wears(140, after)},
		{name: "draft", item: with(boots, func(i *service.Item) { i.IsDraft = true }), repairs: []service.Repair{resole}, wears: wears(140, after)},
		{name: "not shoes", item: with(boots, func(i *service.Item) { i.Category = "Outerwear" }), repairs: []service.Repair{resole}, wears: wears(140, after)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := service.BuildInbox(service.BuildInboxInput{Today: inboxToday, Items: []service.Item{tt.item}, ItemWears: tt.wears, Repairs: tt.repairs})

			cards := cardsFor(view.Cards, "repair_due")
			if tt.wantKey == "" {
				assert.Empty(t, cards)
				return
			}
			require.Len(t, cards, 1)
			card := cards[0]
			assert.Equal(t, tt.wantKey, card.Key)
			assert.Equal(t, "Resole time for the Brown Work Boots", card.Headline)
			assert.Equal(t, tt.wantEvidence, card.Evidence)
			assert.Equal(t, service.InsightAction{
				Label: "Log a repair", Modal: fmt.Sprintf("/items/%s/repairs/new?mode=away", boots.ID), Href: fmt.Sprintf("/items/%s", boots.ID),
				Record: "logged_repair", ClearsOnSuccess: true,
			}, card.Action)
			assert.Contains(t, card.Facts, service.InsightFact{Label: "Last resole", Value: "Mon 8 Jun"})
		})
	}
}

func TestUnitInboxSpendSpike(t *testing.T) {
	t.Parallel()

	var history []service.Item
	for m := 1; m <= 12; m++ {
		history = append(history, bought(fmt.Sprintf("Tee %d", m), 10000, inboxToday.AddDate(0, -m, 0)))
	}
	jumper := bought("Lambswool Jumper", 12000, inboxToday.AddDate(0, 0, -3))
	gloves := bought("Leather Gloves", 8000, inboxToday.AddDate(0, 0, -20))

	tests := []struct {
		name         string
		items        []service.Item
		archived     []service.Item
		wantHeadline string
		wantEvidence string
	}{
		{name: "1.99× the average", items: append(slices.Clone(history), jumper, with(gloves, func(i *service.Item) { i.Price.Minor = 7900 }))},
		{
			name: "2× the average", items: append(slices.Clone(history), jumper, gloves),
			wantHeadline: "December spend is 2× your average", wantEvidence: "£200 on 2 pieces",
		},
		{
			name: "archived pieces count", items: append(slices.Clone(history), jumper), archived: []service.Item{with(gloves, func(i *service.Item) { i.Archived, i.Price.Minor = true, 9999 })},
			wantHeadline: "December spend is 2.1× your average", wantEvidence: "£220 on 2 pieces",
		},
		{name: "drafts don't count", items: append(slices.Clone(history), jumper, with(gloves, func(i *service.Item) { i.IsDraft = true }))},
		{name: "pieces without a bought date don't count", items: append(slices.Clone(history), jumper, with(gloves, func(i *service.Item) { i.AcquiredOn = nil }))},
		{name: "other currencies don't count", items: append(slices.Clone(history), jumper, with(gloves, func(i *service.Item) { i.Price.Currency = "EUR" }))},
		{name: "no spend in the last 12 months", items: []service.Item{jumper, gloves, bought("Old Coat", 50000, inboxToday.AddDate(0, -13, 0))}},
		{name: "under £50", items: []service.Item{bought("Socks", 100, inboxToday.AddDate(0, -2, 0)), bought("Belt", 4999, inboxToday)}},
		{
			name: "£50", items: []service.Item{bought("Socks", 100, inboxToday.AddDate(0, -2, 0)), bought("Belt", 5000, inboxToday)},
			wantHeadline: "December spend is 600× your average", wantEvidence: "£50 on 1 piece",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := service.BuildInbox(service.BuildInboxInput{Today: inboxToday, Items: tt.items, Archived: tt.archived})

			cards := cardsFor(view.Cards, "spend_spike")
			if tt.wantHeadline == "" {
				assert.Empty(t, cards)
				return
			}
			require.Len(t, cards, 1)
			assert.Equal(t, "spend_spike:2026-12", cards[0].Key)
			assert.Equal(t, tt.wantHeadline, cards[0].Headline)
			assert.Equal(t, tt.wantEvidence, cards[0].Evidence)
			assert.Equal(t, service.InsightAction{Label: "See them", Href: "/wardrobe?sort=newest", Record: "seen", ClearsOnSuccess: true}, cards[0].Action)
		})
	}
}

func TestUnitInboxColdSnap(t *testing.T) {
	t.Parallel()

	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Peacoat", Category: "Outerwear", OuterwearType: "Coat", WearCount: 5}
	mac := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Stone Mac", Category: "Outerwear", OuterwearType: "Raincoat", WearCount: 40}
	leather := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Black Leather Jacket", Category: "Outerwear", WearCount: 30}
	bomber := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Rust Bomber Jacket", Category: "Outerwear", WearCount: 10}
	blazer := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Blazer", Category: "Outerwear", OuterwearType: "Blazer", WearCount: 90}
	scarf := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Wool Scarf", Category: "Accessories", AccessoryType: "Scarf", WearCount: 90}
	lows := func(byOffset map[int]float64) map[string]service.Weather {
		out := map[string]service.Weather{}
		for offset, low := range byOffset {
			out[inboxToday.AddDate(0, 0, offset).Format(time.DateOnly)] = service.Weather{TempMin: low, TempMax: low + 5}
		}
		return out
	}

	tests := []struct {
		name         string
		forecast     map[string]service.Weather
		items        []service.Item
		wantKey      string
		wantHeadline string
		wantEvidence string
		wantBadge    string
	}{
		{name: "no location, no forecast"},
		{name: "1° is not freezing", forecast: lows(map[int]float64{0: 4, 2: 1})},
		{
			name: "0° is freezing", forecast: lows(map[int]float64{0: 4, 3: 0}),
			wantKey: "cold_snap:2026-12-28", wantHeadline: "Freezing on Monday, down to 0°", wantEvidence: "1 day at or below freezing", wantBadge: "0°",
		},
		{name: "a week out is too far", forecast: lows(map[int]float64{-1: -4, 7: -3})},
		{
			name: "names the first and coldest days", forecast: lows(map[int]float64{4: -1, 5: 2, 6: -2.4}), items: []service.Item{with(coat, func(i *service.Item) { i.AtRepair = true }), mac},
			wantKey: "cold_snap:2026-12-29", wantHeadline: "Freezing from Tuesday, −2° by Thursday", wantEvidence: "Your warmest coat, the Navy Peacoat, is at repair", wantBadge: "−2°",
		},
		{
			name: "coldest first", forecast: lows(map[int]float64{0: -3, 1: -1}), items: []service.Item{coat, with(mac, func(i *service.Item) { i.InWash = true })},
			wantKey: "cold_snap:2026-12-25", wantHeadline: "Freezing from today, down to −3°", wantEvidence: "Your warmest coat, the Navy Peacoat, is ready", wantBadge: "−3°",
		},
		{
			name: "untyped jackets count, most worn first", forecast: lows(map[int]float64{1: -1}), items: []service.Item{bomber, with(leather, func(i *service.Item) { i.InWash = true }), blazer, scarf},
			wantKey: "cold_snap:2026-12-26", wantHeadline: "Freezing tomorrow, down to −1°", wantEvidence: "Your warmest jacket, the Black Leather Jacket, is in the wash", wantBadge: "−1°",
		},
		{
			name: "shows the user's units", forecast: map[string]service.Weather{"2026-12-27": {TempMin: -2, Units: service.UnitsImperial}},
			wantKey: "cold_snap:2026-12-27", wantHeadline: "Freezing on Sunday, down to 28°", wantEvidence: "1 day at or below freezing", wantBadge: "28°",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := service.BuildInbox(service.BuildInboxInput{Today: inboxToday, Items: tt.items, Forecast: tt.forecast})

			cards := cardsFor(view.Cards, "cold_snap")
			if tt.wantKey == "" {
				assert.Empty(t, cards)
				return
			}
			require.Len(t, cards, 1)
			assert.Equal(t, tt.wantKey, cards[0].Key)
			assert.Equal(t, tt.wantHeadline, cards[0].Headline)
			assert.Equal(t, tt.wantEvidence, cards[0].Evidence)
			assert.Equal(t, tt.wantBadge, cards[0].Badge)
			assert.Equal(t, service.InsightAction{Label: "Plan the week", Href: "/calendar", Record: "planned", ClearsOnSuccess: true}, cards[0].Action)
		})
	}
}

func TestUnitInboxColdSnapHistory(t *testing.T) {
	t.Parallel()

	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Peacoat", Category: "Outerwear", OuterwearType: "Coat"}
	boots := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "brown Boots", Category: "Shoes", ImageURL: "boots.jpg"}
	jumper := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Aran Jumper", Category: "Knitwear"}
	scarf := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Wool Scarf", Category: "Accessories", AccessoryType: "Scarf"}
	parka := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Olive Overcoat", Category: "Outerwear", OuterwearType: "Coat", Archived: true}
	gone := uuid.Must(uuid.NewV7())
	day := func(daysAgo int) time.Time { return inboxToday.AddDate(0, 0, -daysAgo) }
	wear := func(item uuid.UUID, daysAgo int) service.ItemWear { return service.ItemWear{ItemID: item, WornOn: day(daysAgo)} }
	recorded := func(daysAgo int, low float64, basis service.WeatherLocationBasis) service.RecordedWeather {
		return service.RecordedWeather{Day: day(daysAgo), TempMinC: low, TempMaxC: low + 6, LocationBasis: basis}
	}
	weather := func(rows ...service.RecordedWeather) map[time.Time]service.RecordedWeather {
		out := map[time.Time]service.RecordedWeather{}
		for _, r := range rows {
			out[r.Day] = r
		}
		return out
	}
	forecast := map[string]service.Weather{"2026-12-26": {TempMin: -1}, "2026-12-27": {TempMin: -3}}

	tests := []struct {
		name        string
		forecast    map[string]service.Weather
		wears       []service.ItemWear
		weather     map[time.Time]service.RecordedWeather
		want        *service.ColdHistory
		wantSummary string
		wantDay     string
	}{
		{name: "no recorded weather", forecast: forecast, wears: []service.ItemWear{wear(coat.ID, 30)}},
		{
			name: "most recent cold day wins and warmer recent days are skipped", forecast: forecast,
			wears:   []service.ItemWear{wear(jumper.ID, 3), wear(coat.ID, 30), wear(boots.ID, 300)},
			weather: weather(recorded(3, 4, service.WeatherHomeDaily), recorded(30, -3, service.WeatherTrip), recorded(300, -8, service.WeatherHomeDaily)),
			want: &service.ColdHistory{Day: day(30), LowC: -3, Basis: service.WeatherTrip, Items: []service.ItemRef{
				{ID: coat.ID, Name: coat.Name, Category: coat.Category},
			}},
			wantSummary: "Last time it was this cold, you wore the Navy Peacoat.", wantDay: "25 Nov 2026 · daily low −3°C",
		},
		{
			name: "days with only deleted items and today are not evidence", forecast: forecast,
			wears:   []service.ItemWear{wear(coat.ID, 0), {ItemID: gone, WornOn: day(2)}, wear(boots.ID, 9)},
			weather: weather(recorded(0, -5, service.WeatherHomeDaily), recorded(2, -5, service.WeatherHomeDaily), recorded(9, -3, service.WeatherHomeDaily)),
			want: &service.ColdHistory{Day: day(9), LowC: -3, Basis: service.WeatherHomeDaily, Items: []service.ItemRef{
				{ID: boots.ID, Name: boots.Name, Category: boots.Category, ImageURL: boots.ImageURL},
			}},
			wantSummary: "Last time it was this cold, you wore the brown Boots.", wantDay: "16 Dec 2026 · daily low −3°C",
		},
		{
			name: "outdoor outerwear first then name, archived pieces count", forecast: forecast,
			wears:   []service.ItemWear{wear(boots.ID, 5), wear(boots.ID, 5), wear(parka.ID, 5), wear(coat.ID, 5)},
			weather: weather(recorded(5, -4, service.WeatherHomeAssumed)),
			want: &service.ColdHistory{Day: day(5), LowC: -4, Basis: service.WeatherHomeAssumed, Items: []service.ItemRef{
				{ID: coat.ID, Name: coat.Name, Category: coat.Category},
				{ID: parka.ID, Name: parka.Name, Category: parka.Category, Note: "Archived"},
				{ID: boots.ID, Name: boots.Name, Category: boots.Category, ImageURL: boots.ImageURL},
			}},
			wantSummary: "Last time it was this cold, you wore Navy Peacoat, Olive Overcoat and 1 more.", wantDay: "20 Dec 2026 · daily low −4°C",
		},
		{
			name: "two pieces, scarf is not outerwear", forecast: forecast,
			wears:   []service.ItemWear{wear(scarf.ID, 6), wear(jumper.ID, 6)},
			weather: weather(recorded(6, -3, service.WeatherHomeDaily)),
			want: &service.ColdHistory{Day: day(6), LowC: -3, Basis: service.WeatherHomeDaily, Items: []service.ItemRef{
				{ID: jumper.ID, Name: jumper.Name, Category: jumper.Category},
				{ID: scarf.ID, Name: scarf.Name, Category: scarf.Category},
			}},
			wantSummary: "Last time it was this cold, you wore Aran Jumper and Wool Scarf.", wantDay: "19 Dec 2026 · daily low −3°C",
		},
		{
			name: "compares in Celsius, shows the user's units", forecast: map[string]service.Weather{"2026-12-26": {TempMin: -2, Units: service.UnitsImperial}},
			wears:   []service.ItemWear{wear(coat.ID, 4), wear(boots.ID, 8)},
			weather: weather(recorded(4, -1.9, service.WeatherHomeDaily), recorded(8, -2, service.WeatherHomeDaily)),
			want: &service.ColdHistory{Day: day(8), LowC: -2, Units: service.UnitsImperial, Basis: service.WeatherHomeDaily, Items: []service.ItemRef{
				{ID: boots.ID, Name: boots.Name, Category: boots.Category, ImageURL: boots.ImageURL},
			}},
			wantSummary: "Last time it was this cold, you wore the brown Boots.", wantDay: "17 Dec 2026 · daily low 28°F",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			view := service.BuildInbox(service.BuildInboxInput{
				Today: inboxToday, Items: []service.Item{coat, boots, jumper, scarf}, Archived: []service.Item{parka},
				ItemWears: tt.wears, Forecast: tt.forecast, RecordedWeather: tt.weather,
			})

			cards := cardsFor(view.Cards, "cold_snap")
			require.Len(t, cards, 1)
			assert.Equal(t, tt.want, cards[0].LastCold)
			if tt.want == nil {
				return
			}
			assert.Equal(t, tt.wantSummary, cards[0].LastCold.Summary())
			assert.Equal(t, tt.wantDay, cards[0].LastCold.DayLine())
			assert.Equal(t, "Your warmest coat, the Navy Peacoat, is ready", cards[0].Evidence)
		})
	}
}

var inboxToday = time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

func bought(name string, minor int64, on time.Time) service.Item {
	return service.Item{
		ID: uuid.Must(uuid.NewV7()), Name: name, WearCount: 1, CreatedAt: on, AcquiredOn: ptr(on),
		Price: &service.Money{Minor: minor, Currency: "GBP"},
	}
}

func washing(name string, daysAgo int) service.Item {
	return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, InWash: true, InWashSince: ptr(inboxToday.AddDate(0, 0, -daysAgo).Add(9 * time.Hour)), CreatedAt: inboxToday, WearCount: 3}
}

func with(item service.Item, edit func(*service.Item)) service.Item {
	if item.Price != nil {
		price := *item.Price
		item.Price = &price
	}
	edit(&item)
	return item
}

func cardsFor(cards []service.Insight, rule string) []service.Insight {
	var out []service.Insight
	for _, c := range cards {
		if c.Rule == rule {
			out = append(out, c)
		}
	}
	return out
}

func cardFor(cards []service.Insight, itemName string) service.Insight {
	for _, c := range cards {
		if len(c.Items) > 0 && c.Items[0].Name == itemName {
			return c
		}
	}
	return service.Insight{}
}

func refNames(refs []service.ItemRef) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = r.Name
	}
	return out
}
