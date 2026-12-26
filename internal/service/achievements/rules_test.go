package achievements_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service/achievements"
)

func TestUnitRegistry(t *testing.T) {
	t.Parallel()

	seen := map[achievements.Kind]bool{}
	for _, r := range achievements.Rules() {
		assert.True(t, r.Kind().Valid(), "kind %q", r.Kind())
		assert.False(t, seen[r.Kind()], "duplicate kind %q", r.Kind())
		seen[r.Kind()] = true
	}
	assert.Equal(t, len(seen), len(achievements.Kinds()))
	assert.True(t, slices.IsSorted(achievements.Kinds()), "rules run in kind order")
}

func TestUnitRules(t *testing.T) {
	t.Parallel()

	boots, tee, chinos, coat := id(1), id(2), id(3), id(4)
	outfit, entry, trip, repair := id(10), id(11), id(12), id(13)
	soldAt := time.Date(2026, 3, 4, 23, 30, 0, 0, time.UTC)
	amount := int64(4500)
	leftOn := day("2026-02-20")

	tests := []struct {
		name string
		kind achievements.Kind
		snap achievements.Snapshot
		want []string
	}{
		{
			name: "first wear per item on its earliest day",
			kind: achievements.KindFirstWear,
			snap: snapshot(items(item(boots, 2), item(tee, 1)), wears(w(boots, "2026-01-02"), w(tee, "2026-01-05"), w(boots, "2026-01-09"))),
			want: []string{fmt.Sprintf("%s 2026-01-02", boots), fmt.Sprintf("%s 2026-01-05", tee)},
		},
		{
			name: "first wear ignores wears of unknown items",
			kind: achievements.KindFirstWear,
			snap: snapshot(items(), wears(w(boots, "2026-01-02"))),
		},
		{
			name: "half century on the fiftieth wear",
			kind: achievements.KindHalfCentury,
			snap: snapshot(items(item(boots, 50), item(tee, 49)), daily(boots, "2026-01-01", 50)),
			want: []string{fmt.Sprintf("%s 2026-02-19", boots)},
		},
		{
			name: "half century counts wears from before history first",
			kind: achievements.KindHalfCentury,
			snap: snapshot(items(item(boots, 60)), daily(boots, "2026-01-01", 30)),
			want: []string{fmt.Sprintf("%s 2026-01-20", boots)},
		},
		{
			name: "centurion reached before history dates to the first logged wear",
			kind: achievements.KindCenturion,
			snap: snapshot(items(item(boots, 120)), daily(boots, "2026-01-01", 3)),
			want: []string{fmt.Sprintf("%s 2026-01-01", boots)},
		},
		{
			name: "centurion with no history earns today",
			kind: achievements.KindCenturion,
			snap: snapshot(items(item(boots, 100)), nil),
			want: []string{fmt.Sprintf("%s 2026-12-26", boots)},
		},
		{
			name: "back from the dead after a 90-day gap",
			kind: achievements.KindBackFromDead,
			snap: snapshot(items(item(coat, 4)), wears(w(coat, "2026-01-01"), w(coat, "2026-04-01"), w(coat, "2026-04-02"), w(coat, "2026-06-30"))),
			want: []string{fmt.Sprintf("%s:2026-04-01 2026-04-01", coat)},
		},
		{
			name: "resoled for done shoe repairs only",
			kind: achievements.KindResoled,
			snap: withRepairs(snapshot(items(item(boots, 1)), nil),
				achievements.Repair{ID: repair, ItemID: boots, Kind: "shoe_repair", DoneOn: day("2026-05-02")},
				achievements.Repair{ID: id(14), ItemID: boots, Kind: "alteration", DoneOn: day("2026-05-03")}),
			want: []string{fmt.Sprintf("%s 2026-05-02", repair)},
		},
		{
			name: "trip done the day after return",
			kind: achievements.KindTripDone,
			snap: withTrips(snapshot(items(), nil),
				achievements.Trip{ID: trip, Destination: "Lisbon", ReturnOn: day("2026-12-25"), Packed: 9, Worn: 6},
				achievements.Trip{ID: id(15), Destination: "Oslo", ReturnOn: day("2026-12-26")}),
			want: []string{fmt.Sprintf("%s 2026-12-26", trip)},
		},
		{
			name: "week logged every seventh day of a run",
			kind: achievements.KindWeekLogged,
			snap: withEntries(snapshot(items(), nil), entryRun("2026-01-01", 15)...),
			want: []string{"2026-01-07 2026-01-07", "2026-01-14 2026-01-14"},
		},
		{
			name: "week logged breaks on a gap and ignores same-day entries",
			kind: achievements.KindWeekLogged,
			snap: withEntries(snapshot(items(), nil), append(append(entryRun("2026-01-01", 6), entryRun("2026-01-06", 1)...), entryRun("2026-01-08", 6)...)...),
		},
		{
			name: "week logged skips a day backfilled before an awarded week",
			kind: achievements.KindWeekLogged,
			snap: withWeeks(withEntries(snapshot(items(), nil), entryRun("2026-01-01", 8)...), "2026-01-08"),
		},
		{
			name: "week logged restarts counting after an awarded week",
			kind: achievements.KindWeekLogged,
			snap: withWeeks(withEntries(snapshot(items(), nil), entryRun("2026-01-01", 15)...), "2026-01-08"),
			want: []string{"2026-01-15 2026-01-15"},
		},
		{
			name: "monochrome day needs three items in one swatch",
			kind: achievements.KindMonochromeDay,
			snap: withEntries(snapshot(items(swatch(boots, "Navy"), swatch(tee, "Navy"), swatch(chinos, "Navy"), swatch(coat, "Stripes")), nil),
				achievements.WornEntry{ID: entry, OutfitID: outfit, WornOn: day("2026-02-02"), ItemIDs: []uuid.UUID{boots, tee, chinos}},
				achievements.WornEntry{ID: id(16), OutfitID: outfit, WornOn: day("2026-02-03"), ItemIDs: []uuid.UUID{boots, tee, coat}}),
			want: []string{fmt.Sprintf("%s 2026-02-02", entry)},
		},
		{
			name: "first outfit photo once",
			kind: achievements.KindFirstOutfitPhoto,
			snap: withEntries(snapshot(items(), nil),
				achievements.WornEntry{ID: id(16), OutfitID: outfit, WornOn: day("2026-02-01")},
				achievements.WornEntry{ID: entry, OutfitID: outfit, WornOn: day("2026-02-02"), PhotoURL: "a.jpg"},
				achievements.WornEntry{ID: id(17), OutfitID: outfit, WornOn: day("2026-02-03"), PhotoURL: "b.jpg"}),
			want: []string{" 2026-02-02"},
		},
		{
			name: "wild pair when two veterans first meet",
			kind: achievements.KindWildPair,
			snap: snapshot(items(item(boots, 21), item(tee, 21), item(chinos, 22)), wears(append(append(
				daily(boots, "2026-01-01", 20), daily(tee, "2026-03-01", 20)...),
				w(chinos, "2026-01-01"), w(boots, "2026-06-01"), w(tee, "2026-06-01"), w(chinos, "2026-06-01"))...)),
			want: []string{fmt.Sprintf("%s:%s 2026-06-01", boots, tee)},
		},
		{
			name: "pennies when cost per wear drops under 100",
			kind: achievements.KindPennies,
			snap: snapshot(items(priced(boots, 250, 3), priced(tee, 250, 2), priced(chinos, 50, 9)), daily(boots, "2026-01-01", 3)),
			want: []string{fmt.Sprintf("%s 2026-01-03", boots)},
		},
		{
			name: "sold on the archive day in the user's zone",
			kind: achievements.KindSold,
			snap: withZone(snapshot(items(
				achievements.Item{ID: coat, ArchivedAt: &soldAt, ArchiveDestination: "sold", ArchiveAmountMinor: &amount, ArchiveCurrency: "GBP"},
				achievements.Item{ID: tee, ArchivedAt: &soldAt, ArchiveDestination: "sold"},
				achievements.Item{ID: boots, ArchivedAt: &soldAt, ArchiveDestination: "donated", ArchiveAmountMinor: &amount},
			), nil), "Asia/Tokyo"),
			want: []string{fmt.Sprintf("%s 2026-03-05", coat)},
		},
		{
			name: "sold on the left date when set",
			kind: achievements.KindSold,
			snap: withZone(snapshot(items(
				achievements.Item{ID: coat, ArchivedAt: &soldAt, LeftOn: &leftOn, ArchiveDestination: "sold", ArchiveAmountMinor: &amount},
			), nil), "Asia/Tokyo"),
			want: []string{fmt.Sprintf("%s 2026-02-20", coat)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			awards, err := rule(t, tt.kind).Evaluate(t.Context(), tt.snap)

			require.NoError(t, err)
			got := make([]string, len(awards))
			for i, a := range awards {
				assert.Equal(t, tt.kind, a.Kind)
				got[i] = fmt.Sprintf("%s %s", a.RefKey, a.EarnedOn.Format(time.DateOnly))
			}
			slices.Sort(got)
			slices.Sort(tt.want)
			assert.Equal(t, strings.Join(tt.want, "\n"), strings.Join(got, "\n"))
		})
	}
}

func TestUnitRuleProgress(t *testing.T) {
	t.Parallel()

	boots, tee := id(1), id(2)

	tests := []struct {
		name string
		kind achievements.Kind
		snap achievements.Snapshot
		want []achievements.Progress
	}{
		{
			name: "centurion names the leading item",
			kind: achievements.KindCenturion,
			snap: snapshot(items(named(boots, "Boots", 64), named(tee, "Tee", 12), named(id(3), "Done", 100)), nil),
			want: []achievements.Progress{{Kind: achievements.KindCenturion, ItemID: boots, Label: "Boots", Current: 64, Target: 100}},
		},
		{
			name: "week logged counts the live run",
			kind: achievements.KindWeekLogged,
			snap: withEntries(snapshot(items(), nil), entryRun("2026-12-16", 10)...),
			want: []achievements.Progress{{Kind: achievements.KindWeekLogged, Label: "Days logged in a row", Current: 3, Target: 7}},
		},
		{
			name: "week logged counts from the end of an awarded week",
			kind: achievements.KindWeekLogged,
			snap: withWeeks(withEntries(snapshot(items(), nil), entryRun("2026-12-16", 10)...), "2026-12-17"),
			want: []achievements.Progress{{Kind: achievements.KindWeekLogged, Label: "Days logged in a row", Current: 1, Target: 7}},
		},
		{
			name: "week logged has no progress once the run lapses",
			kind: achievements.KindWeekLogged,
			snap: withEntries(snapshot(items(), nil), entryRun("2026-12-10", 3)...),
		},
		{
			name: "pennies names the item fewest wears away",
			kind: achievements.KindPennies,
			snap: snapshot(items(achievements.Item{ID: boots, Name: "Boots", PriceMinor: 2000, WearCount: 15}, achievements.Item{ID: tee, Name: "Tee", PriceMinor: 900, WearCount: 1}), nil),
			want: []achievements.Progress{{Kind: achievements.KindPennies, ItemID: boots, Label: "Boots", Current: 15, Target: 21}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := rule(t, tt.kind).Progress(t.Context(), tt.snap)

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitRemapRefKey(t *testing.T) {
	t.Parallel()

	a, b, newA, newB := id(1), id(2), id(9), id(3)
	ids := map[uuid.UUID]uuid.UUID{a: newA, b: newB}

	tests := []struct {
		name string
		kind achievements.Kind
		key  string
		want string
	}{
		{name: "item key", kind: achievements.KindFirstWear, key: a.String(), want: newA.String()},
		{name: "item and date", kind: achievements.KindBackFromDead, key: fmt.Sprintf("%s:2026-01-01", a), want: fmt.Sprintf("%s:2026-01-01", newA)},
		{name: "pair re-sorted", kind: achievements.KindWildPair, key: fmt.Sprintf("%s:%s", a, b), want: fmt.Sprintf("%s:%s", newB, newA)},
		{name: "date key untouched", kind: achievements.KindWeekLogged, key: "2026-01-07", want: "2026-01-07"},
		{name: "unknown kind falls back to segments", kind: "future_kind", key: a.String(), want: newA.String()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, achievements.RemapRefKey(achievements.RemapRefKeyInput{Kind: tt.kind, Key: tt.key, IDs: ids}))
		})
	}
}

var today = day("2026-12-26")

func rule(t *testing.T, kind achievements.Kind) achievements.Rule {
	t.Helper()
	for _, r := range achievements.Rules() {
		if r.Kind() == kind {
			return r
		}
	}
	t.Fatalf("no rule for %s", kind)
	return nil
}

func id(n int) uuid.UUID {
	return uuid.FromStringOrNil(fmt.Sprintf("00000000-0000-0000-0000-%012d", n))
}

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func snapshot(items map[uuid.UUID]achievements.Item, wears []achievements.Wear) achievements.Snapshot {
	return achievements.Snapshot{Today: today, Items: items, Wears: wears}
}

func withRepairs(s achievements.Snapshot, r ...achievements.Repair) achievements.Snapshot {
	s.Repairs = r
	return s
}

func withTrips(s achievements.Snapshot, trips ...achievements.Trip) achievements.Snapshot {
	s.Trips = trips
	return s
}

func withEntries(s achievements.Snapshot, e ...achievements.WornEntry) achievements.Snapshot {
	s.Entries = e
	return s
}

func withWeeks(s achievements.Snapshot, earned ...string) achievements.Snapshot {
	for _, e := range earned {
		s.WeeksLogged = append(s.WeeksLogged, day(e))
	}
	return s
}

func withZone(s achievements.Snapshot, name string) achievements.Snapshot {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	s.Zone = loc
	return s
}

func items(list ...achievements.Item) map[uuid.UUID]achievements.Item {
	out := make(map[uuid.UUID]achievements.Item, len(list))
	for _, it := range list {
		out[it.ID] = it
	}
	return out
}

func item(id uuid.UUID, wears int) achievements.Item {
	return achievements.Item{ID: id, Name: id.String(), WearCount: wears}
}

func named(id uuid.UUID, name string, wears int) achievements.Item {
	return achievements.Item{ID: id, Name: name, WearCount: wears}
}

func swatch(id uuid.UUID, s string) achievements.Item {
	return achievements.Item{ID: id, ColorSwatch: s}
}

func priced(id uuid.UUID, price int64, wears int) achievements.Item {
	return achievements.Item{ID: id, PriceMinor: price, WearCount: wears}
}

func w(itemID uuid.UUID, on string) achievements.Wear {
	return achievements.Wear{ItemID: itemID, WornOn: day(on)}
}

// wears sorts like the snapshot query does.
func wears(list ...achievements.Wear) []achievements.Wear {
	slices.SortStableFunc(list, func(a, b achievements.Wear) int { return a.WornOn.Compare(b.WornOn) })
	return list
}

func daily(itemID uuid.UUID, from string, n int) []achievements.Wear {
	out := make([]achievements.Wear, n)
	for i := range out {
		out[i] = achievements.Wear{ItemID: itemID, WornOn: day(from).AddDate(0, 0, i)}
	}
	return out
}

func entryRun(from string, n int) []achievements.WornEntry {
	out := make([]achievements.WornEntry, n)
	for i := range out {
		out[i] = achievements.WornEntry{ID: id(100 + i), OutfitID: id(10), WornOn: day(from).AddDate(0, 0, i)}
	}
	return out
}
