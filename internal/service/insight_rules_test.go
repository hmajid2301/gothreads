package service_test

import (
	"fmt"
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
		{name: "priority order, two per rule", want: []string{"stuck_wash", "Suit 2", "Suit 1", "Knit 2", "Knit 1"}},
		{
			name: "a suppressed card lets the next one surface",
			suppressed: func(all []service.Insight) map[string]bool {
				return map[string]bool{all[0].Key: true, cardFor(all, "Knit 2").Key: true}
			},
			want: []string{"Suit 2", "Suit 1", "Knit 1", "Knit 0"},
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

var inboxToday = time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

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
