package pages

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/service/colours"
	"gothreads/internal/transport/http/views/components"
)

type OutfitsView struct {
	Outfits            []service.Outfit
	Counts             service.OutfitFacetCounts
	Pieces             []service.Item
	Filter             service.OutfitFilter
	Collections        []service.Collection
	Tab                string
	Season             string
	Sort               service.OutfitSort
	Today              time.Time
	NeedsWardrobeItems bool
	Collection         *service.Collection
}

const (
	railTagsDesktop = 8
	railTagsPhone   = 6
)

func (v OutfitsView) Filtered() bool {
	f := v.Filter
	return len(f.Tags) > 0 || f.Q != "" || f.Season != "" || f.Swatch != "" || f.Formality != "" ||
		f.NotWornLately || f.NeverWorn || f.HasPhoto || f.Collection != nil || (f.Favourite && v.Tab != "fav")
}

func (v OutfitsView) seasonSegmentLabel() string {
	if v.Season != "" {
		return service.SeasonLabel(v.Season)
	}
	return "In season"
}

func (v OutfitsView) values() url.Values {
	f := v.Filter
	vals := url.Values{}
	switch v.Tab {
	case "all":
		if f.Season == "" && f.Collection == nil {
			vals.Set("tab", "all")
		}
	case "archived":
		vals.Set("archived", "1")
	}
	set := map[string]bool{"fav": f.Favourite, "notworn": f.NotWornLately, "never": f.NeverWorn, "photo": f.HasPhoto}
	for k, on := range set {
		if on {
			vals.Set(k, "1")
		}
	}
	for k, val := range map[string]string{"season": f.Season, "swatch": f.Swatch, "formality": f.Formality, "q": f.Q, "collection": v.collectionParam()} {
		if val != "" {
			vals.Set(k, val)
		}
	}
	for _, tag := range f.Tags {
		vals.Add("tag", tag)
	}
	if v.Sort != "" && v.Sort != defaultOutfitSort(f.Q) {
		vals.Set("sort", string(v.Sort))
	}
	return vals
}

func defaultOutfitSort(q string) service.OutfitSort {
	if q != "" {
		return service.SortBestMatch
	}
	return service.SortLongestWorn
}

func outfitsHref(vals url.Values) string {
	if len(vals) == 0 {
		return "/outfits"
	}
	return fmt.Sprintf("/outfits?%s", vals.Encode())
}

func (v OutfitsView) urlWithout(key, value string) string {
	vals := v.values()
	if value == "" {
		vals.Del(key)
		if key == "season" || key == "collection" {
			vals.Set("tab", "all")
		}
	} else {
		vals[key] = slices.DeleteFunc(slices.Clone(vals[key]), func(s string) bool { return s == value })
	}
	if key == "q" && v.Sort == service.SortBestMatch {
		vals.Del("sort")
	}
	return outfitsHref(vals)
}

func (v OutfitsView) tabURL(tab string) string {
	vals := v.values()
	for _, k := range []string{"tab", "fav", "archived"} {
		vals.Del(k)
	}
	switch tab {
	case "season":
		vals.Del("season")
	case "all":
		vals.Set("tab", "all")
	case "fav":
		vals.Set("fav", "1")
	case "archived":
		vals.Set("archived", "1")
	}
	return outfitsHref(vals)
}

func (v OutfitsView) clearFiltersURL() string {
	vals := url.Values{}
	switch v.Tab {
	case "all":
		vals.Set("tab", "all")
	case "fav":
		vals.Set("fav", "1")
	case "archived":
		vals.Set("archived", "1")
	}
	if v.Sort != "" && v.Sort != service.SortLongestWorn && v.Sort != service.SortBestMatch {
		vals.Set("sort", string(v.Sort))
	}
	return outfitsHref(vals)
}

func outfitsLink() templ.Attributes {
	return templ.Attributes{
		"hx-select": "#outfits-list",
		"hx-target": "#outfits-list",
		"hx-swap":   "outerHTML",
	}
}

func (v OutfitsView) collectionParam() string {
	if v.Filter.Collection == nil {
		return ""
	}
	return v.Filter.Collection.String()
}

func (v OutfitsView) collectionName() string {
	if v.Collection != nil {
		return v.Collection.Name
	}
	for _, c := range v.Collections {
		if v.Filter.Collection != nil && c.ID == *v.Filter.Collection {
			return c.Name
		}
	}
	return "Unknown"
}

func (v OutfitsView) activeFilters() []activeFilter {
	f := v.Filter
	is, attr := components.FilterKindIs, components.FilterKindAttribute
	facets := []struct {
		activeFilter
		on bool
	}{
		{activeFilter{Key: "season", Kind: attr, Prefix: "season", Value: service.SeasonLabel(f.Season)}, f.Season != ""},
		{activeFilter{Key: "fav", Kind: is, Prefix: "is", Value: "Favourites"}, f.Favourite && v.Tab != "fav"},
		{activeFilter{Key: "notworn", Kind: is, Prefix: "is", Value: "Not worn lately"}, f.NotWornLately},
		{activeFilter{Key: "never", Kind: is, Prefix: "is", Value: "Never worn"}, f.NeverWorn},
		{activeFilter{Key: "photo", Kind: is, Prefix: "is", Value: "Has a photo"}, f.HasPhoto},
		{activeFilter{Key: "swatch", Kind: components.FilterKindColour, Prefix: "colour", Value: f.Swatch, Swatch: f.Swatch}, f.Swatch != ""},
		{activeFilter{Key: "formality", Kind: attr, Prefix: "formality", Value: service.FormalityLabel(f.Formality)}, f.Formality != ""},
		{activeFilter{Key: "collection", Kind: components.FilterKindCollection, Prefix: "collection", Value: v.collectionName()}, f.Collection != nil},
	}
	var out []activeFilter
	for _, facet := range facets {
		if facet.on {
			facet.RemoveURL = v.urlWithout(facet.Key, "")
			out = append(out, facet.activeFilter)
		}
	}
	for _, tag := range f.Tags {
		out = append(out, activeFilter{Kind: components.FilterKindTag, Prefix: "tag", Value: "#" + tag, RemoveURL: v.urlWithout("tag", tag)})
	}
	if f.Q != "" {
		out = append(out, activeFilter{Kind: components.FilterKindSearch, Prefix: "search", Value: f.Q, RemoveURL: v.urlWithout("q", "")})
	}
	return out
}

func (v OutfitsView) facetCount() int {
	f := v.Filter
	n := len(f.Tags)
	for _, on := range []bool{f.Season != "", f.Favourite, f.NotWornLately, f.NeverWorn, f.HasPhoto, f.Swatch != "", f.Formality != "", f.Collection != nil} {
		if on {
			n++
		}
	}
	return n
}

func (v OutfitsView) filtersLabel() string {
	if n := v.facetCount(); n > 0 {
		return fmt.Sprintf("Filters · %d", n)
	}
	return "Filters"
}

func (v OutfitsView) seasonOptions() []railOption {
	labels := make([]string, len(service.Seasons))
	for i, s := range service.Seasons {
		labels[i] = service.SeasonLabel(s)
		if s == v.Season {
			labels[i] = fmt.Sprintf("%s · now", labels[i])
		}
	}
	anyRow := railOption{Label: "Any season", Count: len(v.Outfits), Selected: v.Filter.Season == "", NoCount: v.Filter.Season != ""}
	return append([]railOption{anyRow}, railOptions(railOptionsInput{Values: service.Seasons, Labels: labels, Counts: v.Counts.Season, Selected: v.Filter.Season})...)
}

func (v OutfitsView) showOnlyOptions() []railOption {
	f, c := v.Filter, v.Counts
	all := []railOption{
		{Name: "fav", Value: "1", Label: "★ Favourites", Count: c.Favourites, Selected: f.Favourite},
		{Name: "notworn", Value: "1", Label: "Not worn lately", Count: c.NotWornLately, Selected: f.NotWornLately},
		{Name: "never", Value: "1", Label: "Never worn", Count: c.NeverWorn, Selected: f.NeverWorn},
		{Name: "photo", Value: "1", Label: "Has a photo", Count: c.HasPhoto, Selected: f.HasPhoto},
	}
	return slices.DeleteFunc(all, func(o railOption) bool { return o.Count == 0 && !o.Selected })
}

func (v OutfitsView) tagOptions() []railOption {
	counts := map[string]int{}
	for _, t := range v.Counts.Tags {
		counts[t.Tag] = t.N
	}
	out := make([]railOption, 0, len(v.Counts.Tags)+len(v.Filter.Tags))
	for _, tag := range v.Filter.Tags {
		out = append(out, railOption{Name: "tag", Value: tag, Label: "#" + tag, Count: counts[tag], Selected: true})
	}
	for _, t := range v.Counts.Tags {
		if !slices.Contains(v.Filter.Tags, t.Tag) {
			out = append(out, railOption{Name: "tag", Value: t.Tag, Label: "#" + t.Tag, Count: t.N})
		}
	}
	return out
}

func moreTagsLabel(n int) string {
	if n == 1 {
		return "+ 1 more tag"
	}
	return fmt.Sprintf("+ %d more tags", n)
}

func (v OutfitsView) tagPickerSummary() string {
	return fmt.Sprintf("%s · most used first", plural(len(v.tagOptions()), "tag"))
}

func (v OutfitsView) pickedTags(opts []railOption) string {
	picked := []string{}
	for _, o := range opts {
		if o.Selected {
			picked = append(picked, o.Value)
		}
	}
	return jsLiteral(picked)
}

func jsLiteral(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func tagMatchExpr(tag string) string {
	return fmt.Sprintf("%s.includes(q.trim().toLowerCase())", jsLiteral(tag))
}

func (v OutfitsView) swatchOptions() []railOption {
	opts := railOptions(railOptionsInput{Values: withSelected(colours.Swatches, v.Filter.Swatch), Counts: v.Counts.Swatch, Selected: v.Filter.Swatch, Fixed: true})
	if len(opts) == 0 {
		return nil
	}
	return append([]railOption{{Label: "Any", Selected: v.Filter.Swatch == ""}}, opts...)
}

func (v OutfitsView) moreGroups() []railGroup {
	values, labels := make([]string, len(service.Formalities)), make([]string, len(service.Formalities))
	for i, f := range service.Formalities {
		values[i], labels[i] = f.Value, f.Label
	}
	colValues, colLabels := make([]string, len(v.Collections)), make([]string, len(v.Collections))
	colCounts := map[string]int{}
	for i, c := range v.Collections {
		colValues[i], colLabels[i] = c.ID.String(), c.Name
		colCounts[c.ID.String()] = v.Counts.Collection[c.ID]
	}
	groups := []railGroup{
		{Name: "formality", Legend: "Formality", Fill: components.FilterKindAttribute, Options: railOptions(railOptionsInput{Values: values, Labels: labels, Counts: v.Counts.Formality, Selected: v.Filter.Formality, Fixed: true})},
		{Name: "collection", Legend: "Collection", Fill: components.FilterKindCollection, Options: railOptions(railOptionsInput{Values: colValues, Labels: colLabels, Counts: colCounts, Selected: v.collectionParam(), Fixed: true})},
	}
	groups = slices.DeleteFunc(groups, func(g railGroup) bool { return len(g.Options) == 0 })
	for i := range groups {
		groups[i].Open = !groups[i].noneSelected()
	}
	return groups
}

type outfitSortOption struct {
	Value string
	Label string
	Sort  service.OutfitSort
}

func (v OutfitsView) sortOptions() []outfitSortOption {
	options := []outfitSortOption{
		{Value: "longest", Label: "Longest since worn", Sort: service.SortLongestWorn},
		{Value: "worn", Label: "Most worn", Sort: service.SortMostWorn},
		{Value: "newest", Label: "Newest", Sort: service.SortNewest},
	}
	if v.Filter.Q != "" {
		options = append([]outfitSortOption{{Value: "match", Label: "Best match", Sort: service.SortBestMatch}}, options...)
	}
	def := defaultOutfitSort(v.Filter.Q)
	for i := range options {
		if options[i].Sort == def {
			options[i].Value = ""
		}
	}
	return options
}

func (v OutfitsView) pieceOutfits(id uuid.UUID) int {
	n := 0
	for _, o := range v.Outfits {
		if slices.Contains(o.MatchedItemIDs, id) {
			n++
		}
	}
	return n
}

type lookbookThumbs struct {
	Items   []service.Item
	Phone   int
	More    int
	PhoneMore int
}

// Desktop fits five thumbs and phones four; the last slot becomes "+N" when the outfit has more.
func lookbookThumbsFor(items []service.Item) lookbookThumbs {
	desktop, phone := min(len(items), 5), min(len(items), 4)
	if len(items) > 5 {
		desktop = 4
	}
	if len(items) > 4 {
		phone = 3
	}
	return lookbookThumbs{Items: items[:desktop], Phone: phone, More: len(items) - desktop, PhoneMore: len(items) - phone}
}

func lookbookThumbClass(i, phone int, matched bool) string {
	class := "border-border bg-photo-tint block h-7 w-7 shrink-0 overflow-hidden rounded-md border-2 sm:h-10 sm:w-10"
	if matched {
		class += " ring-highlight ring-3"
	}
	if i >= phone {
		class += " max-sm:hidden"
	}
	return class
}

func lookbookTagLine(tags []string) string {
	shown := tags[:min(len(tags), 3)]
	line := outfitTagLine(shown)
	if extra := len(tags) - len(shown); extra > 0 {
		line = fmt.Sprintf("%s +%d", line, extra)
	}
	return line
}

type highlightParts struct {
	Before string
	Match  string
	After  string
}

func highlightQuery(text, q string) (highlightParts, bool) {
	q = strings.TrimSpace(q)
	lower := strings.ToLower(text)
	i := strings.Index(lower, strings.ToLower(q))
	if q == "" || i < 0 || len(lower) != len(text) {
		return highlightParts{Before: text}, false
	}
	return highlightParts{Before: text[:i], Match: text[i : i+len(q)], After: text[i+len(q):]}, true
}

func matchedPiece(o service.Outfit, q string) (highlightParts, bool) {
	for _, item := range o.Items {
		if !slices.Contains(o.MatchedItemIDs, item.ID) {
			continue
		}
		if parts, ok := highlightQuery(item.Name, q); ok {
			return parts, true
		}
		if parts, ok := highlightQuery(fmt.Sprintf("%s %s", item.Brand, item.Name), q); ok {
			return parts, true
		}
	}
	return highlightParts{}, false
}

func outfitLastWornLine(outfit service.Outfit, today time.Time) string {
	if outfit.WornCount == 0 {
		return "Never worn"
	}
	days := int(today.Truncate(24*time.Hour).Sub(outfit.LastWorn.Truncate(24*time.Hour)).Hours() / 24)
	if days <= 0 {
		return "Worn today"
	}
	return fmt.Sprintf("Last worn %dd ago", days)
}

func outfitCardLine(outfit service.Outfit, today time.Time) string {
	if outfit.WornCount == 0 {
		return "Never worn"
	}
	return fmt.Sprintf("%s · %d×", outfitLastWornLine(outfit, today), outfit.WornCount)
}

func outfitCardStale(outfit service.Outfit, today time.Time) bool {
	if outfit.WornCount == 0 {
		return true
	}
	days := int(today.Truncate(24*time.Hour).Sub(outfit.LastWorn.Truncate(24*time.Hour)).Hours() / 24)
	return days >= service.NotWornDays
}

func outfitTagLine(tags []string) string {
	hashed := make([]string, len(tags))
	for i, tag := range tags {
		hashed[i] = "#" + tag
	}
	return strings.Join(hashed, " ")
}

func outfitWearHeadline(outfit service.Outfit, today time.Time) string {
	switch {
	case outfit.WornCount == 0:
		return "Never worn"
	case outfit.LastWorn.Format("2006-01-02") == today.Format("2006-01-02"):
		return "Worn today"
	default:
		return fmt.Sprintf("Last worn %s", outfit.LastWorn.Format("2 Jan"))
	}
}

func itemDueForWash(item service.Item) bool {
	return item.InWash || item.Laundry.Threshold > 0 && item.Laundry.WearsSinceWash >= item.Laundry.Threshold
}

func outfitScoreSticker(outfit service.Outfit) string {
	switch {
	case outfit.ManualRating != nil:
		return fmt.Sprintf("%d/10", *outfit.ManualRating)
	case outfit.AIRatingScore != nil:
		return fmt.Sprintf("AI · %d/10", *outfit.AIRatingScore)
	default:
		return ""
	}
}

func outfitScoreLabel(outfit service.Outfit) string {
	switch {
	case outfit.ManualRating != nil:
		return fmt.Sprintf("Your rating: %d out of 10", *outfit.ManualRating)
	case outfit.AIRatingScore != nil:
		return fmt.Sprintf("AI rating: %d out of 10", *outfit.AIRatingScore)
	default:
		return ""
	}
}
