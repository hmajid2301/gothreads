package service_test

import (
	"fmt"
	"strings"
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

func TestUnitRepair(t *testing.T) {
	t.Parallel()

	today := dec(12)
	due11, due12, due13 := dec(11), dec(12), dec(13)

	tests := []struct {
		name        string
		repair      service.Repair
		wantOpen    bool
		wantOverdue bool
	}{
		{name: "open, due yesterday", repair: service.Repair{DueOn: &due11}, wantOpen: true, wantOverdue: true},
		{name: "open, due today", repair: service.Repair{DueOn: &due12}, wantOpen: true, wantOverdue: false},
		{name: "open, due tomorrow", repair: service.Repair{DueOn: &due13}, wantOpen: true, wantOverdue: false},
		{name: "open, no due date", repair: service.Repair{}, wantOpen: true, wantOverdue: false},
		{name: "done after due", repair: service.Repair{DueOn: &due11, DoneOn: &due12}, wantOpen: false, wantOverdue: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.wantOpen, tt.repair.Open())
			assert.Equal(t, tt.wantOverdue, tt.repair.Overdue(today))
		})
	}
}

func TestUnitRepairServiceToday(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 24, 23, 30, 0, 0, time.UTC)
	tests := []struct {
		name string
		zone string
		want time.Time
	}{
		{name: "no zone is the UTC day", want: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)},
		{name: "zone ahead of UTC is the next day", zone: "Pacific/Auckland", want: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := service.NewRepairService(service.NewRepairServiceInput{Now: func() time.Time { return now }})
			ctx := t.Context()
			if tt.zone != "" {
				ctx = clock.WithLocation(ctx, clock.Resolve(tt.zone))
			}

			assert.Equal(t, tt.want, svc.Today(ctx))
		})
	}
}

func TestUnitRepairService(t *testing.T) {
	t.Parallel()

	itemID, repairID := uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4())
	today := dec(12)
	dec3, dec10, dec20 := dec(3), dec(10), dec(20)

	t.Run("log", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name    string
			in      service.LogRepairInput
			want    service.RepairWrite
			wantErr error
		}{
			{
				name: "away defaults dropped to today",
				in:   service.LogRepairInput{ItemID: itemID, Mode: service.RepairModeAway, Kind: "alteration", Description: " Hem ", DueOn: &dec20},
				want: service.RepairWrite{ItemID: itemID, Kind: "alteration", Description: "Hem", DroppedOn: &today, DueOn: &dec20},
			},
			{
				name: "done sets done today and stays closed",
				in:   service.LogRepairInput{ItemID: itemID, Mode: service.RepairModeDone, Kind: "care", Description: "Polish", DoneBy: "Me", DueOn: &dec20},
				want: service.RepairWrite{ItemID: itemID, Kind: "care", Description: "Polish", DoneBy: "Me", DoneOn: &today},
			},
			{
				name:    "dropped in the future",
				in:      service.LogRepairInput{ItemID: itemID, Mode: service.RepairModeAway, Kind: "repair", Description: "Zip", DroppedOn: &dec20},
				wantErr: service.ErrRepairDateInFuture,
			},
			{
				name:    "done in the future",
				in:      service.LogRepairInput{ItemID: itemID, Mode: service.RepairModeDone, Kind: "repair", Description: "Zip", DoneOn: &dec20},
				wantErr: service.ErrRepairDateInFuture,
			},
			{
				name:    "due before dropped",
				in:      service.LogRepairInput{ItemID: itemID, Mode: service.RepairModeAway, Kind: "repair", Description: "Zip", DroppedOn: &dec10, DueOn: &dec3},
				wantErr: service.ErrRepairDateOrder,
			},
			{
				name:    "done before dropped",
				in:      service.LogRepairInput{ItemID: itemID, Mode: service.RepairModeDone, Kind: "repair", Description: "Zip", DroppedOn: &dec10, DoneOn: &dec3},
				wantErr: service.ErrRepairDateOrder,
			},
			{
				name:    "unknown kind",
				in:      service.LogRepairInput{ItemID: itemID, Mode: service.RepairModeAway, Kind: "magic", Description: "Zip"},
				wantErr: service.ErrInvalidRepair,
			},
			{
				name:    "unknown mode",
				in:      service.LogRepairInput{ItemID: itemID, Mode: "later", Kind: "repair", Description: "Zip"},
				wantErr: service.ErrInvalidRepair,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				svc, store := newRepairService(t, today)
				if tt.wantErr == nil {
					store.EXPECT().CreateRepair(mock.Anything, tt.want).Return(service.Repair{ID: repairID}, nil).Once()
				}

				got, err := svc.LogRepair(t.Context(), tt.in)

				if tt.wantErr != nil {
					require.ErrorIs(t, err, tt.wantErr)
					return
				}
				require.NoError(t, err)
				assert.Equal(t, repairID, got.ID)
			})
		}
	})

	t.Run("log on a missing item", func(t *testing.T) {
		t.Parallel()
		svc, store := newRepairService(t, today)
		store.EXPECT().CreateRepair(mock.Anything, mock.Anything).Return(service.Repair{}, service.ErrNotFound).Once()

		_, err := svc.LogRepair(t.Context(), service.LogRepairInput{ItemID: itemID, Mode: service.RepairModeAway, Kind: "repair", Description: "Zip"})

		require.ErrorIs(t, err, service.ErrItemNotFound)
	})

	openRepair := service.Repair{ID: repairID, ItemID: itemID, Kind: "repair", Description: "Zip", DroppedOn: &dec3, DueOn: &dec10}
	doneRepair := service.Repair{ID: repairID, ItemID: itemID, Kind: "repair", Description: "Zip", DroppedOn: &dec3, DoneOn: &dec10}
	alreadyDone := service.Repair{ID: repairID, ItemID: itemID, Kind: "care", Description: "Polish", DoneOn: &dec10}

	t.Run("state changes", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name    string
			current service.Repair
			call    func(svc *service.RepairService) (service.Repair, error)
			want    *service.RepairWrite
			wantErr error
		}{
			{
				name:    "update cannot close an open repair",
				current: openRepair,
				call: func(svc *service.RepairService) (service.Repair, error) {
					return svc.UpdateRepair(t.Context(), service.UpdateRepairInput{ID: repairID, Kind: "repair", Description: "Zip", DoneOn: &dec10})
				},
				wantErr: service.ErrRepairStateChange,
			},
			{
				name:    "update cannot reopen a done repair",
				current: doneRepair,
				call: func(svc *service.RepairService) (service.Repair, error) {
					return svc.UpdateRepair(t.Context(), service.UpdateRepairInput{ID: repairID, Kind: "repair", Description: "Zip", DroppedOn: &dec3})
				},
				wantErr: service.ErrRepairStateChange,
			},
			{
				name:    "update an open repair's due date",
				current: openRepair,
				call: func(svc *service.RepairService) (service.Repair, error) {
					return svc.UpdateRepair(t.Context(), service.UpdateRepairInput{ID: repairID, Kind: "alteration", Description: "Hem", DroppedOn: &dec3, DueOn: &dec20})
				},
				want: &service.RepairWrite{ID: repairID, ItemID: itemID, Kind: "alteration", Description: "Hem", DroppedOn: &dec3, DueOn: &dec20},
			},
			{
				name:    "complete an open repair",
				current: openRepair,
				call: func(svc *service.RepairService) (service.Repair, error) {
					by := "Tailor Joe"
					return svc.CompleteRepair(t.Context(), service.CompleteRepairInput{ID: repairID, Cost: &service.Money{Minor: 2500, Currency: "GBP"}, DoneBy: &by})
				},
				want: &service.RepairWrite{ID: repairID, ItemID: itemID, Kind: "repair", Description: "Zip", DroppedOn: &dec3, DueOn: &dec10, DoneOn: &today, Cost: &service.Money{Minor: 2500, Currency: "GBP"}, DoneBy: "Tailor Joe"},
			},
			{
				name:    "complete a done repair",
				current: doneRepair,
				call: func(svc *service.RepairService) (service.Repair, error) {
					return svc.CompleteRepair(t.Context(), service.CompleteRepairInput{ID: repairID})
				},
				wantErr: service.ErrRepairAlreadyDone,
			},
			{
				name:    "reopen a done repair",
				current: doneRepair,
				call:    func(svc *service.RepairService) (service.Repair, error) { return svc.ReopenRepair(t.Context(), repairID) },
				want:    &service.RepairWrite{ID: repairID, ItemID: itemID, Kind: "repair", Description: "Zip", DroppedOn: &dec3},
			},
			{
				name:    "reopen an already-done repair takes dropped from done",
				current: alreadyDone,
				call:    func(svc *service.RepairService) (service.Repair, error) { return svc.ReopenRepair(t.Context(), repairID) },
				want:    &service.RepairWrite{ID: repairID, ItemID: itemID, Kind: "care", Description: "Polish", DroppedOn: &dec10},
			},
			{
				name:    "reopen an open repair",
				current: openRepair,
				call:    func(svc *service.RepairService) (service.Repair, error) { return svc.ReopenRepair(t.Context(), repairID) },
				wantErr: service.ErrRepairAlreadyOpen,
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				svc, store := newRepairService(t, today)
				store.EXPECT().GetRepair(mock.Anything, repairID).Return(tt.current, nil).Once()
				if tt.want != nil {
					store.EXPECT().UpdateRepair(mock.Anything, *tt.want).Return(service.Repair{ID: repairID}, nil).Once()
				}

				_, err := tt.call(svc)

				if tt.wantErr != nil {
					require.ErrorIs(t, err, tt.wantErr)
					return
				}
				require.NoError(t, err)
			})
		}
	})

	t.Run("missing repair", func(t *testing.T) {
		t.Parallel()
		svc, store := newRepairService(t, today)
		store.EXPECT().GetRepair(mock.Anything, repairID).Return(service.Repair{}, service.ErrNotFound).Once()

		_, err := svc.CompleteRepair(t.Context(), service.CompleteRepairInput{ID: repairID})

		require.ErrorIs(t, err, service.ErrRepairNotFound)
	})

	t.Run("list repairs passes the archived filter", func(t *testing.T) {
		t.Parallel()
		open := true

		tests := []struct {
			name   string
			filter service.RepairFilter
		}{
			{name: "open without archived", filter: service.RepairFilter{Open: &open}},
			{name: "all with archived", filter: service.RepairFilter{IncludeArchived: true}},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				svc, store := newRepairService(t, today)
				store.EXPECT().ListRepairs(mock.Anything, tt.filter).Return([]service.Repair{openRepair}, nil).Once()

				got, err := svc.ListRepairs(t.Context(), tt.filter)

				require.NoError(t, err)
				assert.Len(t, got, 1)
			})
		}
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name     string
			storeErr error
			wantErr  error
		}{
			{name: "deletes the repair and retires its photos in the store"},
			{name: "missing", storeErr: service.ErrNotFound, wantErr: service.ErrRepairNotFound},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				svc, store := newRepairService(t, today)
				store.EXPECT().DeleteRepair(mock.Anything, repairID).Return(tt.storeErr).Once()

				err := svc.DeleteRepair(t.Context(), repairID)

				if tt.wantErr != nil {
					require.ErrorIs(t, err, tt.wantErr)
					return
				}
				require.NoError(t, err)
			})
		}
	})

	t.Run("photo limit", func(t *testing.T) {
		t.Parallel()
		userID := uuid.Must(uuid.NewV4())
		photos := func(n int) []service.RepairPhoto { return make([]service.RepairPhoto, n) }

		tests := []struct {
			name     string
			stage    string
			existing int
			storeErr error
			wantErr  error
		}{
			{name: "fourth photo is accepted", stage: service.RepairPhotoBefore, existing: 3},
			{name: "fifth photo is refused", stage: service.RepairPhotoAfter, existing: 4, wantErr: service.ErrRepairPhotoLimit},
			{name: "store refuses under a race", stage: service.RepairPhotoAfter, existing: 3, storeErr: service.ErrRepairPhotoLimit, wantErr: service.ErrRepairPhotoLimit},
			{name: "invalid stage", stage: "during", wantErr: service.ErrInvalidRepair},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				images := mocks.NewMockImageStorage(t)
				store := mocks.NewMockRepairStore(t)
				svc := service.NewRepairService(service.NewRepairServiceInput{Store: store, Images: images, Now: func() time.Time { return today }})
				if tt.stage == service.RepairPhotoBefore || tt.stage == service.RepairPhotoAfter {
					store.EXPECT().GetRepair(mock.Anything, repairID).Return(service.Repair{ID: repairID, Photos: photos(tt.existing)}, nil).Once()
				}
				if tt.existing < service.MaxRepairPhotos && tt.stage != "during" {
					store.EXPECT().RecordReplacementImage(mock.Anything, mock.MatchedBy(func(key string) bool {
						return strings.HasPrefix(key, fmt.Sprintf("items/%s/repairs/%s/", userID, repairID))
					})).Return(nil).Once()
					images.EXPECT().UploadImage(mock.Anything, userID, mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
					store.EXPECT().AddRepairPhoto(mock.Anything, mock.MatchedBy(func(p service.AddRepairPhotoParams) bool {
						return p.RepairID == repairID && p.Stage == tt.stage && p.MaxPhotos == service.MaxRepairPhotos
					})).Return(service.RepairPhoto{}, tt.storeErr).Once()
					if tt.storeErr == nil {
						store.EXPECT().GetRepair(mock.Anything, repairID).Return(service.Repair{ID: repairID, Photos: photos(tt.existing + 1)}, nil).Once()
					}
				}

				got, err := svc.AddRepairPhoto(t.Context(), service.AddRepairPhotoInput{UserID: userID, RepairID: repairID, Stage: tt.stage, ImageData: testPNG})

				if tt.wantErr != nil {
					require.ErrorIs(t, err, tt.wantErr)
					return
				}
				require.NoError(t, err)
				assert.Len(t, got.Photos, tt.existing+1)
			})
		}
	})

	t.Run("conflicts default to today and build labels", func(t *testing.T) {
		t.Parallel()
		svc, store := newRepairService(t, today)
		tripID := uuid.Must(uuid.NewV4())
		store.EXPECT().ListRepairConflicts(mock.Anything, service.RepairConflictsInput{ItemID: itemID, From: &today}).Return([]service.RepairConflictRow{
			{Kind: service.RepairConflictCalendar, Date: &dec20, Name: "Office"},
			{Kind: service.RepairConflictTripDay, Date: &dec20, TripID: tripID, Name: "Lisbon"},
			{Kind: service.RepairConflictTripBag, TripID: tripID, Name: "Lisbon", From: time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC), To: time.Date(2027, 1, 9, 0, 0, 0, 0, time.UTC)},
		}, nil).Once()

		got, err := svc.RepairConflicts(t.Context(), service.RepairConflictsInput{ItemID: itemID})

		require.NoError(t, err)
		require.Len(t, got, 3)
		assert.Equal(t, "Sun 20 Dec · Office", got[0].Label)
		assert.Equal(t, "/calendar?view=week&date=2026-12-20", got[0].URL)
		assert.Equal(t, "Sun 20 Dec · Lisbon", got[1].Label)
		assert.Equal(t, "Packed for Lisbon (4–9 Jan)", got[2].Label)
		assert.Nil(t, got[2].Date)
	})
}

func TestUnitRepairSpend(t *testing.T) {
	t.Parallel()

	dec1, dec5, nov20 := dec(1), dec(5), time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	gbp := func(minor int64) *service.Money { return &service.Money{Minor: minor, Currency: "GBP"} }

	tests := []struct {
		name    string
		repairs []service.Repair
		since   time.Time
		want    []service.Money
	}{
		{name: "nothing", since: dec1, want: []service.Money{}},
		{
			name: "done_on decides even when dropped earlier",
			repairs: []service.Repair{
				{Cost: gbp(1000), DroppedOn: &nov20, DoneOn: &dec5},
				{Cost: gbp(500), DroppedOn: &nov20, DoneOn: &nov20},
			},
			since: dec1,
			want:  []service.Money{{Minor: 1000, Currency: "GBP"}},
		},
		{
			name: "open repairs count by dropped_on",
			repairs: []service.Repair{
				{Cost: gbp(700), DroppedOn: &dec5},
				{Cost: gbp(300), DroppedOn: &nov20},
			},
			since: dec1,
			want:  []service.Money{{Minor: 700, Currency: "GBP"}},
		},
		{
			name: "summed per currency",
			repairs: []service.Repair{
				{Cost: gbp(1000), DoneOn: &dec5},
				{Cost: &service.Money{Minor: 900, Currency: "EUR"}, DoneOn: &dec5},
				{Cost: gbp(250), DoneOn: &dec1},
				{DoneOn: &dec5},
			},
			since: dec1,
			want:  []service.Money{{Minor: 900, Currency: "EUR"}, {Minor: 1250, Currency: "GBP"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.RepairSpend(tt.repairs, tt.since))
		})
	}
}

func TestUnitMostRepaired(t *testing.T) {
	t.Parallel()

	a, b, c, d := uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4())
	repairs := []service.Repair{
		{ItemID: a, ItemName: "Boots"}, {ItemID: a, ItemName: "Boots"}, {ItemID: a, ItemName: "Boots"},
		{ItemID: b, ItemName: "Blazer"}, {ItemID: b, ItemName: "Blazer"},
		{ItemID: c, ItemName: "Coat"},
		{ItemID: d, ItemName: "Anorak"},
	}

	tests := []struct {
		name string
		n    int
		want []service.RepairCount
	}{
		{name: "top three, ties by name", n: 3, want: []service.RepairCount{
			{ItemID: a, ItemName: "Boots", Count: 3}, {ItemID: b, ItemName: "Blazer", Count: 2}, {ItemID: d, ItemName: "Anorak", Count: 1},
		}},
		{name: "top one", n: 1, want: []service.RepairCount{{ItemID: a, ItemName: "Boots", Count: 3}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, service.MostRepaired(repairs, tt.n))
		})
	}
}

func newRepairService(t *testing.T, today time.Time) (*service.RepairService, *mocks.MockRepairStore) {
	t.Helper()
	store := mocks.NewMockRepairStore(t)
	return service.NewRepairService(service.NewRepairServiceInput{Store: store, Images: mocks.NewMockImageStorage(t), Now: func() time.Time { return today }}), store
}
