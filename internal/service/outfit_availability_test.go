package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
)

func TestUnitSuggestForDayAvailability(t *testing.T) {
	t.Parallel()

	today := dec(12)
	repairItem := rowItem("Tops", 4)
	repairItem.AtRepair, repairItem.RepairDueOn = true, pgtype.Date{Time: dec(14), Valid: true}
	away := minFitOutfit("Away", repairItem)
	free := minFitOutfit("Free", rowItem("Tops", 4))

	tests := []struct {
		name string
		day  time.Time
		want []string
	}{
		{name: "dropped while the item is away", day: dec(13), want: []string{"Free"}},
		{name: "dropped on the due date", day: dec(14), want: []string{"Free"}},
		{name: "kept after the due date", day: dec(15), want: []string{"Away", "Free"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for _, call := range []string{"SuggestForDay", "ListNotWornLately"} {
				svc, store, _, _, _ := newTestOutfitService(t)
				svc.WithClock(func() time.Time { return today })
				expectOutfits(store, []minFitFixture{away, free})

				var names []string
				if call == "SuggestForDay" {
					got, err := svc.SuggestForDay(t.Context(), tt.day, 0, 10)
					require.NoError(t, err)
					for _, s := range got {
						names = append(names, s.Outfit.Name)
					}
				} else {
					got, err := svc.ListNotWornLately(t.Context(), service.NotWornLatelyInput{Cutoff: today, Limit: 10, Day: tt.day})
					require.NoError(t, err)
					for _, o := range got {
						names = append(names, o.Name)
					}
				}
				assert.ElementsMatch(t, tt.want, names, call)
			}
		})
	}
}

func TestUnitSuggestOutfitAvailability(t *testing.T) {
	t.Parallel()

	today := dec(12)
	due := dec(14)
	repair := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blazer", Category: "Outerwear", AtRepair: true, RepairDueOn: &due}
	wash := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Tee", Category: "Tops", InWash: true}
	free := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Jeans", Category: "Bottoms"}

	tests := []struct {
		name    string
		day     time.Time
		wantIn  []uuid.UUID
		wantOut []uuid.UUID
	}{
		{name: "today skips repair and wash", wantIn: []uuid.UUID{free.ID}, wantOut: []uuid.UUID{repair.ID, wash.ID}},
		{name: "trip day three days out includes the repair and the wash", day: dec(15), wantIn: []uuid.UUID{free.ID, repair.ID, wash.ID}},
		{name: "trip day before the due date skips the repair", day: dec(13), wantIn: []uuid.UUID{free.ID}, wantOut: []uuid.UUID{repair.ID, wash.ID}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, _, itemLister, suggester, _ := newTestOutfitService(t)
			svc.WithClock(func() time.Time { return today })
			itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{repair, wash, free}, nil)

			var sent map[string]bool
			suggester.EXPECT().SuggestOutfit(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, in ai.SuggestOutfitInput) (ai.OutfitSuggestion, error) {
				sent = map[string]bool{}
				for _, it := range in.Items {
					sent[it.ID] = true
				}
				return ai.OutfitSuggestion{}, nil
			})

			_, err := svc.SuggestOutfit(t.Context(), service.SuggestOutfitRequest{Day: tt.day})

			require.NoError(t, err)
			for _, id := range tt.wantIn {
				assert.True(t, sent[id.String()], "want %s sent", id)
			}
			for _, id := range tt.wantOut {
				assert.False(t, sent[id.String()], "want %s skipped", id)
			}
		})
	}

	t.Run("kept items that are away stay kept and are flagged", func(t *testing.T) {
		t.Parallel()
		svc, _, itemLister, suggester, _ := newTestOutfitService(t)
		svc.WithClock(func() time.Time { return today })
		itemLister.EXPECT().ListItems(mock.Anything).Return([]service.Item{repair, free}, nil)
		itemLister.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{repair.ID}).Return([]service.Item{repair}, nil)
		suggester.EXPECT().SuggestOutfit(mock.Anything, mock.MatchedBy(func(in ai.SuggestOutfitInput) bool {
			return len(in.Keep) == 1 && in.Keep[0].ID == repair.ID.String() && in.Keep[0].Away
		})).Return(ai.OutfitSuggestion{}, nil)

		_, err := svc.SuggestOutfit(t.Context(), service.SuggestOutfitRequest{KeepItemIDs: []uuid.UUID{repair.ID}})

		require.NoError(t, err)
	})
}
