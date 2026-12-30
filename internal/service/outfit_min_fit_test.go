package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitOutfitServiceMinFit(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	poor := minFitOutfit("Poor", rowItem("Tops", 2))
	good := minFitOutfit("Good", rowItem("Tops", 4))
	accessory := minFitOutfit("Accessory", rowItem("Accessories", 1))

	tests := []struct {
		name    string
		outfits []minFitFixture
		minimum service.FitLevel
		readErr error
		noRead  bool
		want    []string
	}{
		{name: "drops outfits below the minimum", outfits: []minFitFixture{poor, good, accessory}, minimum: service.FitWearable, want: []string{"Good", "Accessory"}},
		{name: "any fit keeps everything", outfits: []minFitFixture{poor, good, accessory}, minimum: service.FitNone, want: []string{"Poor", "Good", "Accessory"}},
		{name: "settings error keeps everything", outfits: []minFitFixture{poor, good, accessory}, readErr: assert.AnError, want: []string{"Poor", "Good", "Accessory"}},
		{name: "no reader keeps everything", outfits: []minFitFixture{poor, good}, noRead: true, want: []string{"Poor", "Good"}},
		{name: "everything gated", outfits: []minFitFixture{poor}, minimum: service.FitWell, want: []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, call := range []string{"SuggestForDay", "ListNotWornLately"} {
				svc, store, _, _, _ := newTestOutfitService(t)
				if !tt.noRead {
					reader := mocks.NewMockMinFitReader(t)
					reader.EXPECT().MinFit(mock.Anything).Return(tt.minimum, tt.readErr)
					svc.WithMinFit(reader)
				}
				expectOutfits(store, tt.outfits)

				var names []string
				if call == "SuggestForDay" {
					got, err := svc.SuggestForDay(t.Context(), day, 0, 10)
					require.NoError(t, err)
					names = make([]string, len(got))
					for i, s := range got {
						names[i] = s.Outfit.Name
					}
				} else {
					got, err := svc.ListNotWornLately(t.Context(), service.NotWornLatelyInput{Cutoff: day, Season: "", Limit: 10})
					require.NoError(t, err)
					names = make([]string, len(got))
					for i, o := range got {
						names[i] = o.Name
					}
				}
				assert.ElementsMatch(t, tt.want, names, call)
			}
		})
	}
}

func TestUnitSuggestOutfitMinFit(t *testing.T) {
	t.Parallel()

	poorTop := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tight Tee", Category: "Tops", Fit: service.ItemFit{Level: service.FitBadly}}
	keptPoor := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Kept Jeans", Category: "Bottoms", Fit: service.ItemFit{Level: service.FitBadly}}
	poorBag := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Bag", Category: "Accessories", Fit: service.ItemFit{Level: service.FitDoesntFit}}
	unrated := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Shoes", Category: "Shoes"}

	svc, _, itemLister, suggester, _ := newTestOutfitService(t)
	reader := mocks.NewMockMinFitReader(t)
	reader.EXPECT().MinFit(mock.Anything).Return(service.FitWearable, nil)
	svc.WithMinFit(reader)

	itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{poorTop, keptPoor, poorBag, unrated}, nil)
	itemLister.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{keptPoor.ID}).Return([]service.Item{keptPoor}, nil)
	suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool {
		ids := map[string]bool{}
		for _, it := range in.Items {
			ids[it.ID] = true
		}
		return !ids[poorTop.ID.String()] && ids[poorBag.ID.String()] && ids[unrated.ID.String()] &&
			len(in.Keep) == 1 && in.Keep[0].ID == keptPoor.ID.String()
	})).Return(ai.OutfitSuggestion{}, nil)

	_, err := svc.SuggestOutfit(t.Context(), service.SuggestOutfitRequest{KeepItemIDs: []uuid.UUID{keptPoor.ID}})
	require.NoError(t, err)
}

type minFitFixture struct {
	outfit db.Outfit
	items  []db.Item
}

func minFitOutfit(name string, items ...db.Item) minFitFixture {
	return minFitFixture{outfit: db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: name, Seasons: []string{}}, items: items}
}

func rowItem(category string, level int16) db.Item {
	return db.Item{ID: uuid.Must(uuid.NewV7()), Name: category, Category: category, FitLevel: &level}
}

func expectOutfits(store *mocks.MockOutfitQueries, fixtures []minFitFixture) {
	rows := make([]db.Outfit, len(fixtures))
	ids := make([]uuid.UUID, len(fixtures))
	var items []db.ListOutfitItemsByOutfitRow
	for i, f := range fixtures {
		rows[i] = f.outfit
		ids[i] = f.outfit.ID
		for _, item := range f.items {
			items = append(items, db.ListOutfitItemsByOutfitRow{OutfitID: f.outfit.ID, Item: item})
		}
	}
	store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return(rows, nil)
	store.EXPECT().ListOutfitTags(mock.Anything, ids).Return(nil, nil)
	store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, ids).Return(items, nil)
	store.EXPECT().LatestOutfitPhotos(mock.Anything, ids).Return(nil, nil)
	store.EXPECT().ListOutfitWearStats(mock.Anything).Return(nil, nil).Maybe()
}
