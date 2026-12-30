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
	"gothreads/internal/store/db"
	"gothreads/internal/service/mocks"
)

func TestUnitOutfitService_NextSavedForDay(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	fresh := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Fresh"}
	newer := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Newer"}
	older := db.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Older"}
	all := []db.Outfit{fresh, newer, older}

	tests := []struct {
		name      string
		outfits   []db.Outfit
		current   uuid.UUID
		wornToday bool
		before    []time.Time
		want      string
		wantErr   error
	}{
		{name: "nothing planned picks the top outfit", outfits: all, want: "Fresh"},
		{name: "ranks the outfit worn today by its earlier wears", outfits: all, current: newer.ID, wornToday: true, want: "Older"},
		{name: "moves past the outfit planned today", outfits: all, current: fresh.ID, want: "Newer"},
		{name: "starts again from the top", outfits: all, current: older.ID, wornToday: true, before: []time.Time{day.AddDate(0, 0, -10)}, want: "Fresh"},
		{name: "unknown current outfit picks the top outfit", outfits: all, current: uuid.Must(uuid.NewV7()), want: "Fresh"},
		{name: "only the current outfit", outfits: []db.Outfit{fresh}, current: fresh.ID, wantErr: service.ErrNoOtherOutfit},
		{name: "no saved outfits", wantErr: service.ErrNoOtherOutfit},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store, _, _, _ := newTestOutfitService(t)
			expectRanking(store, rankingInput{outfits: tt.outfits, older: older.ID, wornToday: wornToday(tt.wornToday, tt.current), day: day})
			if tt.wornToday {
				dates := []pgtype.Date{{Time: day, Valid: true}}
				for _, d := range tt.before {
					dates = append(dates, pgtype.Date{Time: d, Valid: true})
				}
				store.EXPECT().ListOutfitWornDates(mock.Anything, tt.current).Return(dates, nil)
			}

			got, err := svc.NextSavedForDay(t.Context(), service.NextSavedForDayInput{Day: day, Current: tt.current})

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.Name)
		})
	}
}

type rankingInput struct {
	outfits   []db.Outfit
	older     uuid.UUID
	wornToday uuid.UUID
	day       time.Time
}

func wornToday(worn bool, current uuid.UUID) uuid.UUID {
	if worn {
		return current
	}
	return uuid.Nil
}

func expectRanking(store *mocks.MockOutfitQueries, in rankingInput) {
	store.EXPECT().ListOutfits(mock.Anything, db.ListOutfitsParams{Saved: new(true)}).Return(in.outfits, nil)
	store.EXPECT().ListOutfitWearStats(mock.Anything).Return(wearStats(in), nil)
	if len(in.outfits) == 0 {
		return
	}
	ids := make([]uuid.UUID, 0, len(in.outfits))
	for _, o := range in.outfits {
		ids = append(ids, o.ID)
	}
	store.EXPECT().ListOutfitTags(mock.Anything, ids).Return(nil, nil)
	store.EXPECT().ListOutfitItemsByOutfit(mock.Anything, ids).Return(nil, nil)
	store.EXPECT().LatestOutfitPhotos(mock.Anything, ids).Return(nil, nil)
}

func wearStats(in rankingInput) []db.ListOutfitWearStatsRow {

	var stats []db.ListOutfitWearStatsRow
	for _, o := range in.outfits {
		switch o.ID {
		case in.wornToday:
			stats = append(stats, db.ListOutfitWearStatsRow{OutfitID: o.ID, WornCount: 1, LastWorn: pgtype.Date{Time: in.day, Valid: true}})
		case in.older:
			stats = append(stats, db.ListOutfitWearStatsRow{OutfitID: o.ID, WornCount: 1, LastWorn: pgtype.Date{Time: in.day.AddDate(0, 0, -10), Valid: true}})
		}
	}
	return stats
}
