package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestIntegrationWearStore_ItemCountsOncePerDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	ref := func(id uuid.UUID) service.EntryRef { return service.EntryRef{Day: day, ID: id} }

	tests := []struct {
		name  string
		steps []sharedWearStep
	}{
		{
			name: "two worn outfits share the jeans",
			steps: []sharedWearStep{
				{do: func(h *sharedWearFixture) { h.add("a", service.OutfitDayWorn) }, want: sharedWears{jeans: 1, shirt: 1}},
				{do: func(h *sharedWearFixture) { h.add("b", service.OutfitDayWorn) }, want: sharedWears{jeans: 1, shirt: 1, jacket: 1}},
				{do: func(h *sharedWearFixture) {
					require.NoError(h.t, h.env.wear.ClearCalendarEntry(h.ctx, ref(h.entries["a"])))
				}, want: sharedWears{jeans: 1, jacket: 1}},
				{do: func(h *sharedWearFixture) {
					require.NoError(h.t, h.env.wear.ClearCalendarEntry(h.ctx, ref(h.entries["b"])))
				}, want: sharedWears{}},
			},
		},
		{
			name: "confirming a plan that shares the jeans",
			steps: []sharedWearStep{
				{do: func(h *sharedWearFixture) { h.add("a", service.OutfitDayWorn) }, want: sharedWears{jeans: 1, shirt: 1}},
				{do: func(h *sharedWearFixture) { h.add("b", service.OutfitDayPlanned) }, want: sharedWears{jeans: 1, shirt: 1}},
				{do: func(h *sharedWearFixture) {
					_, err := h.env.wear.ConfirmCalendarEntry(h.ctx, service.ConfirmCalendarEntryInput{Ref: ref(h.entries["b"])})
					require.NoError(h.t, err)
				}, want: sharedWears{jeans: 1, shirt: 1, jacket: 1}},
				{do: func(h *sharedWearFixture) {
					_, err := h.env.wear.UnlogCalendarEntry(h.ctx, ref(h.entries["b"]))
					require.NoError(h.t, err)
				}, want: sharedWears{jeans: 1, shirt: 1}},
				{do: func(h *sharedWearFixture) {
					_, err := h.env.wear.UnlogCalendarEntry(h.ctx, ref(h.entries["a"]))
					require.NoError(h.t, err)
				}, want: sharedWears{}},
			},
		},
		{
			name: "a manual wear on top of an outfit",
			steps: []sharedWearStep{
				{do: func(h *sharedWearFixture) { h.add("a", service.OutfitDayWorn) }, want: sharedWears{jeans: 1, shirt: 1}},
				{do: func(h *sharedWearFixture) {
					ev, err := h.env.wear.CreateWearEvent(h.ctx, service.CreateWearEventInput{ItemID: h.items[jeans], WornOn: day, Source: service.WearSourceManual})
					require.NoError(h.t, err)
					require.Equal(h.t, 1, ev.WearCount)
					h.entries["manual"] = ev.ID
				}, want: sharedWears{jeans: 1, shirt: 1}},
				{do: func(h *sharedWearFixture) {
					totals, err := h.env.wear.DeleteWearEvent(h.ctx, service.DeleteWearEventInput{ItemID: h.items[jeans], WearID: h.entries["manual"]})
					require.NoError(h.t, err)
					require.Equal(h.t, 1, totals.WearCount)
				}, want: sharedWears{jeans: 1, shirt: 1}},
				{do: func(h *sharedWearFixture) {
					require.NoError(h.t, h.env.wear.ClearCalendarEntry(h.ctx, ref(h.entries["a"])))
				}, want: sharedWears{}},
			},
		},
		{
			name: "swapping the shared jeans out of each outfit",
			steps: []sharedWearStep{
				{do: func(h *sharedWearFixture) { h.add("a", service.OutfitDayWorn) }, want: sharedWears{jeans: 1, shirt: 1}},
				{do: func(h *sharedWearFixture) { h.add("b", service.OutfitDayWorn) }, want: sharedWears{jeans: 1, shirt: 1, jacket: 1}},
				{do: func(h *sharedWearFixture) { h.swap("b", jacket) }, want: sharedWears{jeans: 1, shirt: 1, jacket: 1}},
				{do: func(h *sharedWearFixture) { h.swap("a", shirt) }, want: sharedWears{shirt: 1, jacket: 1}},
				{do: func(h *sharedWearFixture) { h.swap("a", shirt, jeans) }, want: sharedWears{jeans: 1, shirt: 1, jacket: 1}},
			},
		},
		{
			name: "replacing one of two outfits that share the jeans",
			steps: []sharedWearStep{
				{do: func(h *sharedWearFixture) { h.add("a", service.OutfitDayWorn) }, want: sharedWears{jeans: 1, shirt: 1}},
				{do: func(h *sharedWearFixture) { h.add("b", service.OutfitDayWorn) }, want: sharedWears{jeans: 1, shirt: 1, jacket: 1}},
				{do: func(h *sharedWearFixture) {
					_, err := h.env.wear.SetOutfitDay(h.ctx, service.SetOutfitDayParams{Day: day, EntryID: h.entries["a"], OutfitID: h.outfits["c"], Status: service.OutfitDayWorn})
					require.NoError(h.t, err)
				}, want: sharedWears{jeans: 1, jacket: 1}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := newSharedWearFixture(t, day)

			for i, step := range tt.steps {
				step.do(h)
				h.assert(i, step.want)
			}
		})
	}
}

const (
	jeans  = "jeans"
	shirt  = "shirt"
	jacket = "jacket"
)

type sharedWears map[string]int

type sharedWearStep struct {
	do   func(*sharedWearFixture)
	want sharedWears
}

type sharedWearFixture struct {
	t       *testing.T
	ctx     context.Context
	env     wearStoreEnv
	day     time.Time
	items   map[string]uuid.UUID
	outfits map[string]uuid.UUID
	entries map[string]uuid.UUID
}

func newSharedWearFixture(t *testing.T, day time.Time) *sharedWearFixture {
	t.Helper()

	env := setupWearStore(t)
	userID := createUser(t, env.pool)
	ctx := authContext(t.Context(), userID)
	q := db.New(env.pool)
	items := map[string]uuid.UUID{}
	for _, name := range []string{jeans, shirt, jacket} {
		items[name] = createItem(t, ctx, env.items, userID).ID
	}
	return &sharedWearFixture{
		t: t, ctx: ctx, env: env, day: day, items: items,
		outfits: map[string]uuid.UUID{
			"a": createOutfitWith(t, ctx, q, userID, "Office", items[jeans], items[shirt]).ID,
			"b": createOutfitWith(t, ctx, q, userID, "Evening", items[jeans], items[jacket]).ID,
			"c": createOutfitWith(t, ctx, q, userID, "Smart", items[jacket]).ID,
		},
		entries: map[string]uuid.UUID{},
	}
}

func (h *sharedWearFixture) add(outfit string, status service.OutfitDayStatus) {
	h.t.Helper()

	od, err := h.env.wear.SetOutfitDay(h.ctx, service.SetOutfitDayParams{Day: h.day, OutfitID: h.outfits[outfit], Status: status, Append: true})
	require.NoError(h.t, err)
	h.entries[outfit] = od.ID
}

func (h *sharedWearFixture) swap(outfit string, names ...string) {
	h.t.Helper()

	ids := make([]uuid.UUID, len(names))
	for i, n := range names {
		ids[i] = h.items[n]
	}
	_, err := h.env.wear.SetCalendarEntryItems(h.ctx, service.SetCalendarEntryItemsInput{Ref: service.EntryRef{Day: h.day, ID: h.entries[outfit]}, ItemIDs: ids})
	require.NoError(h.t, err)
}

func (h *sharedWearFixture) assert(step int, want sharedWears) {
	h.t.Helper()

	for name, id := range h.items {
		got, err := h.env.items.GetItem(h.ctx, id)
		require.NoError(h.t, err)
		require.Equal(h.t, want[name], got.WearCount, "step %d: wear_count for %s", step, name)
		require.Equal(h.t, want[name], got.Laundry.WearsSinceWash, "step %d: wears_since_wash for %s", step, name)
	}
}
