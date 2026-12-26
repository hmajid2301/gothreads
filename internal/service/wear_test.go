package service_test

import (
	"errors"
	"slices"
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

func TestUnitWearService_LogWear(t *testing.T) {
	t.Parallel()

	input := service.CreateWearEventInput{ItemID: uuid.Must(uuid.NewV7()), WornOn: time.Now(), Source: service.WearSourceManual}
	storeErr := errors.New("boom")

	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "logs wear"},
		{name: "maps store not found to item not found", storeErr: service.ErrNotFound, wantErr: service.ErrItemNotFound},
		{name: "wraps other store errors", storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockWearStore(t)
			want := service.WearEvent{ID: uuid.Must(uuid.NewV7()), ItemID: input.ItemID, Source: input.Source}
			store.EXPECT().CreateWearEvent(mock.Anything, input).Return(want, tt.storeErr)

			got, err := service.NewWearService(store).LogWear(t.Context(), input)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestUnitWearService_NetCost(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }
	repaired := service.Item{ID: itemID, WearCount: 10, Price: gbp(8000), RepairCosts: []service.RepairCost{{Total: *gbp(2500), Repairs: 1}}}
	unpriced := service.Item{ID: itemID, WearCount: 10}

	tests := []struct {
		name     string
		item     service.Item
		itemErr  error
		wantItem bool
		wantNet  *service.Money
	}{
		{name: "attaches the re-read item and its net", item: repaired, wantItem: true, wantNet: gbp(10500)},
		{name: "no price has no net", item: unpriced, wantItem: true},
		{name: "a failed re-read still returns the wear", itemErr: errors.New("boom")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockWearStore(t)
			items := mocks.NewMockWearItems(t)
			logIn := service.CreateWearEventInput{ItemID: itemID, Source: service.WearSourceManual}
			delIn := service.DeleteWearEventInput{ItemID: itemID, WearID: uuid.Must(uuid.NewV7())}
			store.EXPECT().CreateWearEvent(mock.Anything, logIn).Return(service.WearEvent{ItemID: itemID, WearCount: 10}, nil)
			store.EXPECT().DeleteWearEvent(mock.Anything, delIn).Return(service.WearTotals{WearCount: 9}, nil)
			items.EXPECT().GetItem(mock.Anything, itemID).Return(tt.item, tt.itemErr).Times(2)
			svc := service.NewWearService(store).WithItems(items)

			event, err := svc.LogWear(t.Context(), logIn)
			require.NoError(t, err)
			totals, err := svc.DeleteWear(t.Context(), delIn)
			require.NoError(t, err)

			assert.Equal(t, tt.wantItem, event.Item != nil)
			assert.Equal(t, tt.wantItem, totals.Item != nil)
			if tt.wantNet == nil {
				assert.Nil(t, event.Net)
				assert.Nil(t, totals.Net)
				return
			}
			require.NotNil(t, event.Net)
			require.NotNil(t, totals.Net)
			assert.Equal(t, *tt.wantNet, event.Net.Net)
			assert.Equal(t, *tt.wantNet, totals.Net.Net)
		})
	}
}

func TestUnitWearService_ListItemWear(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	storeErr := errors.New("boom")

	tests := []struct {
		name     string
		storeErr error
	}{
		{name: "lists events"},
		{name: "wraps store errors", storeErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockWearStore(t)
			want := []service.WearEvent{{ID: uuid.Must(uuid.NewV7()), ItemID: itemID}}
			store.EXPECT().ListItemWearEvents(mock.Anything, itemID).Return(want, tt.storeErr)

			got, err := service.NewWearService(store).ListItemWear(t.Context(), itemID)

			if tt.storeErr != nil {
				require.ErrorIs(t, err, tt.storeErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestUnitWearService_DeleteWear(t *testing.T) {
	t.Parallel()

	input := service.DeleteWearEventInput{ItemID: uuid.Must(uuid.NewV7()), WearID: uuid.Must(uuid.NewV7())}
	storeErr := errors.New("boom")

	tests := []struct {
		name     string
		storeErr error
		wantErr  error
	}{
		{name: "deletes wear"},
		{name: "maps store not found to wear not found", storeErr: service.ErrNotFound, wantErr: service.ErrWearNotFound},
		{name: "wraps other store errors", storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockWearStore(t)
			want := service.WearTotals{WearCount: 1, Laundry: service.Laundry{WearsSinceWash: 1, Threshold: 5}}
			store.EXPECT().DeleteWearEvent(mock.Anything, input).Return(want, tt.storeErr)

			got, err := service.NewWearService(store).DeleteWear(t.Context(), input)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestUnitWearService_MarkWashed(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	storeErr := errors.New("boom")
	now := time.Date(2026, 12, 24, 23, 30, 0, 0, time.UTC)
	utcDay, aucklandDay := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		zone     string
		wantDay  time.Time
		storeErr error
		wantErr  error
	}{
		{name: "washes on the UTC day without a zone", wantDay: utcDay},
		{name: "washes on today in the user's zone", zone: "Pacific/Auckland", wantDay: aucklandDay},
		{name: "maps store not found to item not found", wantDay: utcDay, storeErr: service.ErrNotFound, wantErr: service.ErrItemNotFound},
		{name: "wraps other store errors", wantDay: utcDay, storeErr: storeErr, wantErr: storeErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockWearStore(t)
			want := service.Laundry{WearsSinceWash: 0, Threshold: 5}
			store.EXPECT().MarkItemWashed(mock.Anything, service.MarkWashedInput{ItemID: itemID, WashedOn: tt.wantDay}).Return(want, tt.storeErr)
			ctx := t.Context()
			if tt.zone != "" {
				ctx = clock.WithLocation(ctx, clock.Resolve(tt.zone))
			}

			got, err := service.NewWearService(store).WithNow(func() time.Time { return now }).MarkWashed(ctx, itemID)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
}

func TestUnitWearService_ItemHistory(t *testing.T) {
	t.Parallel()

	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	id := func() uuid.UUID { return uuid.Must(uuid.NewV7()) }
	group := id()
	otherGroup := id()
	itemID := id()
	jeans := service.Item{ID: id(), Name: "Levi's 501", Category: "Bottoms", ImageURL: "/images/jeans.jpg"}
	sneakers := service.Item{ID: id(), Name: "White Court Sneakers"}
	myCopy := service.Item{ID: id(), Name: "Navy Overshirt", GroupID: &group}
	teeA := service.Item{ID: id(), Name: "White Tee", GroupID: &otherGroup}
	teeB := service.Item{ID: id(), Name: "White Tee (2)", GroupID: &otherGroup}
	belt := service.Item{ID: id(), Name: "Belt"}
	boots := service.Item{ID: id(), Name: "Boots"}
	scarf := service.Item{ID: id(), Name: "Scarf"}
	acquired := day(3, 14)
	price := &service.Money{Minor: 14000, Currency: "GBP"}
	wears := []service.WearEvent{{ID: id(), WornOn: day(12, 18)}, {ID: id(), WornOn: day(12, 1)}, {ID: id(), WornOn: day(11, 3)}}
	washes := []service.WashEvent{{ID: id(), WashedOn: day(12, 13), WearsBefore: 5}}
	repairs := []service.Repair{{ID: id(), DoneBy: "Tailor Joe"}}
	ref := func(item service.Item) service.ItemRef {
		return service.ItemRef{ID: item.ID, Name: item.Name, Category: item.Category, ImageURL: item.ImageURL}
	}
	london := clock.Resolve("Europe/London")

	tests := []struct {
		name       string
		item       service.Item
		coWears    []service.CoWear
		itemErr    error
		washErr    error
		wantErr    error
		wantWith   [][]service.ItemRef
		wantOften  []service.ItemCount
		wantBought service.Purchase
	}{
		{
			name: "groups co-wears per wear day and ranks often worn with",
			item: service.Item{ID: itemID, AcquiredOn: &acquired, Price: price, Retailer: "Selfridges"},
			coWears: []service.CoWear{
				{WornOn: day(12, 18), Item: jeans}, {WornOn: day(12, 18), Item: sneakers},
				{WornOn: day(12, 1), Item: jeans},
			},
			wantWith:   [][]service.ItemRef{{ref(jeans), ref(sneakers)}, {ref(jeans)}, nil},
			wantOften:  []service.ItemCount{{Item: jeans, Wears: 2, LastWorn: day(12, 18)}, {Item: sneakers, Wears: 1, LastWorn: day(12, 18)}},
			wantBought: service.Purchase{On: acquired, Bought: true, Price: price, Retailer: "Selfridges"},
		},
		{
			name: "skips copies of the item and folds copies of another item into one",
			item: service.Item{ID: itemID, GroupID: &group, CreatedAt: time.Date(2026, 6, 30, 23, 30, 0, 0, time.UTC)},
			coWears: []service.CoWear{
				{WornOn: day(12, 18), Item: myCopy}, {WornOn: day(12, 18), Item: teeA}, {WornOn: day(12, 18), Item: teeB},
				{WornOn: day(12, 1), Item: teeB},
			},
			wantWith:   [][]service.ItemRef{{ref(teeA)}, {ref(teeB)}, nil},
			wantOften:  []service.ItemCount{{Item: teeA, Wears: 2, LastWorn: day(12, 18)}},
			wantBought: service.Purchase{On: day(7, 1)},
		},
		{
			name: "keeps the top five, most recent first on ties",
			item: service.Item{ID: itemID, AcquiredOn: &acquired},
			coWears: []service.CoWear{
				{WornOn: day(12, 18), Item: belt}, {WornOn: day(12, 18), Item: jeans},
				{WornOn: day(12, 1), Item: boots}, {WornOn: day(12, 1), Item: jeans},
				{WornOn: day(11, 3), Item: scarf}, {WornOn: day(11, 3), Item: sneakers}, {WornOn: day(11, 3), Item: teeA},
			},
			wantWith: [][]service.ItemRef{{ref(belt), ref(jeans)}, {ref(boots), ref(jeans)}, {ref(scarf), ref(sneakers), ref(teeA)}},
			wantOften: []service.ItemCount{
				{Item: jeans, Wears: 2, LastWorn: day(12, 18)}, {Item: belt, Wears: 1, LastWorn: day(12, 18)},
				{Item: boots, Wears: 1, LastWorn: day(12, 1)}, {Item: scarf, Wears: 1, LastWorn: day(11, 3)},
				{Item: sneakers, Wears: 1, LastWorn: day(11, 3)},
			},
			wantBought: service.Purchase{On: acquired, Bought: true},
		},
		{name: "missing item", itemErr: service.ErrItemNotFound, wantErr: service.ErrItemNotFound},
		{name: "store error", item: service.Item{ID: itemID}, washErr: errors.New("boom"), wantErr: errors.New("boom")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := clock.WithLocation(t.Context(), london)
			store := mocks.NewMockWearStore(t)
			items := mocks.NewMockWearItems(t)
			repairStore := mocks.NewMockWearRepairs(t)
			items.EXPECT().GetItem(mock.Anything, itemID).Return(tt.item, tt.itemErr)
			if tt.itemErr == nil {
				store.EXPECT().ListItemWearEvents(mock.Anything, itemID).Return(slices.Clone(wears), nil)
				store.EXPECT().ListItemCoWears(mock.Anything, itemID).Return(tt.coWears, nil)
				store.EXPECT().ListItemWashEvents(mock.Anything, itemID).Return(washes, tt.washErr)
				if tt.washErr == nil {
					repairStore.EXPECT().ListItemRepairs(mock.Anything, itemID).Return(repairs, nil)
				}
			}

			got, err := service.NewWearService(store).WithItems(items).WithRepairs(repairStore).ItemHistory(ctx, itemID)

			if tt.wantErr != nil {
				require.ErrorContains(t, err, tt.wantErr.Error())
				return
			}
			require.NoError(t, err)
			require.Len(t, got.Wears, len(wears))
			for i, want := range tt.wantWith {
				assert.Equal(t, want, got.Wears[i].WornWith, "wear %d", i)
			}
			assert.Equal(t, tt.wantOften, got.OftenWornWith)
			assert.Equal(t, washes, got.Washes)
			assert.Equal(t, repairs, got.Repairs)
			assert.Equal(t, tt.wantBought, got.Purchase)
		})
	}
}

func TestUnitWearService_ItemHistoryMissingDependency(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		service func(*testing.T, *service.WearService) *service.WearService
	}{
		{name: "no items", service: func(t *testing.T, s *service.WearService) *service.WearService {
			return s.WithRepairs(mocks.NewMockWearRepairs(t))
		}},
		{name: "no repairs", service: func(t *testing.T, s *service.WearService) *service.WearService {
			return s.WithItems(mocks.NewMockWearItems(t))
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc := tt.service(t, service.NewWearService(mocks.NewMockWearStore(t)))

			_, err := svc.ItemHistory(t.Context(), uuid.Must(uuid.NewV7()))

			require.ErrorIs(t, err, service.ErrWearDependencyMissing)
		})
	}
}

func TestUnitMoney_PerWear(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		price service.Money
		wears int
		want  service.Money
	}{
		{name: "unworn costs full price", price: service.Money{Minor: 7999, Currency: "GBP"}, wears: 0, want: service.Money{Minor: 7999, Currency: "GBP"}},
		{name: "even split", price: service.Money{Minor: 10000, Currency: "GBP"}, wears: 4, want: service.Money{Minor: 2500, Currency: "GBP"}},
		{name: "rounds down below half", price: service.Money{Minor: 1000, Currency: "EUR"}, wears: 3, want: service.Money{Minor: 333, Currency: "EUR"}},
		{name: "rounds up past half", price: service.Money{Minor: 200, Currency: "EUR"}, wears: 3, want: service.Money{Minor: 67, Currency: "EUR"}},
		{name: "free item", price: service.Money{Minor: 0, Currency: "USD"}, wears: 5, want: service.Money{Minor: 0, Currency: "USD"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.price.PerWear(tt.wears))
		})
	}
}

func TestUnitMoney_Decimal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		minor int64
		want  string
	}{
		{name: "pounds and pence", minor: 8050, want: "80.50"},
		{name: "pence only", minor: 5, want: "0.05"},
		{name: "negative", minor: -1550, want: "-15.50"},
		{name: "negative pence", minor: -5, want: "-0.05"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.Money{Minor: tt.minor, Currency: "GBP"}.Decimal())
		})
	}
}
