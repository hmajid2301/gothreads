package layouts

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"gothreads/internal/identity"
)

type navTab struct {
	href  string
	page  string
	icon  string
	label string
}

var primaryTabs = []navTab{
	{href: "/", page: "home", icon: "home", label: "Home"},
	{href: "/wardrobe", page: "wardrobe", icon: "wardrobe", label: "Wardrobe"},
	{href: "/outfits", page: "outfits", icon: "outfits", label: "Outfits"},
	{href: "/calendar", page: "calendar", icon: "calendar", label: "Calendar"},
	{href: "/ask", page: "ask", icon: "ask", label: "Ask"},
}

var (
	tabBarStart = []navTab{primaryTabs[0], primaryTabs[1]}
	tabBarEnd   = []navTab{primaryTabs[2], primaryTabs[3]}
)

type moreDestination struct {
	href  string
	page  string
	icon  string
	label string
	blurb string
}

type moreGroup struct {
	title        string
	destinations []moreDestination
}

var moreGroups = []moreGroup{
	{title: "Care", destinations: []moreDestination{
		{href: "/wardrobe?due=1", page: "laundry", icon: "laundry", label: "Laundry", blurb: "Opens Wardrobe filtered to what's due"},
		{href: "/repairs", page: "repairs", icon: "repairs", label: "Repairs", blurb: "Clothes at the tailor or cobbler"},
		{href: "/wardrobe/clean-out", page: "cleanout", icon: "cleanout", label: "Clean-out", blurb: "Keep, sell, donate or repair, card by card"},
	}},
	{title: "Plan & shop", destinations: []moreDestination{
		{href: "/trips", page: "trips", icon: "trips", label: "Trips", blurb: "Plan and pack for a trip"},
		{href: "/wishlist", page: "wishlist", icon: "wishlist", label: "Wishlist", blurb: "Things you want to buy"},
	}},
	{title: "You", destinations: []moreDestination{
		{href: "/insights", page: "insights", icon: "insights", label: "Insights", blurb: "How you wear your wardrobe"},
		{href: "/sizes", page: "sizes", icon: "sizes", label: "Sizes", blurb: "Measurements and usual sizes"},
		{href: "/taste", page: "taste", icon: "taste", label: "Your taste", blurb: "What threads has learned you like"},
		{href: "/sharing", page: "sharing", icon: "sharing", label: "Sharing", blurb: "Outfit and collection links"},
	}},
}

func isMorePage(page string) bool {
	return slices.ContainsFunc(moreGroups, func(g moreGroup) bool {
		return slices.ContainsFunc(g.destinations, func(d moreDestination) bool { return d.page == page })
	})
}

type morePanel string

const (
	morePanelDesktop morePanel = "more-panel"
	morePanelSheet   morePanel = "more-sheet"
)

func (p morePanel) labelID(page string) string {
	return fmt.Sprintf("%s-%s-label", p, page)
}

func (p morePanel) groupID(i int) string {
	return fmt.Sprintf("%s-group-%d", p, i)
}

func (p morePanel) hintID(page string) string {
	return fmt.Sprintf("%s-%s-hint", p, page)
}

type MoreHint struct {
	Page  string
	Text  string
	Alert string
}

func LaundryHint(due int) MoreHint {
	if due == 0 {
		return MoreHint{Page: "laundry", Text: "Nothing to wash"}
	}
	return MoreHint{Page: "laundry", Text: fmt.Sprintf("%d to wash", due)}
}

type RepairCounts struct {
	Away    int
	Overdue int
}

func RepairsHint(c RepairCounts) MoreHint {
	if c.Away == 0 {
		return MoreHint{Page: "repairs", Text: "Nothing at repair"}
	}
	hint := MoreHint{Page: "repairs", Text: fmt.Sprintf("%d at repair", c.Away)}
	if c.Overdue > 0 {
		hint.Alert = fmt.Sprintf("%d overdue", c.Overdue)
	}
	return hint
}

type NextTrip struct {
	Destination    string
	Depart, Return time.Time
}

func TripsHint(next *NextTrip, today time.Time) MoreHint {
	switch {
	case next == nil:
		return MoreHint{Page: "trips", Text: "None coming up"}
	case !next.Depart.After(today):
		return MoreHint{Page: "trips", Text: fmt.Sprintf("%s until %s", next.Destination, next.Return.Format("2 Jan"))}
	default:
		return MoreHint{Page: "trips", Text: fmt.Sprintf("%s from %s", next.Destination, next.Depart.Format("2 Jan"))}
	}
}

func WishlistHint(wants int) MoreHint {
	switch wants {
	case 0:
		return MoreHint{Page: "wishlist", Text: "Nothing on it yet"}
	case 1:
		return MoreHint{Page: "wishlist", Text: "1 want"}
	default:
		return MoreHint{Page: "wishlist", Text: fmt.Sprintf("%d wants", wants)}
	}
}

func InsightsHint(cards int) MoreHint {
	if cards == 0 {
		return MoreHint{Page: "insights", Text: "All caught up"}
	}
	return MoreHint{Page: "insights", Text: fmt.Sprintf("%d to look at", cards)}
}

func SharingHint(active int) MoreHint {
	switch active {
	case 0:
		return MoreHint{Page: "sharing", Text: "No active links"}
	case 1:
		return MoreHint{Page: "sharing", Text: "1 active link"}
	default:
		return MoreHint{Page: "sharing", Text: fmt.Sprintf("%d active links", active)}
	}
}

func tabIconClass(active bool) string {
	if active {
		return "border-border bg-secondary text-ink flex h-7 w-12 items-center justify-center rounded-full border-2"
	}
	return "border-transparent flex h-7 w-12 items-center justify-center rounded-full border-2"
}

func tabLabelClass(active bool) string {
	if active {
		return "text-foreground"
	}
	return "text-muted-foreground"
}

func navLinkClass(active bool) string {
	if active {
		return "border-border bg-secondary text-ink rounded-full border-2 px-2 py-1.5 text-sm font-semibold whitespace-nowrap transition-colors lg:px-4"
	}
	return "border-transparent text-muted-foreground hover:text-foreground hover:bg-surface rounded-full border-2 px-2 py-1.5 text-sm font-semibold whitespace-nowrap transition-colors lg:px-4"
}

func moreButtonClass(active bool) string {
	if active {
		return "border-border bg-secondary text-ink inline-flex cursor-pointer items-center gap-1 rounded-full border-2 px-2 py-1.5 text-sm font-semibold whitespace-nowrap transition-colors lg:px-4"
	}
	return "border-transparent text-muted-foreground hover:text-foreground hover:bg-surface aria-expanded:border-border aria-expanded:bg-surface aria-expanded:text-foreground inline-flex cursor-pointer items-center gap-1 rounded-full border-2 px-2 py-1.5 text-sm font-semibold whitespace-nowrap transition-colors lg:px-4"
}

func moreLinkClass(active bool) string {
	if active {
		return "border-border bg-secondary text-ink flex items-start gap-3 rounded-xl border-2 p-2"
	}
	return "border-transparent text-foreground hover:bg-surface flex items-start gap-3 rounded-xl border-2 p-2"
}

func moreKeysClass(active bool) string {
	if active {
		return "text-ink font-mono text-xs font-normal"
	}
	return "text-muted-foreground font-mono text-xs font-normal"
}

func iconLinkClass(active bool) string {
	if active {
		return "border-border bg-secondary text-ink flex h-9 w-9 items-center justify-center rounded-full border-2"
	}
	return "border-border bg-card hover:bg-surface flex h-9 w-9 items-center justify-center rounded-full border-2"
}

func accountButtonClass(active bool) string {
	if active {
		return "border-border bg-secondary text-ink flex h-9 w-9 cursor-pointer items-center justify-center rounded-full border-2 transition-colors"
	}
	return "border-border bg-card hover:bg-surface flex h-9 w-9 cursor-pointer items-center justify-center rounded-full border-2 transition-colors"
}

func accountName(ctx context.Context) string {
	if name := strings.TrimSpace(identity.GetFromContext(ctx).Name); name != "" {
		return name
	}
	return "Your account"
}

func initial(name string) string {
	for _, r := range strings.TrimSpace(name) {
		return strings.ToUpper(string(r))
	}
	return ""
}
