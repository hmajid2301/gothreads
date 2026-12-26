package service_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitBuildRepairLedger(t *testing.T) {
	t.Parallel()

	today := dec(12)
	d := func(day int) *time.Time { v := dec(day); return &v }
	lastYear := time.Date(2025, 11, 2, 0, 0, 0, 0, time.UTC)
	lateTwo := service.Repair{Description: "late two", DroppedOn: d(1), DueOn: d(10)}
	lateOne := service.Repair{Description: "late one", DroppedOn: d(2), DueOn: d(11)}
	dueToday := service.Repair{Description: "due today", DroppedOn: d(3), DueOn: d(12)}
	dueLater := service.Repair{Description: "due later", DroppedOn: d(4), DueOn: d(18)}
	noDue := service.Repair{Description: "no due", DroppedOn: d(5)}
	archivedAway := service.Repair{Description: "archived away", DroppedOn: d(5), DueOn: d(14), ItemArchived: true}
	archivedLate := service.Repair{Description: "archived late", DroppedOn: d(1), DueOn: d(9), ItemArchived: true}
	doneOld := service.Repair{Description: "done old", DoneOn: &lastYear}
	doneRecent := service.Repair{Description: "done recent", DoneOn: d(9), ItemArchived: true}
	doneEarlier := service.Repair{Description: "done earlier", DoneOn: d(3)}
	all := []service.Repair{noDue, doneOld, lateOne, dueLater, archivedAway, doneEarlier, lateTwo, archivedLate, dueToday, doneRecent}

	tests := []struct {
		name        string
		show        string
		wantShow    string
		wantOverdue []string
		wantAway    []string
		wantDone    []string
	}{
		{
			name: "away splits overdue from at the shop and hides archived items", show: service.RepairShowAway, wantShow: service.RepairShowAway,
			wantOverdue: []string{"late two", "late one"}, wantAway: []string{"due today", "due later", "no due"},
		},
		{name: "unknown show falls back to away", show: "open", wantShow: service.RepairShowAway, wantOverdue: []string{"late two", "late one"}, wantAway: []string{"due today", "due later", "no due"}},
		{name: "done is newest first and keeps archived items", show: service.RepairShowDone, wantShow: service.RepairShowDone, wantDone: []string{"done recent", "done earlier", "done old"}},
		{
			name: "all has every group", show: service.RepairShowAll, wantShow: service.RepairShowAll,
			wantOverdue: []string{"archived late", "late two", "late one"}, wantAway: []string{"due today", "archived away", "due later", "no due"},
			wantDone: []string{"done recent", "done earlier", "done old"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.BuildRepairLedger(service.RepairLedgerInput{Repairs: all, Show: tt.show, Today: today})

			assert.Equal(t, tt.wantShow, got.Show)
			assert.Equal(t, tt.wantOverdue, descriptions(got.Overdue))
			assert.Equal(t, tt.wantAway, descriptions(got.Away))
			assert.Equal(t, tt.wantDone, descriptions(got.Done))
			assert.Equal(t, service.RepairLedgerCounts{Away: 5, Overdue: 2, Done: 3}, got.Counts)
		})
	}
}

func TestUnitRepairDays(t *testing.T) {
	t.Parallel()

	today := dec(12)
	d := func(day int) *time.Time { v := dec(day); return &v }

	tests := []struct {
		name     string
		repair   service.Repair
		wantLate int
		wantLeft int
	}{
		{name: "two days late", repair: service.Repair{DueOn: d(10)}, wantLate: 2, wantLeft: -2},
		{name: "due today", repair: service.Repair{DueOn: d(12)}, wantLate: 0, wantLeft: 0},
		{name: "back in six days", repair: service.Repair{DueOn: d(18)}, wantLate: 0, wantLeft: 6},
		{name: "no due date", repair: service.Repair{}, wantLate: 0, wantLeft: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.wantLate, tt.repair.DaysLate(today))
			assert.Equal(t, tt.wantLeft, tt.repair.DaysLeft(today))
		})
	}
}

func TestUnitRepairServiceCalendarConflicts(t *testing.T) {
	t.Parallel()

	today := dec(12)
	due, planned, afterDue, lateDue := dec(20), dec(15), dec(22), dec(8)
	away := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: uuid.Must(uuid.NewV7()), DueOn: &due}
	overdue := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: uuid.Must(uuid.NewV7()), DueOn: &lateDue}
	noDue := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: uuid.Must(uuid.NewV7())}
	done := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: uuid.Must(uuid.NewV7()), DoneOn: &today}
	wantInput := service.RepairCalendarConflictsInput{ItemIDs: []uuid.UUID{away.ItemID, overdue.ItemID, noDue.ItemID}, From: today}
	conflict := func(day time.Time, name string) service.RepairConflict {
		return service.RepairConflict{
			Date: &day, Kind: service.RepairConflictCalendar,
			Label: fmt.Sprintf("%s · %s", day.Format("Mon 2 Jan"), name), URL: fmt.Sprintf("/calendar?view=week&date=%s", day.Format(time.DateOnly)),
		}
	}

	tests := []struct {
		name    string
		repairs []service.Repair
		setup   func(store *mocks.MockRepairStore)
		want    map[uuid.UUID][]service.RepairConflict
		wantErr bool
	}{
		{
			name:    "caps away jobs at their due date in one batched query",
			repairs: []service.Repair{away, done, overdue, noDue},
			setup: func(store *mocks.MockRepairStore) {
				store.EXPECT().ListRepairCalendarConflicts(mock.Anything, wantInput).Return([]service.RepairCalendarConflictRow{
					{ItemID: away.ItemID, Date: planned, Name: "Office"},
					{ItemID: away.ItemID, Date: afterDue, Name: "Wedding"},
					{ItemID: noDue.ItemID, Date: afterDue, Name: "Dinner"},
				}, nil)
			},
			want: map[uuid.UUID][]service.RepairConflict{
				away.ID:  {conflict(planned, "Office")},
				noDue.ID: {conflict(afterDue, "Dinner")},
			},
		},
		{
			name:    "overdue jobs warn about every planned day from today",
			repairs: []service.Repair{away, done, overdue, noDue},
			setup: func(store *mocks.MockRepairStore) {
				store.EXPECT().ListRepairCalendarConflicts(mock.Anything, wantInput).Return([]service.RepairCalendarConflictRow{
					{ItemID: overdue.ItemID, Date: planned, Name: "Office"},
					{ItemID: overdue.ItemID, Date: afterDue, Name: "Wedding"},
				}, nil)
			},
			want: map[uuid.UUID][]service.RepairConflict{
				overdue.ID: {conflict(planned, "Office"), conflict(afterDue, "Wedding")},
			},
		},
		{
			name:    "no open repairs skips the store",
			repairs: []service.Repair{done},
			setup:   func(*mocks.MockRepairStore) {},
			want:    map[uuid.UUID][]service.RepairConflict{},
		},
		{
			name:    "store error",
			repairs: []service.Repair{away, done, overdue, noDue},
			setup: func(store *mocks.MockRepairStore) {
				store.EXPECT().ListRepairCalendarConflicts(mock.Anything, mock.Anything).Return(nil, errors.New("boom"))
			},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, store := newRepairService(t, today)
			tt.setup(store)

			got, err := svc.CalendarConflicts(t.Context(), tt.repairs)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func descriptions(repairs []service.Repair) []string {
	if len(repairs) == 0 {
		return nil
	}
	out := make([]string, 0, len(repairs))
	for _, r := range repairs {
		out = append(out, r.Description)
	}
	return out
}
