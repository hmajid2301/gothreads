package components

import (
	"slices"
	"strings"
)

const maxJumps = 4

type Jump struct {
	Href    string
	Icon    string
	Label   string
	Blurb   string
	Aliases []string
}

var JumpPages = []Jump{
	{Href: "/wardrobe?due=1", Icon: "laundry", Label: "Laundry", Blurb: "Opens Wardrobe filtered to what's due", Aliases: []string{"wash"}},
	{Href: "/repairs", Icon: "repairs", Label: "Repairs", Blurb: "Clothes at the tailor or cobbler", Aliases: []string{"tailor", "cobbler"}},
	{Href: "/wardrobe/clean-out", Icon: "cleanout", Label: "Clean-out", Blurb: "Keep, sell, donate or repair, card by card", Aliases: []string{"declutter"}},
	{Href: "/trips", Icon: "trips", Label: "Trips", Blurb: "Plan and pack for a trip"},
	{Href: "/wishlist", Icon: "wishlist", Label: "Wishlist", Blurb: "Things you want to buy", Aliases: []string{"wants"}},
	{Href: "/insights", Icon: "insights", Label: "Insights", Blurb: "How you wear your wardrobe", Aliases: []string{"stats"}},
	{Href: "/sizes", Icon: "sizes", Label: "Sizes", Blurb: "Measurements and usual sizes", Aliases: []string{"measurements"}},
	{Href: "/taste", Icon: "taste", Label: "Your taste", Blurb: "What threads has learned you like", Aliases: []string{"preferences", "likes"}},
	{Href: "/sharing", Icon: "sharing", Label: "Sharing", Blurb: "Outfit and collection links"},
	{Href: "/settings", Icon: "settings", Label: "Settings", Blurb: "Account, import and export"},
	{Href: "/calendar", Icon: "calendar", Label: "Calendar", Blurb: "What you wore and what's planned"},
	{Href: "/collections", Icon: "basket", Label: "Collections", Blurb: "Groups of items you've saved"},
}

var JumpActions = []Jump{
	{Href: "/items/new", Icon: "add", Label: "Add an item", Aliases: []string{"new item"}},
	{Href: "/outfits/new", Icon: "outfits", Label: "New outfit", Aliases: []string{"add outfit"}},
	{Href: "/repairs", Icon: "repairs", Label: "Log a repair"},
	{Href: "/calendar", Icon: "calendar", Label: "Plan a day"},
}

// Ranks: 0 label prefix, 1 word or alias prefix, 2 substring anywhere, -1 no match.
func jumpRank(j Jump, query string) int {
	label := strings.ToLower(j.Label)
	if strings.HasPrefix(label, query) {
		return 0
	}
	terms := append(strings.Fields(label), j.Aliases...)
	if slices.ContainsFunc(terms, func(term string) bool { return strings.HasPrefix(term, query) }) {
		return 1
	}
	if slices.ContainsFunc(append(terms, label), func(term string) bool { return strings.Contains(term, query) }) {
		return 2
	}
	return -1
}

func MatchJumps(jumps []Jump, query string) []Jump {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return nil
	}
	var matches [3][]Jump
	for _, j := range jumps {
		if rank := jumpRank(j, query); rank >= 0 {
			matches[rank] = append(matches[rank], j)
		}
	}
	found := slices.Concat(matches[0], matches[1], matches[2])
	if len(found) > maxJumps {
		found = found[:maxJumps]
	}
	return found
}
