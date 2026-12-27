package pages_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitInsightsPageInbox(t *testing.T) {
	t.Parallel()

	tee := service.ItemRef{ID: uuid.Must(uuid.NewV7()), Name: "White Tee", Note: "6 days"}
	knit := service.ItemRef{ID: uuid.Must(uuid.NewV7()), Name: "Cable Knit"}
	wash := service.Insight{
		Key: "stuck_wash:2026-12-19", Rule: service.RuleStuckWash, Headline: "White Tee has been in the wash for 6 days", Evidence: "Since Sat 19 Dec", Badge: "1",
		Items: []service.ItemRef{tee}, Action: service.InsightAction{Label: "Mark washed", Post: "/items/bulk", Record: "marked_washed", ClearsOnSuccess: true},
	}
	ghost := service.Insight{
		Key: fmt.Sprintf("never_worn:%s", knit.ID), Rule: service.RuleNeverWorn, Headline: "Cable Knit hasn't been worn yet", Evidence: "bought 75 days ago", Badge: "0×",
		Items: []service.ItemRef{knit}, Action: service.InsightAction{Label: "Style it", Href: fmt.Sprintf("/outfits/new?items=%s", knit.ID), Record: "styled", ClearsOnSuccess: true},
	}
	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	strip := service.InboxStrip{
		LoggedThisWeek: 6, WornThisMonth: 38, TotalItems: 86, Streak: 23, Washing: 7, AtRepair: 1,
		CostPerWear: gbp(94), CostPerWearDelta: gbp(-4),
	}
	full := service.InboxView{
		Cards: []service.Insight{wash, ghost}, Strip: strip, HasWears: true, ClearedLastWeek: 4,
		Cleared: []service.ClearedInsight{{Key: "stuck_wash:2026-12-02", Label: "Marked the wash done"}},
		Review:  service.ReviewLink{Year: 2026, Highlight: true, SoFar: true},
	}

	tests := []struct {
		name    string
		view    service.InboxView
		want    []string
		notWant []string
	}{
		{
			name: "full inbox",
			view: full,
			want: []string{
				"<!doctype html>", "<h1", "Insights",
				`id="insights-lead"`, ">2 things</b> worth a look this week.", "You cleared 4 last week.",
				`aria-label="Your numbers"`, "Days dressed", "6 of the last 7 days", "Wardrobe worn", "38 this month", "£0.94", "↓ 4p",
				"Logging streak", "Away", "7 <span", "washing", "at repair",
				`<h2 id="insight-cards-heading" class="text-foreground text-xl font-bold">Worth a look</h2>`,
				`role="group" aria-label="Show"`, `@click="kind = &#39;all&#39;"`, `@click="kind = &#39;stuck_wash&#39;"`, "In the wash", "Never worn",
				`All <span class="tabular-nums opacity-80">2</span>`, "aria-pressed:bg-info aria-pressed:text-ink",
				`<ol id="insight-list"`, `data-rule="stuck_wash"`, `x-show="kind === &#39;all&#39; || kind === &#39;stuck_wash&#39;"`, "x-cloak",
				`hx-get="/insights/cards/stuck_wash:2026-12-19"`, `hx-trigger="toggle once"`, "bg-info text-ink", "bg-accent text-ink",
				`hx-post="/items/bulk"`, `&#34;insight&#34;:&#34;stuck_wash:2026-12-19&#34;`, `&#34;action&#34;:&#34;washed&#34;`, tee.ID.String(),
				`hx-swap="delete"`, "Mark washed",
				fmt.Sprintf(`hx-post="/insights/cards/never_worn:%s/clear?next=%%2Foutfits%%2Fnew%%3Fitems%%3D%s&amp;action=styled"`, knit.ID, knit.ID), "Style it",
				"Cleared this month · 1", "✓ Marked the wash done",
				`action="/ask"`, `name="q"`, "Ask the stylist", "Ask about your wardrobe", `placeholder="Which jumper do I wear least?"`,
				`href="/insights/2026"`, "Your 2026 so far →",
			},
			notWant: []string{"Log a few wears and this fills up.", "threaded", ":class", "All numbers", "/insights/stats"},
		},
		{
			name:    "no cards",
			view:    service.InboxView{Strip: strip, HasWears: true, Cleared: full.Cleared},
			want:    []string{`<section id="insight-cards" hidden></section>`, "Days dressed", "Cleared this month · 1"},
			notWant: []string{`id="insight-list"`, "You cleared", `role="group" aria-label="Show"`, "worth a look this week.", "Worth a look"},
		},
		{
			name:    "no cards but cleared last week",
			view:    service.InboxView{Strip: strip, HasWears: true, ClearedLastWeek: 3},
			want:    []string{`<section id="insight-cards" hidden></section>`, "You cleared 3 last week."},
			notWant: []string{"worth a look this week."},
		},
		{
			name: "a repair card opens the repair modal with its key",
			view: service.InboxView{HasWears: true, Cards: []service.Insight{{
				Key: fmt.Sprintf("repair_due:%s:abc", knit.ID), Rule: service.RuleRepairDue, Headline: "Resole time for the Brown Work Boots", Badge: "118",
				Action: service.InsightAction{
					Label: "Log a repair", Modal: fmt.Sprintf("/items/%s/repairs/new?mode=away", knit.ID), Href: fmt.Sprintf("/items/%s", knit.ID),
					Record: "logged_repair", ClearsOnSuccess: true,
				},
			}}},
			want: []string{
				fmt.Sprintf(`hx-get="/items/%s/repairs/new?mode=away&amp;insight=repair_due%%3A%s%%3Aabc"`, knit.ID, knit.ID), `hx-target="#repair-modal"`,
				"open-repair-modal", `id="repair-modal"`, "Log a repair", "bg-primary-light text-ink", "Repairs",
			},
			notWant: []string{"/clear?next=", `role="group" aria-label="Show"`},
		},
		{
			name:    "no wears ever",
			view:    service.InboxView{},
			want:    []string{"Log a few wears and this fills up.", `href="/calendar"`, `<section id="insight-cards" hidden></section>`},
			notWant: []string{"Days dressed", "Cleared this month"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := render(t, inboxPage(tt.view))

			for _, s := range tt.want {
				assert.Contains(t, got, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, got, s)
			}
			assert.NotContains(t, got, ":class", "htmx snapshots this page for Back, so Alpine toggles attributes, not classes")
		})
	}
}

func TestUnitInsightsInboxReviewLink(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		link    service.ReviewLink
		want    []string
		notWant string
	}{
		{name: "December is a highlight button", link: service.ReviewLink{Year: 2026, Highlight: true}, want: []string{`href="/insights/2026"`, "Your 2026, threaded →", "bg-highlight"}},
		{name: "otherwise a small link", link: service.ReviewLink{Year: 2026}, want: []string{`href="/insights/2026"`, "underline"}, notWant: "bg-highlight text-ink shadow-btn"},
		{name: "the year in progress reads so far", link: service.ReviewLink{Year: 2026, SoFar: true}, want: []string{"Your 2026 so far →"}, notWant: "threaded"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, inboxPage(service.InboxView{Review: tt.link}))

			link := html[strings.Index(html, "data-year-link"):]
			link = link[:strings.Index(link, "</a>")]
			for _, s := range tt.want {
				assert.Contains(t, link, s)
			}
			if tt.notWant != "" {
				assert.NotContains(t, link, tt.notWant)
			}
		})
	}
}

func TestUnitInsightRowIDs(t *testing.T) {
	t.Parallel()

	view := service.InboxView{HasWears: true, Cards: []service.Insight{
		{Key: "stuck_wash:2026-12-19", Rule: service.RuleStuckWash, Headline: "A"},
		{Key: "stuck_wash:2026-12-20", Rule: service.RuleStuckWash, Headline: "B"},
	}}

	got := render(t, inboxPage(view))

	ids := regexp.MustCompile(`<li id="insight-[0-9a-f]{8}"`).FindAllString(got, -1)
	require.Len(t, ids, 2)
	assert.NotEqual(t, ids[0], ids[1])
}

func TestUnitInsightCardDetail(t *testing.T) {
	t.Parallel()

	suit := service.ItemRef{ID: uuid.Must(uuid.NewV7()), Name: "Navy Suit", ImageURL: "/images/suit.jpg"}
	card := service.Insight{
		Key: fmt.Sprintf("high_cpw:%s:2026-12", suit.ID), Rule: service.RuleHighCPW, Headline: "Navy Suit costs £133 a wear",
		Why: "Priced pieces costing £20 or more a wear.", Items: []service.ItemRef{suit},
		Facts: []service.InsightFact{{Label: "Per wear", Value: "£133"}},
	}

	got := render(t, pages.InsightCardDetail(card))

	for _, s := range []string{
		"Navy Suit", fmt.Sprintf(`href="/items/%s"`, suit.ID), "Per wear", "£133", "Priced pieces costing £20 or more a wear.",
		fmt.Sprintf(`hx-post="/insights/cards/high_cpw:%s:2026-12/clear"`, suit.ID), ">Done<",
		fmt.Sprintf(`hx-post="/insights/cards/high_cpw:%s:2026-12/snooze"`, suit.ID), "Snooze a week",
		fmt.Sprintf(`hx-post="/insights/cards/high_cpw:%s:2026-12/dismiss"`, suit.ID), "Not useful",
		`hx-target="closest li"`, `hx-swap="outerHTML"`,
	} {
		assert.Contains(t, got, s)
	}
}

func TestUnitInsightColdSnapHistory(t *testing.T) {
	t.Parallel()

	coat := service.ItemRef{ID: uuid.Must(uuid.NewV7()), Name: "Navy Peacoat", Category: "Outerwear", ImageURL: "/images/coat.jpg"}
	boots := service.ItemRef{ID: uuid.Must(uuid.NewV7()), Name: "Brown Boots", Category: "Shoes", Note: "Archived"}
	last := func(basis service.WeatherLocationBasis) *service.ColdHistory {
		return &service.ColdHistory{Day: time.Date(2025, 2, 12, 0, 0, 0, 0, time.UTC), LowC: -3, Basis: basis, Items: []service.ItemRef{coat, boots}}
	}
	card := func(h *service.ColdHistory) service.Insight {
		return service.Insight{
			Key: "cold_snap:2026-12-27", Rule: service.RuleColdSnap, Headline: "Freezing on Sunday, down to −2°", Badge: "−2°",
			Evidence: "Your warmest coat, the Navy Peacoat, is ready", LastCold: h,
			Action: service.InsightAction{Label: "Plan the week", Href: "/calendar", Record: "planned", ClearsOnSuccess: true},
		}
	}
	summary := "Last time it was this cold, you wore Navy Peacoat and Brown Boots."

	tests := []struct {
		name    string
		part    templ.Component
		want    []string
		notWant []string
	}{
		{
			name:    "inbox summary",
			part:    inboxPage(service.InboxView{HasWears: true, Cards: []service.Insight{card(last(service.WeatherHomeDaily))}}),
			want:    []string{"Your warmest coat, the Navy Peacoat, is ready", summary},
			notWant: []string{"daily low"},
		},
		{
			name: "detail with the day, pieces and attribution",
			part: pages.InsightCardDetail(card(last(service.WeatherTrip))),
			want: []string{
				`aria-label="Last time it was this cold"`, summary, "12 Feb 2025 · daily low −3°C", `aria-label="Pieces worn that day"`,
				fmt.Sprintf(`href="/items/%s"`, coat.ID), fmt.Sprintf(`href="/items/%s"`, boots.ID), "Archived",
				`href="https://open-meteo.com/"`, "Weather data: Open-Meteo", "Daily model estimates; temperatures rounded for display.",
				"Snooze a week",
			},
			notWant: []string{"Estimated using your saved home location"},
		},
		{
			name: "detail discloses an assumed home location",
			part: pages.InsightCardDetail(card(last(service.WeatherHomeAssumed))),
			want: []string{"Estimated using your saved home location."},
		},
		{
			name:    "no match keeps the forecast card",
			part:    pages.InsightCardDetail(card(nil)),
			want:    []string{"Snooze a week"},
			notWant: []string{"Last time it was this cold", "Open-Meteo", "Pieces worn that day"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := render(t, tt.part)

			for _, s := range tt.want {
				assert.Contains(t, got, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, got, s)
			}
		})
	}
}

func inboxPage(inbox service.InboxView) templ.Component {
	spend := &service.CurrencySpend{Total: service.Money{Minor: 9400, Currency: "GBP"}, Wears: 100}
	return pages.Insights(pages.InsightsView{Insights: service.Insights{Range: service.InsightsRange90d, RangeDays: 90, Spend: spend}, Inbox: inbox})
}
