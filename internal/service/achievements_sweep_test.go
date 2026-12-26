package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
	"gothreads/internal/store/db"
)

func TestUnitAchievementsSweepHooks(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	ref := service.EntryRef{Day: day}
	errBoom := errors.New("boom")

	tests := []struct {
		name  string
		sweep bool
		run   func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error
	}{
		{
			name: "logging a wear", sweep: true,
			run: func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error {
				store := mocks.NewMockWearStore(t)
				store.EXPECT().CreateWearEvent(mock.Anything, mock.Anything).Return(service.WearEvent{ItemID: itemID}, nil)
				_, err := service.NewWearService(store).WithAchievements(enq).LogWear(ctx, service.CreateWearEventInput{ItemID: itemID, WornOn: day})
				return err
			},
		},
		{
			name: "a failed wear does not sweep",
			run: func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error {
				store := mocks.NewMockWearStore(t)
				store.EXPECT().CreateWearEvent(mock.Anything, mock.Anything).Return(service.WearEvent{}, errBoom)
				_, err := service.NewWearService(store).WithAchievements(enq).LogWear(ctx, service.CreateWearEventInput{ItemID: itemID, WornOn: day})
				require.Error(t, err)
				return nil
			},
		},
		{
			name: "deleting a wear", sweep: true,
			run: func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error {
				store := mocks.NewMockWearStore(t)
				store.EXPECT().DeleteWearEvent(mock.Anything, mock.Anything).Return(service.WearTotals{}, nil)
				_, err := service.NewWearService(store).WithAchievements(enq).DeleteWear(ctx, service.DeleteWearEventInput{ItemID: itemID})
				return err
			},
		},
		{
			name: "confirming a calendar entry", sweep: true,
			run: func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error {
				store := mocks.NewMockCalendarStore(t)
				store.EXPECT().ConfirmCalendarEntry(mock.Anything, ref).Return(service.OutfitDay{}, nil)
				_, err := service.NewCalendarService(store).WithAchievements(enq).ConfirmEntry(ctx, service.ConfirmEntryInput{Ref: ref, Today: day})
				return err
			},
		},
		{
			name: "clearing a calendar entry", sweep: true,
			run: func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error {
				store := mocks.NewMockCalendarStore(t)
				store.EXPECT().ClearCalendarEntry(mock.Anything, ref).Return(nil)
				return service.NewCalendarService(store).WithAchievements(enq).ClearEntry(ctx, ref)
			},
		},
		{
			name: "swapping a worn entry's items", sweep: true,
			run: func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error {
				store := mocks.NewMockCalendarStore(t)
				store.EXPECT().SetCalendarEntryItems(mock.Anything, mock.Anything).Return(service.OutfitDay{}, nil)
				_, err := service.NewCalendarService(store).WithAchievements(enq).SetEntryItems(ctx, service.SetCalendarEntryItemsInput{Ref: ref, ItemIDs: []uuid.UUID{itemID}})
				return err
			},
		},
		{
			name: "a failed calendar write does not sweep",
			run: func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error {
				store := mocks.NewMockCalendarStore(t)
				store.EXPECT().ClearCalendarEntry(mock.Anything, ref).Return(errBoom)
				require.Error(t, service.NewCalendarService(store).WithAchievements(enq).ClearEntry(ctx, ref))
				return nil
			},
		},
		{
			name: "logging a done repair", sweep: true,
			run: func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error {
				store := mocks.NewMockRepairStore(t)
				store.EXPECT().CreateRepair(mock.Anything, mock.Anything).Return(service.Repair{DoneOn: &day}, nil)
				_, err := service.NewRepairService(service.NewRepairServiceInput{Store: store}).WithAchievements(enq).
					LogRepair(ctx, service.LogRepairInput{ItemID: itemID, Mode: service.RepairModeDone, Kind: "shoe_repair", Description: "Resoled", DoneOn: &day})
				return err
			},
		},
		{
			name: "logging a repair still away does not sweep",
			run: func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error {
				store := mocks.NewMockRepairStore(t)
				store.EXPECT().CreateRepair(mock.Anything, mock.Anything).Return(service.Repair{DroppedOn: &day}, nil)
				_, err := service.NewRepairService(service.NewRepairServiceInput{Store: store}).WithAchievements(enq).
					LogRepair(ctx, service.LogRepairInput{ItemID: itemID, Mode: service.RepairModeAway, Kind: "shoe_repair", Description: "Resole", DroppedOn: &day})
				return err
			},
		},
		{
			name: "completing a repair", sweep: true,
			run: func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error {
				store := mocks.NewMockRepairStore(t)
				repairID := uuid.Must(uuid.NewV7())
				open := service.Repair{ID: repairID, ItemID: itemID, Kind: "shoe_repair", Description: "Resole", DroppedOn: &day}
				store.EXPECT().GetRepair(mock.Anything, repairID).Return(open, nil)
				store.EXPECT().UpdateRepair(mock.Anything, mock.Anything).Return(service.Repair{ID: repairID, DoneOn: &day}, nil)
				_, err := service.NewRepairService(service.NewRepairServiceInput{Store: store}).WithAchievements(enq).
					CompleteRepair(ctx, service.CompleteRepairInput{ID: repairID, DoneOn: &day})
				return err
			},
		},
		{
			name: "archiving an item", sweep: true,
			run: func(ctx context.Context, t *testing.T, enq *mocks.MockAchievementsSweepEnqueuer) error {
				queries := mocks.NewMockItemQueries(t)
				queries.EXPECT().GetItem(mock.Anything, itemID).Return(db.GetItemRow{Item: db.Item{ID: itemID}}, nil)
				queries.EXPECT().SetItemArchived(mock.Anything, mock.Anything).Return(db.Item{ID: itemID}, nil)
				_, err := service.NewItemService(service.NewItemServiceInput{Queries: queries}).WithAchievements(enq).
					SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: itemID, Archived: true})
				return err
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			london, err := time.LoadLocation("Europe/London")
			require.NoError(t, err)
			ctx := clock.WithLocation(identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true}), london)
			enq := mocks.NewMockAchievementsSweepEnqueuer(t)
			if tt.sweep {
				enq.EXPECT().EnqueueAchievementsSweep(mock.Anything, service.EnqueueAchievementsSweepInput{UserID: userID, Timezone: "Europe/London"}).Return(errBoom)
			}

			err = tt.run(ctx, t, enq)

			require.NoError(t, err, "a failed enqueue never fails the write")
		})
	}
}
