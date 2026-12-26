package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitBuildCleanoutDeck(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	monthsAgo := func(n int) time.Time { return today.AddDate(0, -n, 0) }
	acquired := monthsAgo(24)
	tee := cleanoutItem("Grey Tee", "Tops", monthsAgo(12), 24)
	oxford := cleanoutItem("Oxford Shirt", "Tops", monthsAgo(12), 6)
	loafers := cleanoutItem("Loafers", "Shoes", monthsAgo(2), 2)
	blazer := cleanoutItem("Navy Blazer", "Outerwear", monthsAgo(12), 0)
	boots := cleanoutItem("Chelsea Boots", "Shoes", monthsAgo(3), 0)
	chinos := cleanoutItem("Stone Chinos", "Bottoms", monthsAgo(1), 6)
	chinos.AcquiredOn = &acquired
	fresh := cleanoutItem("New Scarf", "Accessories", today.AddDate(0, 0, -3), 0)
	draft := cleanoutItem("Draft Jacket", "Outerwear", monthsAgo(12), 0)
	draft.IsDraft = true
	items := []service.Item{tee, oxford, loafers, blazer, boots, chinos, fresh, draft}
	lastWorn := map[uuid.UUID]time.Time{
		tee.ID:     today.AddDate(0, 0, -2),
		oxford.ID:  monthsAgo(7),
		loafers.ID: monthsAgo(1),
		chinos.ID:  monthsAgo(8),
	}

	tests := []struct {
		name      string
		scope     service.CleanoutScope
		decisions []service.CleanoutDecision
		want      []string
		wantTotal int
		wantTally map[string]int
	}{
		{
			name:      "all orders by wears per month owned, unworn and longest owned first, recent buys last",
			want:      []string{"Navy Blazer", "Chelsea Boots", "Stone Chinos", "Oxford Shirt", "Loafers", "Grey Tee", "New Scarf"},
			wantTotal: 7,
			wantTally: map[string]int{},
		},
		{
			name:      "category scope",
			scope:     service.CleanoutScope{Category: "Shoes"},
			want:      []string{"Chelsea Boots", "Loafers"},
			wantTotal: 2,
			wantTally: map[string]int{},
		},
		{
			name:      "not worn in 6 months skips recent wears and recent buys",
			scope:     service.CleanoutScope{NotWornMonths: 6},
			want:      []string{"Navy Blazer", "Stone Chinos", "Oxford Shirt"},
			wantTotal: 3,
			wantTally: map[string]int{},
		},
		{
			name:  "decided items leave the deck and count in the tally",
			scope: service.CleanoutScope{Category: "Tops"},
			decisions: []service.CleanoutDecision{
				{ItemID: oxford.ID, Decision: service.CleanoutDonate},
				{ItemID: blazer.ID, Decision: service.CleanoutKeep},
			},
			want:      []string{"Grey Tee"},
			wantTotal: 2,
			wantTally: map[string]int{service.CleanoutDonate: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			deck := service.BuildCleanoutDeck(service.BuildCleanoutDeckInput{
				Session:  service.CleanoutSession{Scope: tt.scope, Decisions: tt.decisions},
				Items:    items,
				LastWorn: lastWorn,
				Today:    today,
			})

			assert.Equal(t, tt.want, cardNames(deck.Cards))
			assert.Equal(t, tt.wantTotal, deck.Total)
			assert.Equal(t, tt.wantTally, deck.Tally)
			assert.Equal(t, tt.wantTotal-len(tt.want), deck.Decided())
		})
	}
}

func TestUnitBuildCleanoutDeckCardFacts(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	priced := cleanoutItem("Oxford Shirt", "Tops", today.AddDate(-1, 0, 0), 4)
	priced.Price = &service.Money{Minor: 6000, Currency: "GBP"}
	unworn := cleanoutItem("Navy Blazer", "Outerwear", today.AddDate(-1, 0, 0), 0)
	unworn.Price = &service.Money{Minor: 18000, Currency: "GBP"}
	worn := today.AddDate(0, 0, -10)

	deck := service.BuildCleanoutDeck(service.BuildCleanoutDeckInput{
		Items:    []service.Item{priced, unworn},
		LastWorn: map[uuid.UUID]time.Time{priced.ID: worn},
		Today:    today,
	})

	require.Len(t, deck.Cards, 2)
	assert.Equal(t, unworn.ID, deck.Cards[0].Item.ID)
	assert.Nil(t, deck.Cards[0].CostPerWear)
	assert.True(t, deck.Cards[0].LastWorn.IsZero())
	assert.Equal(t, &service.Money{Minor: 1500, Currency: "GBP"}, deck.Cards[1].CostPerWear)
	assert.Equal(t, worn, deck.Cards[1].LastWorn)
	current, ok := deck.Current()
	require.True(t, ok)
	assert.Equal(t, unworn.ID, current.Item.ID)
	_, ok = service.CleanoutDeck{}.Current()
	assert.False(t, ok)
}

func TestUnitCleanoutService(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	shirt := cleanoutItem("Oxford Shirt", "Tops", now.AddDate(-1, 0, 0), 2)
	tee := cleanoutItem("Grey Tee", "Tops", now.AddDate(-1, 0, 0), 20)
	sessionID := uuid.Must(uuid.NewV7())
	open := service.CleanoutSession{ID: sessionID}
	decided := service.CleanoutSession{ID: sessionID, Decisions: []service.CleanoutDecision{{ItemID: shirt.ID, Decision: service.CleanoutSell}}}

	t.Run("start creates a session and deals the deck", func(t *testing.T) {
		t.Parallel()

		svc, d := newCleanoutService(t)
		d.store.EXPECT().CreateCleanoutSession(mock.Anything, service.CleanoutScope{Category: "Tops"}).Return(open, nil)
		d.expectWardrobe(shirt, tee)

		deck, err := svc.Start(clock.WithNow(t.Context(), now), service.CleanoutScope{Category: "Tops"})

		require.NoError(t, err)
		assert.Equal(t, []string{"Oxford Shirt", "Grey Tee"}, cardNames(deck.Cards))
	})

	t.Run("start rejects an unknown not-worn window", func(t *testing.T) {
		t.Parallel()

		svc, _ := newCleanoutService(t)

		_, err := svc.Start(t.Context(), service.CleanoutScope{NotWornMonths: 3})

		require.ErrorIs(t, err, service.ErrInvalidCleanoutScope)
	})

	t.Run("decide saves and deals the next card", func(t *testing.T) {
		t.Parallel()

		svc, d := newCleanoutService(t)
		in := service.CleanoutDecisionInput{SessionID: sessionID, ItemID: shirt.ID, Decision: service.CleanoutSell}
		d.store.EXPECT().UpsertCleanoutDecision(mock.Anything, in).Return(nil)
		d.store.EXPECT().OpenCleanoutSession(mock.Anything).Return(decided, nil)
		d.expectWardrobe(shirt, tee)

		deck, err := svc.Decide(clock.WithNow(t.Context(), now), in)

		require.NoError(t, err)
		assert.Equal(t, []string{"Grey Tee"}, cardNames(deck.Cards))
		assert.Equal(t, map[string]int{service.CleanoutSell: 1}, deck.Tally)
	})

	t.Run("decide rejects an unknown decision", func(t *testing.T) {
		t.Parallel()

		svc, _ := newCleanoutService(t)

		_, err := svc.Decide(t.Context(), service.CleanoutDecisionInput{SessionID: sessionID, ItemID: shirt.ID, Decision: "bin"})

		require.ErrorIs(t, err, service.ErrInvalidCleanoutDecision)
	})

	t.Run("undo puts the undone item on top", func(t *testing.T) {
		t.Parallel()

		svc, d := newCleanoutService(t)
		d.store.EXPECT().UndoCleanoutDecision(mock.Anything, sessionID).Return(tee.ID, nil)
		d.store.EXPECT().OpenCleanoutSession(mock.Anything).Return(open, nil)
		d.expectWardrobe(shirt, tee)

		deck, err := svc.Undo(clock.WithNow(t.Context(), now), sessionID)

		require.NoError(t, err)
		assert.Equal(t, []string{"Grey Tee", "Oxford Shirt"}, cardNames(deck.Cards))
	})

	t.Run("open passes not found through", func(t *testing.T) {
		t.Parallel()

		svc, d := newCleanoutService(t)
		d.store.EXPECT().OpenCleanoutSession(mock.Anything).Return(service.CleanoutSession{}, service.ErrNotFound)

		_, err := svc.Open(t.Context())

		require.ErrorIs(t, err, service.ErrNotFound)
	})
}

func TestUnitCleanoutServiceScopes(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 26, 15, 0, 0, 0, time.UTC)
	old := now.AddDate(-1, 0, 0)
	shirt := cleanoutItem("Oxford Shirt", "Tops", old, 2)
	tee := cleanoutItem("Grey Tee", "Tops", old, 20)
	boots := cleanoutItem("Chelsea Boots", "Shoes", old, 1)
	draft := cleanoutItem("Draft Coat", "Outerwear", old, 0)
	draft.IsDraft = true
	svc, d := newCleanoutService(t)
	d.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{boots, shirt, tee, draft}, nil)
	d.wears.EXPECT().ListLastWornDates(mock.Anything).Return(map[uuid.UUID]time.Time{tee.ID: now.AddDate(0, 0, -1)}, nil)

	scopes, err := svc.Scopes(clock.WithNow(t.Context(), now))

	require.NoError(t, err)
	assert.Equal(t, []service.CleanoutScopeOption{
		{Scope: service.CleanoutScope{}, Label: "All", Count: 3},
		{Scope: service.CleanoutScope{NotWornMonths: 6}, Label: "Not worn in 6 months", Count: 2},
		{Scope: service.CleanoutScope{Category: "Tops"}, Label: "Tops", Count: 2},
		{Scope: service.CleanoutScope{Category: "Shoes"}, Label: "Shoes", Count: 1},
	}, scopes)
}

type cleanoutDeps struct {
	store *mocks.MockCleanoutStore
	items *mocks.MockCleanoutItems
	wears *mocks.MockCleanoutWears
}

func newCleanoutService(t *testing.T) (*service.CleanoutService, cleanoutDeps) {
	t.Helper()

	d := cleanoutDeps{
		store: mocks.NewMockCleanoutStore(t),
		items: mocks.NewMockCleanoutItems(t),
		wears: mocks.NewMockCleanoutWears(t),
	}
	return service.NewCleanoutService(service.NewCleanoutServiceInput{Store: d.store, Items: d.items, Wears: d.wears}), d
}

func (d cleanoutDeps) expectWardrobe(items ...service.Item) {
	d.items.EXPECT().ListItems(mock.Anything).Return(items, nil)
	d.wears.EXPECT().ListLastWornDates(mock.Anything).Return(map[uuid.UUID]time.Time{}, nil)
}

func cleanoutItem(name, category string, createdAt time.Time, wears int) service.Item {
	return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: category, CreatedAt: createdAt, WearCount: wears}
}

func cardNames(cards []service.CleanoutCard) []string {
	names := make([]string, len(cards))
	for i, c := range cards {
		names[i] = c.Item.Name
	}
	return names
}
