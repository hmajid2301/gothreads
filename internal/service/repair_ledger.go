package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	RepairShowAway = "away"
	RepairShowDone = "done"
	RepairShowAll  = "all"
)

type RepairLedgerInput struct {
	Repairs []Repair
	Show    string
	Today   time.Time
}

type RepairLedgerCounts struct {
	Away, Overdue, Done int
}

type RepairLedger struct {
	Show    string
	Overdue []Repair
	Away    []Repair
	Done    []Repair
	Counts  RepairLedgerCounts
}

func (l RepairLedger) Open() []Repair {
	return slices.Concat(l.Overdue, l.Away)
}

func (l RepairLedger) Empty() bool {
	return len(l.Overdue)+len(l.Away)+len(l.Done) == 0
}

func (r Repair) DaysLate(today time.Time) int {
	if !r.Overdue(today) {
		return 0
	}
	return daysBetween(dateOnly(*r.DueOn), dateOnly(today))
}

func (r Repair) DaysLeft(today time.Time) int {
	if r.DueOn == nil {
		return 0
	}
	return daysBetween(dateOnly(today), dateOnly(*r.DueOn))
}

func BuildRepairLedger(in RepairLedgerInput) RepairLedger {
	show := in.Show
	if show != RepairShowDone && show != RepairShowAll {
		show = RepairShowAway
	}
	var overdue, away, archivedOverdue, archivedAway, done []Repair
	for _, r := range in.Repairs {
		switch {
		case !r.Open():
			done = append(done, r)
		case r.ItemArchived && r.Overdue(in.Today):
			archivedOverdue = append(archivedOverdue, r)
		case r.ItemArchived:
			archivedAway = append(archivedAway, r)
		case r.Overdue(in.Today):
			overdue = append(overdue, r)
		default:
			away = append(away, r)
		}
	}
	counts := RepairLedgerCounts{Away: len(overdue) + len(away), Overdue: len(overdue), Done: len(done)}
	if show == RepairShowAll {
		overdue, away = slices.Concat(overdue, archivedOverdue), slices.Concat(away, archivedAway)
	}
	slices.SortStableFunc(overdue, byDueOn)
	slices.SortStableFunc(away, byDueOn)
	slices.SortStableFunc(done, func(a, b Repair) int { return b.DoneOn.Compare(*a.DoneOn) })

	ledger := RepairLedger{Show: show, Counts: counts}
	if show != RepairShowDone {
		ledger.Overdue, ledger.Away = overdue, away
	}
	if show != RepairShowAway {
		ledger.Done = done
	}
	return ledger
}

func byDueOn(a, b Repair) int {
	switch {
	case a.DueOn == nil && b.DueOn == nil:
		return 0
	case a.DueOn == nil:
		return 1
	case b.DueOn == nil:
		return -1
	}
	return cmp.Compare(a.DueOn.Unix(), b.DueOn.Unix())
}

func (s *RepairService) CalendarConflicts(ctx context.Context, repairs []Repair) (map[uuid.UUID][]RepairConflict, error) {
	today := s.Today(ctx)
	var itemIDs []uuid.UUID
	for _, r := range repairs {
		if r.Open() {
			itemIDs = append(itemIDs, r.ItemID)
		}
	}
	out := map[uuid.UUID][]RepairConflict{}
	if len(itemIDs) == 0 {
		return out, nil
	}
	rows, err := s.store.ListRepairCalendarConflicts(ctx, RepairCalendarConflictsInput{ItemIDs: itemIDs, From: today})
	if err != nil {
		return nil, fmt.Errorf("failed to list calendar conflicts: %w", err)
	}
	byItem := map[uuid.UUID][]RepairCalendarConflictRow{}
	for _, row := range rows {
		byItem[row.ItemID] = append(byItem[row.ItemID], row)
	}
	for _, r := range repairs {
		if !r.Open() {
			continue
		}
		// An overdue job is still away, so every planned day from today on clashes.
		capped := r.DueOn != nil && !r.Overdue(today)
		for _, row := range byItem[r.ItemID] {
			if capped && dateOnly(row.Date).After(dateOnly(*r.DueOn)) {
				continue
			}
			out[r.ID] = append(out[r.ID], repairConflict(RepairConflictRow{Kind: RepairConflictCalendar, Date: &row.Date, Name: row.Name}))
		}
	}
	return out, nil
}
