package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitOutfitFormality(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		items []service.Item
		want  string
	}{
		{name: "no items", want: ""},
		{name: "no formality set", items: []service.Item{{Name: "Tee"}}, want: ""},
		{
			name:  "most formal piece wins",
			items: []service.Item{{Formality: "casual"}, {Formality: "smart"}, {}, {Formality: "smart_casual"}},
			want:  "smart",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.OutfitFormality(tt.items))
		})
	}
}

func TestUnitFilterOutfitsTagsAndQuery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		filter      service.OutfitFilter
		wantParams  db.ListOutfitsParams
		wantNames   []string
		wantMatched map[string]int
	}{
		{
			name:       "tags go to the store",
			filter:     service.OutfitFilter{Tags: []string{"work", "date"}},
			wantParams: db.ListOutfitsParams{Saved: new(true), Tags: []string{"work", "date"}},
			wantNames:  []string{"Weekend", "Navy night", "Office"},
		},
		{
			name:       "the worn shelf asks the store for unsaved outfits",
			filter:     service.OutfitFilter{Saved: service.OutfitsUnsaved},
			wantParams: db.ListOutfitsParams{Saved: new(false)},
			wantNames:  []string{"Weekend", "Navy night", "Office"},
		},
		{
			name:       "insights ask for saved and unsaved outfits",
			filter:     service.OutfitFilter{Saved: service.OutfitsSavedAndUnsaved},
			wantParams: db.ListOutfitsParams{},
			wantNames:  []string{"Weekend", "Navy night", "Office"},
		},
		{
			name:        "q matches outfit name, item name or brand and records matched items",
			filter:      service.OutfitFilter{Q: " NAVY "},
			wantParams:  db.ListOutfitsParams{Saved: new(true)},
			wantNames:   []string{"Weekend", "Navy night", "Office"},
			wantMatched: map[string]int{"Weekend": 1, "Office": 2, "Navy night": 0},
		},
		{
			name:       "best match puts outfit-name hits first, then most matching pieces",
			filter:     service.OutfitFilter{Q: "navy", Sort: service.SortBestMatch},
			wantParams: db.ListOutfitsParams{Saved: new(true)},
			wantNames:  []string{"Navy night", "Office", "Weekend"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			f := newFacetFixture()
			store.EXPECT().ListOutfits(mock.Anything, tt.wantParams).Return(f.rows, nil)
			f.expectHydrate(store)

			got, err := svc.FilterOutfits(t.Context(), tt.filter)
			require.NoError(t, err)

			assert.Equal(t, tt.wantNames, outfitNames(got))
			for _, o := range got {
				if want, ok := tt.wantMatched[o.Name]; ok {
					assert.Len(t, o.MatchedItemIDs, want, o.Name)
				}
			}
		})
	}
}

func TestUnitBrowseOutfits(t *testing.T) {
	t.Parallel()

	t.Run("counts each group against the other active filters", func(t *testing.T) {
		t.Parallel()

		svc, store, items, _, _ := newTestOutfitService(t)
		svc.WithClock(func() time.Time { return facetToday })
		f := newFacetFixture()
		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return(f.rows, nil)
		f.expectHydrate(store)
		store.EXPECT().ListOutfitCollections(mock.Anything).Return([]db.ListOutfitCollectionsRow{
			{OutfitID: f.office.ID, CollectionID: f.capsule},
			{OutfitID: f.weekend.ID, CollectionID: f.capsule},
		}, nil)
		items.EXPECT().ListItems(mock.Anything).Return([]service.Item{
			{ID: f.navyBlazer, Name: "Navy blazer"},
			{ID: uuid.Must(uuid.NewV7()), Name: "Grey chinos", Brand: "Navyline"},
			{ID: uuid.Must(uuid.NewV7()), Name: "White tee"},
		}, nil)

		got, err := svc.BrowseOutfits(t.Context(), service.OutfitFilter{Tags: []string{"work"}, Q: "navy"})
		require.NoError(t, err)

		assert.Equal(t, []string{"Office"}, outfitNames(got.Outfits))
		assert.Equal(t, []string{"Navy blazer", "Grey chinos"}, itemNames(got.Pieces))
		assert.Equal(t, []service.TagCount{{Tag: "date", N: 2}, {Tag: "weekend", N: 1}, {Tag: "work", N: 1}}, got.Counts.Tags)
		assert.Equal(t, map[string]int{"smart": 1}, got.Counts.Formality)
		assert.Equal(t, map[string]int{"autumn": 1}, got.Counts.Season)
		assert.Equal(t, map[string]int{"navy": 1, "grey": 1}, got.Counts.Swatch)
		assert.Equal(t, map[uuid.UUID]int{f.capsule: 1}, got.Counts.Collection)
		assert.Equal(t, 1, got.Counts.Favourites)
		assert.Equal(t, 0, got.Counts.NotWornLately)
		assert.Equal(t, 0, got.Counts.NeverWorn)
		assert.Equal(t, 1, got.Counts.HasPhoto)
	})

	t.Run("tags sort by count and drop zeros, other filters off", func(t *testing.T) {
		t.Parallel()

		svc, store, _, _, _ := newTestOutfitService(t)
		svc.WithClock(func() time.Time { return facetToday })
		f := newFacetFixture()
		store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return(f.rows, nil)
		f.expectHydrate(store)
		store.EXPECT().ListOutfitCollections(mock.Anything).Return(nil, nil)

		got, err := svc.BrowseOutfits(t.Context(), service.OutfitFilter{NeverWorn: true})
		require.NoError(t, err)

		assert.Equal(t, []string{"Weekend", "Navy night"}, outfitNames(got.Outfits))
		assert.Nil(t, got.Pieces)
		assert.Equal(t, []service.TagCount{{Tag: "date", N: 2}, {Tag: "weekend", N: 1}}, got.Counts.Tags)
		assert.Equal(t, 2, got.Counts.NeverWorn)
		assert.Equal(t, 2, got.Counts.NotWornLately)
	})
}

func TestUnitBrowseOutfitsPickerSearch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		filter    service.OutfitFilter
		wantNames []string
		wantTags  []service.TagCount
	}{
		{
			name:      "search also matches tags",
			filter:    service.OutfitFilter{Q: "date", SearchTags: true},
			wantNames: []string{"Weekend", "Navy night"},
			wantTags:  []service.TagCount{{Tag: "date", N: 2}, {Tag: "weekend", N: 1}},
		},
		{
			name:      "every word has to match somewhere",
			filter:    service.OutfitFilter{Q: "navy date", SearchTags: true},
			wantNames: []string{"Weekend", "Navy night"},
			wantTags:  []service.TagCount{{Tag: "date", N: 2}, {Tag: "weekend", N: 1}},
		},
		{
			name:      "a hash searches tags only",
			filter:    service.OutfitFilter{Q: "#navy", SearchTags: true},
			wantNames: []string{},
		},
		{
			name:      "common words stand in for tags",
			filter:    service.OutfitFilter{Q: "#office", SearchTags: true},
			wantNames: []string{"Office"},
			wantTags:  []service.TagCount{{Tag: "work", N: 1}},
		},
		{
			name:      "a stand-in word finds its tag and names, not pieces named like the tag",
			filter:    service.OutfitFilter{Q: "office", SearchTags: true},
			wantNames: []string{"Office"},
		},
		{
			name:      "tags match any by default",
			filter:    service.OutfitFilter{Tags: []string{"weekend", "work"}},
			wantNames: []string{"Weekend", "Office"},
			wantTags:  []service.TagCount{{Tag: "date", N: 2}, {Tag: "weekend", N: 1}, {Tag: "work", N: 1}},
		},
		{
			name:      "all tags stack and count within the result",
			filter:    service.OutfitFilter{Tags: []string{"date", "weekend"}, AllTags: true},
			wantNames: []string{"Weekend"},
			wantTags:  []service.TagCount{{Tag: "date", N: 1}, {Tag: "weekend", N: 1}},
		},
		{
			name:      "one stacked tag counts the tags it would leave",
			filter:    service.OutfitFilter{Tags: []string{"date"}, AllTags: true},
			wantNames: []string{"Weekend", "Navy night"},
			wantTags:  []service.TagCount{{Tag: "date", N: 2}, {Tag: "weekend", N: 1}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, items, _, _ := newTestOutfitService(t)
			svc.WithClock(func() time.Time { return facetToday })
			f := newFacetFixture()
			store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return(f.rows, nil)
			f.expectHydrate(store)
			store.EXPECT().ListOutfitCollections(mock.Anything).Return(nil, nil)
			items.EXPECT().ListItems(mock.Anything).Return(nil, nil).Maybe()

			got, err := svc.BrowseOutfits(t.Context(), tt.filter)
			require.NoError(t, err)

			assert.Equal(t, tt.wantNames, outfitNames(got.Outfits))
			if tt.wantTags != nil {
				assert.Equal(t, tt.wantTags, got.Counts.Tags)
			}
		})
	}
}

func TestUnitBrowseOutfitsCollections(t *testing.T) {
	t.Parallel()

	svc, store, _, _, _ := newTestOutfitService(t)
	svc.WithClock(func() time.Time { return facetToday })
	f := newFacetFixture()
	store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return(f.rows, nil)
	f.expectHydrate(store)
	store.EXPECT().ListOutfitCollections(mock.Anything).Return([]db.ListOutfitCollectionsRow{
		{OutfitID: f.office.ID, CollectionID: f.capsule},
	}, nil)

	got, err := svc.BrowseOutfits(t.Context(), service.OutfitFilter{})
	require.NoError(t, err)

	assert.Equal(t, map[uuid.UUID][]uuid.UUID{f.office.ID: {f.capsule}}, got.Memberships)
}

var facetToday = time.Date(2026, time.December, 26, 12, 0, 0, 0, time.UTC)

type facetFixture struct {
	office, weekend, night db.Outfit
	rows                   []db.Outfit
	capsule                uuid.UUID
	navyBlazer             uuid.UUID
	navyTrousers           uuid.UUID
}

// Office: work, ★, autumn, photo, worn 10 days ago; Navy blazer (navy, smart) + Grey trousers by Navyline (grey, smart casual).
// Weekend: weekend+date, never worn; Grey tee by Navyline (grey, casual).
// Navy night: date, never worn; Work boots.
func newFacetFixture() facetFixture {
	f := facetFixture{
		office:       db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Office", Favourite: true, Seasons: []string{"autumn"}},
		weekend:      db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Weekend"},
		night:        db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Navy night"},
		capsule:      uuid.Must(uuid.NewV7()),
		navyBlazer:   uuid.Must(uuid.NewV7()),
		navyTrousers: uuid.Must(uuid.NewV7()),
	}
	f.rows = []db.Outfit{f.office, f.weekend, f.night}
	return f
}

func (f facetFixture) expectHydrate(store *mocks.MockOutfitQueries) {
	ids := []uuid.UUID{f.office.ID, f.weekend.ID, f.night.ID}
	store.EXPECT().ListOutfitTags(mock.Anything, ids).Return([]db.ListOutfitTagsRow{
		{OutfitID: f.office.ID, Tag: "work"},
		{OutfitID: f.weekend.ID, Tag: "date"},
		{OutfitID: f.weekend.ID, Tag: "weekend"},
		{OutfitID: f.night.ID, Tag: "date"},
	}, nil)
	store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, ids).Return([]db.ListOutfitItemsByOutfitRow{
		{OutfitID: f.office.ID, Item: db.Item{ID: f.navyBlazer, Name: "Navy blazer", ColorSwatch: ptr("navy"), Formality: ptr("smart")}},
		{OutfitID: f.office.ID, Item: db.Item{ID: f.navyTrousers, Name: "Grey trousers", Brand: ptr("Navyline"), ColorSwatch: ptr("grey"), Formality: ptr("smart_casual")}},
		{OutfitID: f.weekend.ID, Item: db.Item{ID: uuid.Must(uuid.NewV7()), Name: "Grey tee", Brand: ptr("Navyline"), ColorSwatch: ptr("grey"), Formality: ptr("casual")}},
		{OutfitID: f.night.ID, Item: db.Item{ID: uuid.Must(uuid.NewV7()), Name: "Work boots"}},
	}, nil)
	store.EXPECT().LatestOutfitPhotos(mock.Anything, ids).Return([]db.LatestOutfitPhotosRow{{OutfitID: f.office.ID, ImageUrl: "/photos/office.jpg"}}, nil)
	store.EXPECT().ListOutfitWearStats(mock.Anything).Return([]db.ListOutfitWearStatsRow{
		{OutfitID: f.office.ID, WornCount: 3, LastWorn: pgtype.Date{Time: facetToday.AddDate(0, 0, -10), Valid: true}},
	}, nil)
}

func outfitNames(outfits []service.Outfit) []string {
	names := make([]string, len(outfits))
	for i, o := range outfits {
		names[i] = o.Name
	}
	return names
}
