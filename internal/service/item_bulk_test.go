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

func TestUnitItemServiceBulkUpdate(t *testing.T) {
	t.Parallel()

	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	now := time.Date(2026, 12, 24, 23, 30, 0, 0, time.UTC)
	utcDay, aucklandDay := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	tooMany := make([]uuid.UUID, service.MaxBulkItems+1)
	for i := range tooMany {
		tooMany[i] = uuid.Must(uuid.NewV7())
	}

	tests := []struct {
		name      string
		in        service.BulkItemsInput
		zone      string
		wantStore *service.BulkItemsInput
		storeErr  error
		wantErr   error
		anyErr    bool
	}{
		{
			name:      "dedupes ids and drops nil",
			in:        service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a, uuid.Nil, a, b}},
			wantStore: &service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a, b}, LeftOn: utcDay},
		},
		{
			name:      "archive leaves on today in the user's zone",
			in:        service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a}},
			zone:      "Pacific/Auckland",
			wantStore: &service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a}, LeftOn: aucklandDay},
		},
		{
			name:      "normalises seasons",
			in:        service.BulkItemsInput{Action: service.BulkAddSeasons, IDs: []uuid.UUID{a}, Seasons: []string{"winter", "bogus", "spring"}},
			wantStore: &service.BulkItemsInput{Action: service.BulkAddSeasons, IDs: []uuid.UUID{a}, Seasons: []string{"spring", "winter"}},
		},
		{
			name:      "known category",
			in:        service.BulkItemsInput{Action: service.BulkSetCategory, IDs: []uuid.UUID{a}, Category: "Shoes"},
			wantStore: &service.BulkItemsInput{Action: service.BulkSetCategory, IDs: []uuid.UUID{a}, Category: "Shoes"},
		},
		{
			name:      "archive with destination and why",
			in:        service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a}, Destination: "donated", Why: "doesnt_fit"},
			wantStore: &service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a}, Destination: "donated", Why: "doesnt_fit", LeftOn: utcDay},
		},
		{name: "destination on another action", in: service.BulkItemsInput{Action: service.BulkFavourite, IDs: []uuid.UUID{a}, Destination: "sold"}, wantErr: service.ErrInvalidBulkEdit},
		{name: "why on another action", in: service.BulkItemsInput{Action: service.BulkUnarchive, IDs: []uuid.UUID{a}, Why: "damaged"}, wantErr: service.ErrInvalidBulkEdit},
		{name: "unknown destination", in: service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a}, Destination: "eaten"}, wantErr: service.ErrInvalidBulkEdit},
		{name: "unknown why", in: service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a}, Why: "bored"}, wantErr: service.ErrInvalidBulkEdit},
		{
			name:      "formality label normalises",
			in:        service.BulkItemsInput{Action: service.BulkSetFormality, IDs: []uuid.UUID{a}, Formality: "Smart casual"},
			wantStore: &service.BulkItemsInput{Action: service.BulkSetFormality, IDs: []uuid.UUID{a}, Formality: "smart_casual"},
		},
		{
			name:      "blank formality clears",
			in:        service.BulkItemsInput{Action: service.BulkSetFormality, IDs: []uuid.UUID{a}},
			wantStore: &service.BulkItemsInput{Action: service.BulkSetFormality, IDs: []uuid.UUID{a}},
		},
		{name: "unknown formality", in: service.BulkItemsInput{Action: service.BulkSetFormality, IDs: []uuid.UUID{a}, Formality: "gym"}, wantErr: service.ErrInvalidBulkEdit},
		{
			name:      "pattern label normalises",
			in:        service.BulkItemsInput{Action: service.BulkSetPattern, IDs: []uuid.UUID{a}, Pattern: "Polka dot"},
			wantStore: &service.BulkItemsInput{Action: service.BulkSetPattern, IDs: []uuid.UUID{a}, Pattern: "polka_dot"},
		},
		{
			name:      "blank pattern clears",
			in:        service.BulkItemsInput{Action: service.BulkSetPattern, IDs: []uuid.UUID{a}},
			wantStore: &service.BulkItemsInput{Action: service.BulkSetPattern, IDs: []uuid.UUID{a}},
		},
		{name: "unknown pattern", in: service.BulkItemsInput{Action: service.BulkSetPattern, IDs: []uuid.UUID{a}, Pattern: "spotted"}, wantErr: service.ErrInvalidBulkEdit},
		{
			name:      "add to collection dedupes ids",
			in:        service.BulkItemsInput{Action: service.BulkAddToCollection, IDs: []uuid.UUID{a, a, b}, CollectionID: b},
			wantStore: &service.BulkItemsInput{Action: service.BulkAddToCollection, IDs: []uuid.UUID{a, b}, CollectionID: b},
		},
		{name: "add to collection without collection", in: service.BulkItemsInput{Action: service.BulkAddToCollection, IDs: []uuid.UUID{a}}, wantErr: service.ErrInvalidBulkEdit},
		{name: "collection on another action", in: service.BulkItemsInput{Action: service.BulkFavourite, IDs: []uuid.UUID{a}, CollectionID: b}, wantErr: service.ErrInvalidBulkEdit},
		{name: "formality on another action", in: service.BulkItemsInput{Action: service.BulkFavourite, IDs: []uuid.UUID{a}, Formality: "smart"}, wantErr: service.ErrInvalidBulkEdit},
		{name: "pattern on another action", in: service.BulkItemsInput{Action: service.BulkFavourite, IDs: []uuid.UUID{a}, Pattern: "stripes"}, wantErr: service.ErrInvalidBulkEdit},
		{name: "no ids", in: service.BulkItemsInput{Action: service.BulkDelete}, wantErr: service.ErrInvalidBulkEdit},
		{name: "only nil ids", in: service.BulkItemsInput{Action: service.BulkDelete, IDs: []uuid.UUID{uuid.Nil}}, wantErr: service.ErrInvalidBulkEdit},
		{name: "too many ids", in: service.BulkItemsInput{Action: service.BulkDelete, IDs: tooMany}, wantErr: service.ErrInvalidBulkEdit},
		{name: "unknown action", in: service.BulkItemsInput{Action: "paint", IDs: []uuid.UUID{a}}, wantErr: service.ErrInvalidBulkEdit},
		{name: "seasons action without seasons", in: service.BulkItemsInput{Action: service.BulkRemoveSeasons, IDs: []uuid.UUID{a}, Seasons: []string{"bogus"}}, wantErr: service.ErrInvalidBulkEdit},
		{name: "unknown category", in: service.BulkItemsInput{Action: service.BulkSetCategory, IDs: []uuid.UUID{a}, Category: "Hats"}, wantErr: service.ErrInvalidBulkEdit},
		{
			name:      "washed takes today without a zone",
			in:        service.BulkItemsInput{Action: service.BulkWashed, IDs: []uuid.UUID{a, b}},
			wantStore: &service.BulkItemsInput{Action: service.BulkWashed, IDs: []uuid.UUID{a, b}, WashedOn: utcDay},
		},
		{
			name:      "washed takes today in the user's zone",
			in:        service.BulkItemsInput{Action: service.BulkWashed, IDs: []uuid.UUID{a}},
			zone:      "Pacific/Auckland",
			wantStore: &service.BulkItemsInput{Action: service.BulkWashed, IDs: []uuid.UUID{a}, WashedOn: aucklandDay},
		},
		{
			name:      "store failure",
			in:        service.BulkItemsInput{Action: service.BulkWashed, IDs: []uuid.UUID{a}},
			wantStore: &service.BulkItemsInput{Action: service.BulkWashed, IDs: []uuid.UUID{a}, WashedOn: utcDay},
			storeErr:  assert.AnError,
			anyErr:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockItemBulkStore(t)
			if tt.wantStore != nil {
				store.EXPECT().BulkUpdateItems(mock.Anything, *tt.wantStore).Return(service.BulkResult{Count: len(tt.wantStore.IDs), ArchivedIDs: tt.wantStore.IDs}, tt.storeErr)
			}
			svc := service.NewItemService(service.NewItemServiceInput{Now: func() time.Time { return now }}).WithBulk(store)
			ctx := t.Context()
			if tt.zone != "" {
				ctx = clock.WithLocation(ctx, clock.Resolve(tt.zone))
			}

			res, err := svc.BulkUpdate(ctx, tt.in)
			switch {
			case tt.wantErr != nil:
				require.ErrorIs(t, err, tt.wantErr)
			case tt.anyErr:
				require.ErrorIs(t, err, tt.storeErr)
			default:
				require.NoError(t, err)
				assert.Equal(t, service.BulkResult{Count: len(tt.wantStore.IDs), ArchivedIDs: tt.wantStore.IDs}, res)
			}
		})
	}
}

func TestUnitBulkActionDone(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		action service.BulkAction
		n      int
		want   string
	}{
		{service.BulkArchive, 12, "Archived 12 items"},
		{service.BulkDelete, 1, "Deleted 1 item"},
		{service.BulkUnarchive, 2, "Restored 2 items"},
		{service.BulkSetCategory, 3, "Moved 3 items"},
		{service.BulkSetFormality, 2, "Set formality on 2 items"},
	} {
		assert.Equal(t, tt.want, tt.action.Done(tt.n))
	}
}
