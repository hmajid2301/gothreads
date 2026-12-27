package service

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	insightsMaterialsShown = 5
	remainderEpsilon       = 1e-9
)

type OutfitRepeat struct {
	SavedDays int
	NewDays   int
}

func (r OutfitRepeat) SavedPct() int {
	total := r.SavedDays + r.NewDays
	if total == 0 {
		return 0
	}
	return r.SavedDays * percent / total
}

type InOut struct {
	Added int
	Left  int
	Spend []Money
}

func (io InOut) Net() int {
	return io.Added - io.Left
}

type BrandCount struct {
	Brand  string
	Wears  int
	Pieces int
}

type Brands struct {
	ByWears  []BrandCount
	ByPieces []BrandCount
}

type MaterialShare struct {
	Name    string
	Percent int
}

func weekdayIndex(wd time.Weekday) int {
	return (int(wd) + daysPerWeek - 1) % daysPerWeek
}

func weekdays(days map[time.Time]bool) [daysPerWeek]int {
	var out [daysPerWeek]int
	for d := range days {
		out[weekdayIndex(d.Weekday())]++
	}
	return out
}

func busiestWeekday(counts [daysPerWeek]int) (time.Weekday, bool) {
	top := slices.Max(counts[:])
	best := slices.Index(counts[:], top)
	if top == 0 || slices.Index(counts[best+1:], top) >= 0 {
		return time.Sunday, false
	}
	return time.Weekday((best + 1) % daysPerWeek), true
}

func outfitRepeat(outfitWears []OutfitWear, dressed int) OutfitRepeat {
	saved := map[time.Time]bool{}
	for _, w := range outfitWears {
		saved[w.WornOn] = true
	}
	return OutfitRepeat{SavedDays: len(saved), NewDays: max(dressed-len(saved), 0)}
}

type window struct {
	Since time.Time
	Today time.Time
}

func (w window) contains(day time.Time) bool {
	return !day.Before(w.Since) && !day.After(w.Today)
}

type inOutInput struct {
	Items    []Item
	Archived []Item
	Window   window
	Location *time.Location
}

func inOut(in inOutInput) InOut {
	var out InOut
	seen := map[uuid.UUID]bool{}
	spend := map[string]int64{}
	for _, item := range slices.Concat(in.Items, in.Archived) {
		if seen[item.ID] || item.IsDraft {
			continue
		}
		seen[item.ID] = true
		if item.Archive.LeftOn != nil && !dateOnly(*item.Archive.LeftOn).Before(in.Window.Since) {
			out.Left++
		}
		if !in.Window.contains(ownedSince(item, in.Location)) {
			continue
		}
		out.Added++
		if item.Price != nil {
			spend[item.Price.Currency] += item.Price.Minor
		}
	}
	for currency, minor := range spend {
		out.Spend = append(out.Spend, Money{Minor: minor, Currency: currency})
	}
	slices.SortFunc(out.Spend, func(a, b Money) int {
		return cmp.Or(cmp.Compare(b.Minor, a.Minor), cmp.Compare(a.Currency, b.Currency))
	})
	return out
}

type brandsInput struct {
	Items []Item
	Wears []ItemWear
	ByID  map[uuid.UUID]Item
}

type brandTally struct {
	BrandCount
	spellings map[string]int
}

var brandApostrophes = strings.NewReplacer("\u2019", "'", "\u2018", "'", "`", "'")

func brandKey(brand string) string {
	return strings.ToLower(brandApostrophes.Replace(strings.Join(strings.Fields(brand), " ")))
}

func brands(in brandsInput) Brands {
	counts := map[string]*brandTally{}
	get := func(brand string) *brandTally {
		brand = strings.Join(strings.Fields(brand), " ")
		if brand == "" {
			return nil
		}
		key := brandKey(brand)
		c, ok := counts[key]
		if !ok {
			c = &brandTally{spellings: map[string]int{}}
			counts[key] = c
		}
		c.spellings[brand]++
		return c
	}
	for _, item := range in.Items {
		if c := get(item.Brand); c != nil {
			c.Pieces++
		}
	}
	for _, w := range in.Wears {
		if c := get(in.ByID[w.ItemID].Brand); c != nil {
			c.Wears++
		}
	}

	var out Brands
	for _, t := range counts {
		c := t.BrandCount
		for spelling, n := range t.spellings {
			if c.Brand == "" || n > t.spellings[c.Brand] || (n == t.spellings[c.Brand] && spelling < c.Brand) {
				c.Brand = spelling
			}
		}
		if c.Wears > 0 {
			out.ByWears = append(out.ByWears, c)
		}
		if c.Pieces > 0 {
			out.ByPieces = append(out.ByPieces, c)
		}
	}
	slices.SortFunc(out.ByWears, func(a, b BrandCount) int {
		return cmp.Or(cmp.Compare(b.Wears, a.Wears), cmp.Compare(a.Brand, b.Brand))
	})
	slices.SortFunc(out.ByPieces, func(a, b BrandCount) int {
		return cmp.Or(cmp.Compare(b.Pieces, a.Pieces), cmp.Compare(a.Brand, b.Brand))
	})
	out.ByWears = out.ByWears[:min(len(out.ByWears), insightsTopN)]
	out.ByPieces = out.ByPieces[:min(len(out.ByPieces), insightsTopN)]
	return out
}

func materialMix(wears []ItemWear, byID map[uuid.UUID]Item) []MaterialShare {
	weights := map[string]float64{}
	total := 0.0
	for _, w := range wears {
		for name, share := range materialShares(byID[w.ItemID].Materials) {
			weights[name] += share
			total += share
		}
	}
	if total == 0 {
		return nil
	}

	type weighted struct {
		name   string
		weight float64
	}
	ranked := make([]weighted, 0, len(weights))
	for name, weight := range weights {
		ranked = append(ranked, weighted{name: name, weight: weight})
	}
	slices.SortFunc(ranked, func(a, b weighted) int {
		return cmp.Or(cmp.Compare(b.weight, a.weight), cmp.Compare(a.name, b.name))
	})

	shown := make([]weighted, 0, insightsMaterialsShown+1)
	other := weighted{name: "Other"}
	for i, r := range ranked {
		if i < insightsMaterialsShown {
			shown = append(shown, r)
			continue
		}
		other.weight += r.weight
	}
	if other.weight > 0 {
		shown = append(shown, other)
	}

	weightsShown := make([]float64, len(shown))
	for i, r := range shown {
		weightsShown[i] = r.weight
	}
	out := make([]MaterialShare, 0, len(shown))
	for i, p := range largestRemainder(weightsShown, total) {
		if p > 0 {
			out = append(out, MaterialShare{Name: shown[i].name, Percent: p})
		}
	}
	return out
}

func largestRemainder(weights []float64, total float64) []int {
	out := make([]int, len(weights))
	rest := make([]float64, len(weights))
	left := percent
	for i, w := range weights {
		exact := w * percent / total
		out[i] = int(math.Floor(exact))
		rest[i] = exact - float64(out[i])
		left -= out[i]
	}
	order := make([]int, len(weights))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if math.Abs(rest[a]-rest[b]) < remainderEpsilon {
			return 0
		}
		return cmp.Compare(rest[b], rest[a])
	})
	for _, i := range order[:min(max(left, 0), len(order))] {
		out[i]++
	}
	return out
}

// Lining-style parts only count when no entry names the main fabric.
func materialShares(materials []Material) map[string]float64 {
	main := slices.DeleteFunc(slices.Clone(materials), func(m Material) bool { return m.Part != "" || strings.TrimSpace(m.Name) == "" })
	if len(main) == 0 {
		main = slices.DeleteFunc(slices.Clone(materials), func(m Material) bool { return strings.TrimSpace(m.Name) == "" })
	}
	if len(main) == 0 {
		return nil
	}
	sum := 0
	for _, m := range main {
		if m.Percent == nil || *m.Percent <= 0 {
			sum = 0
			break
		}
		sum += *m.Percent
	}
	out := make(map[string]float64, len(main))
	for _, m := range main {
		name := titleCase(strings.ToLower(strings.TrimSpace(m.Name)))
		if sum > 0 {
			out[name] += float64(*m.Percent) / float64(sum)
			continue
		}
		out[name] += 1 / float64(len(main))
	}
	return out
}
