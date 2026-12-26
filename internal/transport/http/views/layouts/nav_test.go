package layouts_test

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/transport/http/views/layouts"
)

func TestUnitBaseTabBar(t *testing.T) {
	t.Parallel()

	tests := []struct {
		page        string
		wantCurrent string
	}{
		{page: "home", wantCurrent: "/"},
		{page: "wardrobe", wantCurrent: "/wardrobe"},
		{page: "outfits", wantCurrent: "/outfits"},
		{page: "calendar", wantCurrent: "/calendar"},
		{page: "add", wantCurrent: "/items/new"},
		{page: "laundry"},
		{page: "ask"},
		{page: "settings"},
	}

	for _, tt := range tests {
		t.Run(tt.page, func(t *testing.T) {
			t.Parallel()

			bar := section(t, render(t, t.Context(), tt.page), `<nav aria-label="Main" class="border-border bg-card pb-safe-area`, `</nav>`)

			assert.Equal(t, []string{"/", "/wardrobe", "/items/new", "/outfits", "/calendar"}, hrefs(bar))
			assert.Equal(t, currentHrefs(tt.wantCurrent), currentLinks(bar))
			wantActiveIcons := 0
			if tt.wantCurrent != "" && tt.wantCurrent != "/items/new" {
				wantActiveIcons = 1
			}
			assert.Equal(t, wantActiveIcons, strings.Count(bar, `border-border bg-secondary text-ink flex h-7 w-12`))
		})
	}

	t.Run("bar is fixed to the bottom on phones only", func(t *testing.T) {
		t.Parallel()

		html := render(t, t.Context(), "home")

		assert.Regexp(t, `<div id="mobile-nav" x-data="\{ moreOpen: false \}" class="md:hidden">`, html)
		assert.Regexp(t, `<nav aria-label="Main" class="[^"]*\bfixed inset-x-0 bottom-0 z-40\b[^"]*\btabbar-hidden:hidden"`, html)
		assert.Regexp(t, `<a href="/items/new" aria-keyshortcuts="n i"[^>]*>\s*<span class="[^"]*\bbg-primary text-ink -mt-6\b`, html)
		assert.NotContains(t, html, `aria-label="Open menu"`)
	})
}

func TestUnitBaseDesktopNav(t *testing.T) {
	t.Parallel()

	tests := []struct {
		page        string
		wantCurrent string
		wantMoreOn  bool
	}{
		{page: "home", wantCurrent: "/"},
		{page: "ask", wantCurrent: "/ask"},
		{page: "laundry", wantCurrent: "/wardrobe?due=1", wantMoreOn: true},
		{page: "trips", wantCurrent: "/trips", wantMoreOn: true},
		{page: "cleanout", wantCurrent: "/wardrobe/clean-out", wantMoreOn: true},
		{page: "taste", wantCurrent: "/taste", wantMoreOn: true},
		{page: "settings"},
	}

	for _, tt := range tests {
		t.Run(tt.page, func(t *testing.T) {
			t.Parallel()

			html := render(t, t.Context(), tt.page)
			nav := section(t, html, `<nav aria-label="Main" class="flex items-center gap-2">`, `</nav>`)
			more := section(t, nav, `data-menu="more"`, `id="more-panel"`)

			assert.Equal(t, []string{
				"/", "/wardrobe", "/outfits", "/calendar", "/ask",
				"/wardrobe?due=1", "/repairs", "/wardrobe/clean-out", "/trips", "/wishlist", "/insights", "/sizes", "/taste", "/sharing",
			}, hrefs(nav))
			assert.Equal(t, currentHrefs(tt.wantCurrent), currentLinks(nav))
			assert.Equal(t, tt.wantMoreOn, strings.Contains(more, `class="border-border bg-secondary text-ink`))
			assert.Equal(t, tt.page == "settings", strings.Contains(section(t, html, `data-menu="account"`, `</header>`), `class="border-border bg-secondary text-ink`))
		})
	}

	t.Run("more is a disclosure that loads counts on open", func(t *testing.T) {
		t.Parallel()

		html := render(t, t.Context(), "home")
		more := section(t, html, `data-menu="more"`, `</nav>`)

		assert.Regexp(t, `<button type="button" x-ref="toggle" @click="open = !open; if \(open\) \$dispatch\('nav-more-open'\)" aria-controls="more-panel" :aria-expanded="open.toString\(\)" aria-expanded="false"`, more)
		assert.Contains(t, more, `@keydown.escape="if (open) { open = false; $refs.toggle.focus() }"`)
		assert.Regexp(t, `<div x-show="open" x-cloak[^>]*>\s*<div id="more-panel"`, more)
		for _, group := range []string{"Care", "Plan &amp; shop", "You"} {
			assert.Contains(t, more, ">"+group+"</p>")
		}
		assert.Contains(t, more, `aria-labelledby="more-panel-laundry-label" aria-describedby="more-panel-laundry-hint" aria-keyshortcuts="g l"`)
		assert.Regexp(t, `<span id="more-panel-laundry-hint" class="block text-xs leading-snug opacity-80">Opens Wardrobe filtered to what&#39;s due\s*</span>`, more)
		assert.Contains(t, html, `<div hx-get="/nav/more" hx-trigger="nav-more-open once from:body" hx-swap="none" class="hidden"></div>`)
	})
}

func TestUnitBaseMoreSheet(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ctx     func(context.Context) context.Context
		want    []string
		missing []string
	}{
		{
			name: "signed in user",
			ctx: func(ctx context.Context) context.Context {
				return identity.SetInContext(ctx, identity.User{Name: "haseeb", Email: "h@example.com", IsAuthenticated: true})
			},
			want: []string{`<span aria-hidden="true">H</span>`, `<h2 id="more-sheet-title" class="text-foreground truncate font-bold">haseeb</h2>`, `h@example.com`},
		},
		{
			name:    "no name falls back to an icon",
			ctx:     func(ctx context.Context) context.Context { return ctx },
			want:    []string{`>Your account</h2>`},
			missing: []string{`<span aria-hidden="true">H</span>`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, tt.ctx(t.Context()), "sizes")
			sheet := section(t, html, `<dialog id="more-sheet"`, `</dialog>`)

			assert.Regexp(t, `<button type="button" x-ref="moreButton" @click="\$refs.more.showModal\(\); moreOpen = true; \$dispatch\('nav-more-open'\)" aria-label="More" aria-haspopup="dialog" aria-controls="more-sheet" :aria-expanded="moreOpen.toString\(\)"`, html)
			assert.Contains(t, sheet, `aria-labelledby="more-sheet-title"`)
			assert.Contains(t, sheet, `@htmx:before-history-save.window="$refs.more.close()"`)
			assert.Regexp(t, `<button type="button" autofocus @click="\$refs.more.close\(\)" aria-label="Close"`, sheet)
			assert.Contains(t, sheet, `aria-label="Toggle theme"`)
			assert.Equal(t, []string{"/settings", "/wardrobe?due=1", "/repairs", "/wardrobe/clean-out", "/trips", "/wishlist", "/insights", "/sizes", "/taste", "/sharing", "/logout"}, hrefs(sheet))
			assert.Equal(t, []string{"/sizes"}, currentLinks(sheet))
			for _, s := range tt.want {
				assert.Contains(t, sheet, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, sheet, s)
			}
		})
	}
}

func TestUnitBaseClearsTabBar(t *testing.T) {
	t.Parallel()

	html := render(t, t.Context(), "home")

	assert.Contains(t, html, `content="width=device-width, initial-scale=1.0, viewport-fit=cover"`)
	assert.Regexp(t, `<main id="main"[^>]*class="[^"]*\bpb-clear-tabs max-md:tabbar-hidden:pb-4 md:pt-24 md:pb-8\b`, html)
	for _, m := range regexp.MustCompile(`<[^>]*x-show=[^>]*>`).FindAllString(html, -1) {
		assert.Contains(t, m, "x-cloak")
		assert.NotRegexp(t, `\sid=`, m, "htmx settle copies attributes between same-id elements and would undo x-show after a boosted swap")
	}
}

func TestUnitMoreHintText(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name string
		got  layouts.MoreHint
		want layouts.MoreHint
	}{
		{name: "nothing to wash", got: layouts.LaundryHint(0), want: layouts.MoreHint{Page: "laundry", Text: "Nothing to wash"}},
		{name: "to wash", got: layouts.LaundryHint(8), want: layouts.MoreHint{Page: "laundry", Text: "8 to wash"}},
		{name: "no repairs", got: layouts.RepairsHint(layouts.RepairCounts{}), want: layouts.MoreHint{Page: "repairs", Text: "Nothing at repair"}},
		{name: "repairs on time", got: layouts.RepairsHint(layouts.RepairCounts{Away: 2}), want: layouts.MoreHint{Page: "repairs", Text: "2 at repair"}},
		{name: "repairs overdue", got: layouts.RepairsHint(layouts.RepairCounts{Away: 2, Overdue: 1}), want: layouts.MoreHint{Page: "repairs", Text: "2 at repair", Alert: "1 overdue"}},
		{name: "no trip", got: layouts.TripsHint(nil, today), want: layouts.MoreHint{Page: "trips", Text: "None coming up"}},
		{
			name: "upcoming trip",
			got:  layouts.TripsHint(&layouts.NextTrip{Destination: "Lisbon", Depart: today.AddDate(0, 0, 7), Return: today.AddDate(0, 0, 10)}, today),
			want: layouts.MoreHint{Page: "trips", Text: "Lisbon from 2 Jan"},
		},
		{
			name: "trip under way",
			got:  layouts.TripsHint(&layouts.NextTrip{Destination: "Lisbon", Depart: today, Return: today.AddDate(0, 0, 3)}, today),
			want: layouts.MoreHint{Page: "trips", Text: "Lisbon until 29 Dec"},
		},
		{name: "empty wishlist", got: layouts.WishlistHint(0), want: layouts.MoreHint{Page: "wishlist", Text: "Nothing on it yet"}},
		{name: "one want", got: layouts.WishlistHint(1), want: layouts.MoreHint{Page: "wishlist", Text: "1 want"}},
		{name: "wants", got: layouts.WishlistHint(3), want: layouts.MoreHint{Page: "wishlist", Text: "3 wants"}},
		{name: "no insights", got: layouts.InsightsHint(0), want: layouts.MoreHint{Page: "insights", Text: "All caught up"}},
		{name: "insights", got: layouts.InsightsHint(3), want: layouts.MoreHint{Page: "insights", Text: "3 to look at"}},
		{name: "no links", got: layouts.SharingHint(0), want: layouts.MoreHint{Page: "sharing", Text: "No active links"}},
		{name: "one link", got: layouts.SharingHint(1), want: layouts.MoreHint{Page: "sharing", Text: "1 active link"}},
		{name: "links", got: layouts.SharingHint(4), want: layouts.MoreHint{Page: "sharing", Text: "4 active links"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, tt.got)
		})
	}
}

func TestUnitMoreHintsSwapIntoBothPanels(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, layouts.MoreHints([]layouts.MoreHint{
		layouts.LaundryHint(8),
		layouts.RepairsHint(layouts.RepairCounts{Away: 2, Overdue: 1}),
	}).Render(t.Context(), &buf))
	html := buf.String()

	for _, panel := range []string{"more-panel", "more-sheet"} {
		assert.Regexp(t, `<span id="`+panel+`-laundry-hint" hx-swap-oob="true" class="block text-xs leading-snug opacity-80">8 to wash\s*</span>`, html)
		assert.Regexp(t, `<span id="`+panel+`-repairs-hint" hx-swap-oob="true"[^>]*>2 at repair\s*<span class="border-border bg-accent text-ink[^"]*">1 overdue</span></span>`, html)
	}
	assert.Equal(t, 4, strings.Count(html, `hx-swap-oob="true"`))
}

func TestUnitBaseQuickChrome(t *testing.T) {
	t.Parallel()

	mobileBar := `<div class="border-border bg-card px-safe-4 fixed top-0 right-0 left-0 z-40 flex h-14`
	mainClass := regexp.MustCompile(`<main id="main"[^>]*class="([^"]*)"`)

	tests := []struct {
		page       string
		wantBar    bool
		wantTopPad string
	}{
		{page: "home", wantBar: true, wantTopPad: "pt-20"},
		{page: "quick", wantBar: false, wantTopPad: "pt-6"},
	}

	for _, tt := range tests {
		t.Run(tt.page, func(t *testing.T) {
			t.Parallel()

			html := render(t, t.Context(), tt.page)

			assert.Equal(t, tt.wantBar, strings.Contains(html, mobileBar))
			assert.Contains(t, html, `<nav aria-label="Main" class="border-border bg-card pb-safe-area`, "the tab bar stays")
			m := mainClass.FindStringSubmatch(html)
			require.NotNil(t, m)
			assert.Contains(t, strings.Fields(m[1]), tt.wantTopPad)
		})
	}
}

func TestUnitBaseInstallPrompt(t *testing.T) {
	t.Parallel()

	html := render(t, t.Context(), "home")

	root := section(t, html, `<html`, `<head>`)
	assert.Regexp(t, `x-data="\{[^"]*installPrompt: null`, root)
	assert.Contains(t, root, `@beforeinstallprompt.window.prevent="installPrompt = $event"`)
	assert.Contains(t, root, `@appinstalled.window="installPrompt = null"`)
	sheet := section(t, html, `<dialog id="more-sheet"`, `</dialog>`)
	assert.Regexp(t, `<button type="button" x-show="installPrompt" x-cloak @click="installPrompt.prompt\(\); installPrompt = null"[^>]*>[\s\S]*Install go threads`, sheet)
}

func render(t *testing.T, ctx context.Context, page string) string {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, layouts.Base("T", page).Render(templ.WithChildren(ctx, templ.NopComponent), &buf))
	return buf.String()
}

func section(t *testing.T, html, start, end string) string {
	t.Helper()

	i := strings.Index(html, start)
	require.GreaterOrEqual(t, i, 0, start)
	j := strings.Index(html[i:], end)
	require.GreaterOrEqual(t, j, 0, end)
	return html[i : i+j]
}

var (
	hrefRe    = regexp.MustCompile(`<a href="([^"]+)"`)
	currentRe = regexp.MustCompile(`<a href="([^"]+)"[^>]*aria-current="page"`)
)

func hrefs(html string) []string {
	var out []string
	for _, m := range hrefRe.FindAllStringSubmatch(html, -1) {
		out = append(out, m[1])
	}
	return out
}

func currentLinks(html string) []string {
	var out []string
	for _, m := range currentRe.FindAllStringSubmatch(html, -1) {
		out = append(out, m[1])
	}
	return out
}

func currentHrefs(href string) []string {
	if href == "" {
		return nil
	}
	return []string{href}
}
