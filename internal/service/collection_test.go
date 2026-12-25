package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitNormalizeCollectionName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "trims", in: "  Autumn capsule ", want: "Autumn capsule"},
		{name: "collapses inner whitespace", in: "Office\t  week\n", want: "Office week"},
		{name: "blank", in: "   ", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.NormalizeCollectionName(tt.in))
		})
	}
}

func TestUnitSlotLabel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		item service.Item
		want string
	}{
		{item: service.Item{Category: "Tops"}, want: "Tops"},
		{item: service.Item{Category: "Bottoms"}, want: "Bottoms"},
		{item: service.Item{Category: "Outerwear", OuterwearType: "Suit"}, want: "Bottoms"},
		{item: service.Item{Category: "Dresses"}, want: "Dresses"},
		{item: service.Item{Category: "Shoes"}, want: "Shoes"},
		{item: service.Item{Category: "Outerwear", OuterwearType: "Coat"}, want: "Layers"},
		{item: service.Item{Category: "Accessories"}, want: "Accessories"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.SlotLabel(tt.item))
		})
	}
}

func TestUnitCollectionServiceGet(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	top := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Tops", ImageURL: "/images/top.png"}
	draft := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Tops", IsDraft: true, ImageURL: "/images/draft.png"}
	shoes := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Shoes", ImageURL: "/images/shoes.png"}
	bag := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Accessories"}
	coat := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Outerwear", OuterwearType: "Coat", ImageURL: "/images/coat.png"}
	jeans := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Bottoms", ImageURL: "/images/jeans.png"}
	old := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Bottoms", Archived: true, ImageURL: "/images/old.png"}
	outfits := make([]service.Outfit, 13)
	for i := range outfits {
		outfits[i] = service.Outfit{ID: uuid.Must(uuid.NewV7())}
	}

	tests := []struct {
		name       string
		current    []service.Item
		outfits    []service.Outfit
		wantGroups []service.SlotGroup
		wantActive int
		wantValid  int
		wantMore   bool
	}{
		{
			name:    "groups and count",
			current: []service.Item{coat, top, draft, bag, shoes, jeans},
			outfits: outfits[:2],
			wantGroups: []service.SlotGroup{
				{Label: "Tops", Items: []service.Item{top, draft}},
				{Label: "Bottoms", Items: []service.Item{jeans}},
				{Label: "Shoes", Items: []service.Item{shoes}},
				{Label: "Layers", Items: []service.Item{coat}},
				{Label: "Accessories", Items: []service.Item{bag}},
			},
			wantActive: 5,
			wantValid:  1,
		},
		{
			name:       "more than twelve outfits",
			current:    []service.Item{top},
			outfits:    outfits,
			wantGroups: []service.SlotGroup{{Label: "Tops", Items: []service.Item{top}}},
			wantActive: 1,
			wantMore:   true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newCollectionEnv(t)
			env.store.EXPECT().GetCollection(mock.Anything, id).Return(service.Collection{ID: id, Name: "Capsule"}, nil)
			env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Collection: &id}).Return(tt.current, nil)
			env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Collection: &id, Archived: true}).Return([]service.Item{old}, nil)
			env.outfits.EXPECT().FilterOutfits(mock.Anything, service.OutfitFilter{Collection: &id, Sort: service.SortNewest}).Return(tt.outfits, nil)

			got, err := env.svc.Get(t.Context(), id)

			require.NoError(t, err)
			assert.Equal(t, "Capsule", got.Name)
			assert.Equal(t, tt.wantGroups, got.Groups)
			assert.Equal(t, []service.Item{old}, got.Archived)
			assert.Equal(t, tt.wantActive, got.Active)
			assert.Equal(t, tt.wantValid, got.Count.Valid)
			assert.Equal(t, tt.wantMore, got.More)
			assert.LessOrEqual(t, len(got.Outfits), service.CollectionOutfitLimit)
		})
	}

	t.Run("not found", func(t *testing.T) {
		t.Parallel()

		env := newCollectionEnv(t)
		env.store.EXPECT().GetCollection(mock.Anything, id).Return(service.Collection{}, service.ErrCollectionNotFound)

		_, err := env.svc.Get(t.Context(), id)

		require.ErrorIs(t, err, service.ErrCollectionNotFound)
	})
}

func TestUnitCollectionServiceListPreview(t *testing.T) {
	t.Parallel()

	item := func(name, category string, wears int) service.Item {
		return service.Item{ID: uuid.Must(uuid.NewV7()), Name: name, Category: category, WearCount: wears}
	}
	tee, shirt := item("Tee", "Tops", 3), item("Shirt", "Tops", 9)
	jeans, chinos := item("Jeans", "Bottoms", 4), item("Chinos", "Bottoms", 1)
	boots := item("Boots", "Shoes", 2)
	coat, dress := item("Coat", "Outerwear", 5), item("Dress", "Dresses", 7)
	suit := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Suit", Category: "Outerwear", OuterwearType: "Suit", WearCount: 8}
	scarf, belt := item("Scarf", "Accessories", 20), item("Belt", "Accessories", 30)

	tests := []struct {
		name  string
		items []service.Item
		want  []service.Item
	}{
		{
			name:  "most-worn per slot, top bottom shoes then layer",
			items: []service.Item{tee, shirt, chinos, jeans, boots, coat, scarf},
			want:  []service.Item{shirt, jeans, boots, coat},
		},
		{
			name:  "dress beats a less-worn layer for the fourth card",
			items: []service.Item{coat, dress, tee},
			want:  []service.Item{tee, dress},
		},
		{
			name:  "suit counts as a bottom",
			items: []service.Item{jeans, suit},
			want:  []service.Item{suit},
		},
		{
			name:  "accessories only shows the most-worn accessory",
			items: []service.Item{scarf, belt},
			want:  []service.Item{belt},
		},
		{
			name:  "empty",
			items: nil,
			want:  []service.Item{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newCollectionEnv(t)
			env.store.EXPECT().ListCollections(mock.Anything, "").Return([]service.Collection{{Name: "Capsule", Items: tt.items}}, nil)

			got, err := env.svc.List(t.Context(), "")

			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Equal(t, tt.want, got[0].Preview)
			assert.Equal(t, tt.items, got[0].Items)
		})
	}
}

func TestUnitCollectionServiceCreate(t *testing.T) {
	t.Parallel()

	userID, outfitID, tripID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	target := 10
	zero, tooMany := 0, 201

	tests := []struct {
		name    string
		in      service.CreateCollectionInput
		setup   func(env collectionEnv)
		want    service.CollectionWrite
		wantErr error
	}{
		{
			name: "item ids, deduped",
			in:   service.CreateCollectionInput{UserID: userID, Name: "  Autumn   capsule ", Season: "autumn", Target: &target, ItemIDs: []uuid.UUID{a, b, a}},
			want: service.CollectionWrite{UserID: userID, Name: "Autumn capsule", Season: "autumn", Target: &target, ItemIDs: []uuid.UUID{a, b}},
		},
		{
			name: "from outfit",
			in:   service.CreateCollectionInput{UserID: userID, Name: "Weekend", FromOutfitID: &outfitID},
			setup: func(env collectionEnv) {
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{Items: []service.Item{{ID: a}, {ID: b}}}, nil)
			},
			want: service.CollectionWrite{UserID: userID, Name: "Weekend", ItemIDs: []uuid.UUID{a, b}},
		},
		{
			name: "from trip",
			in:   service.CreateCollectionInput{UserID: userID, Name: "Rome trip", FromTripID: &tripID},
			setup: func(env collectionEnv) {
				env.store.EXPECT().ListTripItemIDs(mock.Anything, tripID).Return([]uuid.UUID{b}, nil)
			},
			want: service.CollectionWrite{UserID: userID, Name: "Rome trip", ItemIDs: []uuid.UUID{b}},
		},
		{
			name:    "more than one source",
			in:      service.CreateCollectionInput{UserID: userID, Name: "Mixed", ItemIDs: []uuid.UUID{a}, FromOutfitID: &outfitID},
			wantErr: service.ErrInvalidCollection,
		},
		{name: "blank name", in: service.CreateCollectionInput{Name: "  "}, wantErr: service.ErrInvalidCollection},
		{name: "unknown season", in: service.CreateCollectionInput{Name: "x", Season: "monsoon"}, wantErr: service.ErrInvalidCollection},
		{name: "target zero", in: service.CreateCollectionInput{Name: "x", Target: &zero}, wantErr: service.ErrInvalidCollection},
		{name: "target too big", in: service.CreateCollectionInput{Name: "x", Target: &tooMany}, wantErr: service.ErrInvalidCollection},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newCollectionEnv(t)
			if tt.setup != nil {
				tt.setup(env)
			}
			if tt.wantErr == nil {
				env.store.EXPECT().CreateCollection(mock.Anything, tt.want).Return(service.Collection{Name: tt.want.Name}, nil)
			}

			got, err := env.svc.Create(t.Context(), tt.in)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want.Name, got.Name)
		})
	}

	t.Run("name taken", func(t *testing.T) {
		t.Parallel()

		env := newCollectionEnv(t)
		env.store.EXPECT().CreateCollection(mock.Anything, mock.Anything).Return(service.Collection{}, service.ErrCollectionNameTaken)

		_, err := env.svc.Create(t.Context(), service.CreateCollectionInput{Name: "Dup"})

		require.ErrorIs(t, err, service.ErrCollectionNameTaken)
	})
}

func TestUnitCollectionServiceActiveItemIDs(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	top := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Tops"}
	draft := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Shoes", IsDraft: true}
	bag := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Accessories"}

	tests := []struct {
		name    string
		current []service.Item
		want    []uuid.UUID
		wantErr error
	}{
		{name: "drops drafts, keeps accessories", current: []service.Item{top, draft, bag}, want: []uuid.UUID{top.ID, bag.ID}},
		{name: "accessories only", current: []service.Item{bag}, wantErr: service.ErrEmptyCollection},
		{name: "drafts only", current: []service.Item{draft}, wantErr: service.ErrEmptyCollection},
		{name: "empty", wantErr: service.ErrEmptyCollection},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newCollectionEnv(t)
			env.store.EXPECT().GetCollection(mock.Anything, id).Return(service.Collection{ID: id}, nil)
			env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Collection: &id}).Return(tt.current, nil)

			got, err := env.svc.ActiveItemIDs(t.Context(), id)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitCollectionServiceActiveMembers(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	top := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Tops"}
	draft := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Shoes", IsDraft: true}
	bag := service.Item{ID: uuid.Must(uuid.NewV7()), Category: "Accessories"}

	tests := []struct {
		name    string
		getErr  error
		current []service.Item
		want    []service.Item
		wantErr error
	}{
		{name: "drops drafts", current: []service.Item{top, draft, bag}, want: []service.Item{top, bag}},
		{name: "empty", want: nil},
		{name: "unknown collection", getErr: service.ErrCollectionNotFound, wantErr: service.ErrCollectionNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newCollectionEnv(t)
			env.store.EXPECT().GetCollection(mock.Anything, id).Return(service.Collection{ID: id}, tt.getErr)
			if tt.getErr == nil {
				env.items.EXPECT().SearchItems(mock.Anything, service.ItemFilter{Collection: &id}).Return(tt.current, nil)
			}

			got, err := env.svc.ActiveMembers(t.Context(), id)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitCollectionServiceItems(t *testing.T) {
	t.Parallel()

	id, a := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())

	t.Run("add dedupes", func(t *testing.T) {
		t.Parallel()

		env := newCollectionEnv(t)
		env.store.EXPECT().GetCollection(mock.Anything, id).Return(service.Collection{ID: id}, nil)
		env.store.EXPECT().AddCollectionItems(mock.Anything, id, []uuid.UUID{a}).Return(1, nil)

		n, err := env.svc.AddItems(t.Context(), id, []uuid.UUID{a, a, uuid.Nil})

		require.NoError(t, err)
		assert.Equal(t, 1, n)
	})

	t.Run("remove", func(t *testing.T) {
		t.Parallel()

		env := newCollectionEnv(t)
		env.store.EXPECT().GetCollection(mock.Anything, id).Return(service.Collection{ID: id}, nil)
		env.store.EXPECT().RemoveCollectionItem(mock.Anything, id, a).Return(nil)

		require.NoError(t, env.svc.RemoveItem(t.Context(), id, a))
	})

	t.Run("unknown collection", func(t *testing.T) {
		t.Parallel()

		env := newCollectionEnv(t)
		env.store.EXPECT().GetCollection(mock.Anything, id).Return(service.Collection{}, service.ErrCollectionNotFound)

		_, err := env.svc.AddItems(t.Context(), id, []uuid.UUID{a})

		require.ErrorIs(t, err, service.ErrCollectionNotFound)
	})
}

type collectionEnv struct {
	svc     *service.CollectionService
	store   *mocks.MockCollectionStore
	items   *mocks.MockCollectionItemReader
	outfits *mocks.MockCollectionOutfitReader
}

func newCollectionEnv(t *testing.T) collectionEnv {
	t.Helper()

	settings := mocks.NewMockSettingsStore(t)
	settings.EXPECT().GetSettings(mock.Anything).Return(service.Settings{}, nil).Maybe()
	overrides := mocks.NewMockColourOverrideStore(t)
	overrides.EXPECT().ListColourOverrides(mock.Anything).Return(nil, nil).Maybe()
	env := collectionEnv{
		store:   mocks.NewMockCollectionStore(t),
		items:   mocks.NewMockCollectionItemReader(t),
		outfits: mocks.NewMockCollectionOutfitReader(t),
	}
	env.svc = service.NewCollectionService(service.NewCollectionServiceInput{
		Store: env.store, Items: env.items, Outfits: env.outfits,
		Formula: service.NewOutfitFormulaService(settings, overrides),
	})
	return env
}
