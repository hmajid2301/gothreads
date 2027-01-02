package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type WearStore struct {
	pool    *pgxpool.Pool
	queries *db.Queries
}

func NewWearStore(pool *pgxpool.Pool) *WearStore {
	return &WearStore{pool: pool, queries: db.New(pool)}
}

func (s *WearStore) CreateWearEvent(ctx context.Context, input service.CreateWearEventInput) (service.WearEvent, error) {
	date := pgtype.Date{Time: input.WornOn, Valid: true}
	var row db.CreateWearEventRow
	err := s.writeCalendarDay(ctx, calendarDayWrite{date: date, apply: func(q *db.Queries) error {
		var err error
		row, err = q.CreateWearEvent(ctx, db.CreateWearEventParams{
			ItemID: input.ItemID,
			WornOn: date,
			Source: string(input.Source),
			Notes:  firstNonEmptyPtr(input.Notes),
		})
		return err
	}})
	if err != nil {
		return service.WearEvent{}, fmt.Errorf("failed to create wear event: %w", mapNotFound(err))
	}

	return service.WearEvent{
		ID:        row.ID,
		UserID:    row.UserID,
		ItemID:    row.ItemID,
		WornOn:    row.WornOn.Time,
		Source:    service.WearSource(row.Source),
		Notes:     ptrToString(row.Notes),
		CreatedAt: timeFromTimestamptz(row.CreatedAt),
		WearCount: int(row.WearCount),
		Laundry:   wearLaundry{wearsSinceWash: row.WearsSinceWash, threshold: row.LaundryThreshold, inherited: row.LaundryInherited, category: row.Category, materials: row.Materials}.laundry(),
		Price:     toMoney(row.PriceMinor, row.Currency),
	}, nil
}

func (s *WearStore) ListItemWearEvents(ctx context.Context, itemID uuid.UUID) ([]service.WearEvent, error) {
	rows, err := s.queries.ListItemWearEvents(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list item wear events: %w", err)
	}

	events := make([]service.WearEvent, len(rows))
	for i, r := range rows {
		events[i] = service.WearEvent{
			ID:         r.ID,
			UserID:     r.UserID,
			ItemID:     r.ItemID,
			WornOn:     r.WornOn.Time,
			Source:     service.WearSource(r.Source),
			OutfitName: ptrToString(r.OutfitName),
			Occasions:  r.Occasions,
			Notes:      ptrToString(r.Notes),
			CreatedAt:  timeFromTimestamptz(r.CreatedAt),
		}
	}
	return events, nil
}

func (s *WearStore) ListItemCoWears(ctx context.Context, itemID uuid.UUID) ([]service.CoWear, error) {
	rows, err := s.queries.ListItemCoWears(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list item co-wears: %w", err)
	}
	out := make([]service.CoWear, len(rows))
	for i, r := range rows {
		item := service.Item{ID: r.ID, Name: r.Name, Category: r.Category, ImageURL: ptrToString(r.ImageUrl)}
		if r.GroupID.Valid {
			item.GroupID = &r.GroupID.UUID
		}
		out[i] = service.CoWear{WornOn: r.WornOn.Time, Item: item}
	}
	return out, nil
}

func (s *WearStore) ListItemWashEvents(ctx context.Context, itemID uuid.UUID) ([]service.WashEvent, error) {
	rows, err := s.queries.ListItemWashEvents(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("failed to list item wash events: %w", err)
	}
	out := make([]service.WashEvent, len(rows))
	for i, r := range rows {
		out[i] = service.WashEvent{ID: r.ID, WashedOn: r.WashedOn.Time, WearsBefore: int(r.WearsBefore)}
	}
	return out, nil
}

func (s *WearStore) DeleteWearEvent(ctx context.Context, input service.DeleteWearEventInput) (service.WearTotals, error) {
	wornOn, err := s.queries.GetWearEventDay(ctx, db.GetWearEventDayParams{WearID: input.WearID, ItemID: input.ItemID})
	if err != nil {
		return service.WearTotals{}, fmt.Errorf("failed to find wear event: %w", mapNotFound(err))
	}
	var row db.DeleteWearEventRow
	err = s.writeCalendarDay(ctx, calendarDayWrite{date: wornOn, apply: func(q *db.Queries) error {
		var err error
		if row, err = q.DeleteWearEvent(ctx, db.DeleteWearEventParams{WearID: input.WearID, ItemID: input.ItemID}); err != nil {
			return err
		}
		if !row.CalendarEntryID.Valid {
			return nil
		}
		return followLoggedPieces(ctx, q, row.CalendarEntryID.UUID)
	}})
	if err != nil {
		return service.WearTotals{}, fmt.Errorf("failed to delete wear event: %w", mapNotFound(err))
	}

	return service.WearTotals{
		WearCount: int(row.WearCount),
		Laundry:   wearLaundry{wearsSinceWash: row.WearsSinceWash, threshold: row.LaundryThreshold, inherited: row.LaundryInherited, category: row.Category, materials: row.Materials}.laundry(),
		Price:     toMoney(row.PriceMinor, row.Currency),
	}, nil
}

func (s *WearStore) MarkItemWashed(ctx context.Context, input service.MarkWashedInput) (service.Laundry, error) {
	row, err := s.queries.MarkItemWashed(ctx, db.MarkItemWashedParams{ItemID: input.ItemID, WashedOn: pgtype.Date{Time: input.WashedOn, Valid: true}})
	if err != nil {
		return service.Laundry{}, fmt.Errorf("failed to mark item washed: %w", mapNotFound(err))
	}

	return wearLaundry{wearsSinceWash: row.WearsSinceWash, threshold: row.LaundryThreshold, inherited: row.LaundryInherited, category: row.Category, materials: row.Materials}.laundry(), nil
}

type wearLaundry struct {
	wearsSinceWash int32
	threshold      int32
	inherited      bool
	category       string
	materials      []byte
}

func (w wearLaundry) laundry() service.Laundry {
	return service.Laundry{
		WearsSinceWash: int(w.wearsSinceWash),
		Threshold: service.EffectiveLaundryThreshold(service.LaundryThresholdInput{
			Resolved: int(w.threshold), Inherited: w.inherited, Category: w.category, Materials: service.DecodeMaterials(w.materials),
		}),
	}
}

func (s *WearStore) ListLastWornDates(ctx context.Context) (map[uuid.UUID]time.Time, error) {
	rows, err := s.queries.ListLastWornDates(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list last worn dates: %w", err)
	}
	out := make(map[uuid.UUID]time.Time, len(rows))
	for _, r := range rows {
		out[r.ItemID] = r.LastWorn.Time
	}
	return out, nil
}

func (s *WearStore) ListOutfitDays(ctx context.Context, from, to time.Time) ([]service.OutfitDay, error) {
	rows, err := s.queries.ListOutfitDays(ctx, db.ListOutfitDaysParams{
		FromDay: pgtype.Date{Time: from, Valid: true},
		ToDay:   pgtype.Date{Time: to, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit days: %w", err)
	}

	itemRows, err := s.queries.ListOutfitDayItems(ctx, db.ListOutfitDayItemsParams{
		FromDay: pgtype.Date{Time: from, Valid: true},
		ToDay:   pgtype.Date{Time: to, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit day items: %w", err)
	}
	occasionRows, err := s.queries.ListOutfitDayOccasions(ctx, db.ListOutfitDayOccasionsParams{
		FromDay: pgtype.Date{Time: from, Valid: true},
		ToDay:   pgtype.Date{Time: to, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit day occasions: %w", err)
	}
	occasionsByEntry := make(map[uuid.UUID][]service.Occasion)
	for _, r := range occasionRows {
		occasionsByEntry[r.EntryID] = append(occasionsByEntry[r.EntryID], toOccasion(r.ID, r.Name, r.ArchivedAt))
	}

	itemsByEntry := make(map[uuid.UUID][]service.Item)
	for _, r := range itemRows {
		item := service.Item{
			ID: r.ID, Name: r.Name, Category: r.Category, ImageURL: ptrToString(r.ImageUrl),
			InWash: r.InWash, AtRepair: r.AtRepair, RepairDueOn: datePtrFromPg(r.RepairDueOn),
			Color: ptrToString(r.Color), ColorSwatch: ptrToString(r.ColorSwatch), OuterwearType: ptrToString(r.OuterwearType),
			Pattern: ptrToString(r.Pattern), OutdoorLayer: r.OutdoorLayer, Materials: service.DecodeMaterials(r.Materials),
			Laundry: wearLaundry{wearsSinceWash: r.WearsSinceWash, threshold: r.LaundryThreshold, inherited: r.LaundryInherited, category: r.Category, materials: r.Materials}.laundry(),
		}
		itemsByEntry[r.EntryID] = append(itemsByEntry[r.EntryID], item)
	}

	days := make([]service.OutfitDay, len(rows))
	for i, r := range rows {
		days[i] = service.OutfitDay{
			ID:            r.ID,
			Label:         ptrToString(r.Label),
			OutfitCover:   r.OutfitCover,
			Day:           r.WornOn.Time,
			OutfitID:      r.OutfitID,
			OutfitName:    r.OutfitName,
			OutfitUnsaved: !r.OutfitSaved,
			Status:        service.OutfitDayStatus(r.Status),
			Items:         itemsByEntry[r.ID],
			Cover:         ptrToString(r.PhotoUrl),
			Occasions:     occasionsByEntry[r.ID],
			OutfitTags:    emptyToNil(r.OutfitTags),
		}
	}
	return days, nil
}

func emptyToNil(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	return tags
}

func (s *WearStore) SetOutfitDay(ctx context.Context, params service.SetOutfitDayParams) (service.OutfitDay, error) {
	date := pgtype.Date{Time: params.Day, Valid: true}
	var row db.SetOutfitDayRow
	var mainID uuid.UUID
	err := s.writeCalendarDay(ctx, calendarDayWrite{date: date, key: params.IdempotencyKey, apply: func(q *db.Queries) error {
		var err error
		if row, err = setCalendarOutfit(ctx, q, params); err != nil {
			return err
		}
		mainID, err = q.ResolveCalendarEntry(ctx, db.ResolveCalendarEntryParams{WornOn: date})
		return err
	}})
	if err != nil {
		return service.OutfitDay{}, fmt.Errorf("failed to set outfit day: %w", mapNotFound(err))
	}
	od := outfitEntryFromWrite(row)
	od.Main = od.ID == mainID
	return od, nil
}

func outfitEntryFromWrite(row db.SetOutfitDayRow) service.OutfitDay {
	return service.OutfitDay{ID: row.ID, Label: ptrToString(row.Label), Day: row.WornOn.Time, OutfitID: row.OutfitID, OutfitName: row.OutfitName, Status: service.OutfitDayStatus(row.Status)}
}

func setCalendarOutfit(ctx context.Context, q *db.Queries, params service.SetOutfitDayParams) (db.SetOutfitDayRow, error) {
	date := pgtype.Date{Time: params.Day, Valid: true}
	if params.Append && params.EntryID == uuid.Nil {
		existing, err := q.GetCalendarEntryForOutfit(ctx, db.GetCalendarEntryForOutfitParams{WornOn: date, OutfitID: params.OutfitID})
		switch {
		case err == nil:
			return keepCalendarOutfit(ctx, q, keptEntry{existing: existing, status: params.Status})
		case !errors.Is(err, pgx.ErrNoRows):
			return db.SetOutfitDayRow{}, err
		}
	}
	first, err := q.ResolveCalendarEntry(ctx, db.ResolveCalendarEntryParams{WornOn: date})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return db.SetOutfitDayRow{}, err
	}
	row, err := q.SetOutfitDay(ctx, db.SetOutfitDayParams{
		WornOn: date, OutfitID: params.OutfitID, Status: string(params.Status), Label: params.Label,
		AppendEntry: params.Append, EntryID: calendarNullableID(params.EntryID),
	})
	if err != nil {
		return db.SetOutfitDayRow{}, err
	}
	if first != uuid.Nil && first != row.ID {
		return row, nil
	}
	if err := q.DropTripLooksOnCalendarDay(ctx, date); err != nil {
		return db.SetOutfitDayRow{}, fmt.Errorf("failed to drop superseded trip looks: %w", err)
	}
	if err := q.DropTripDayDraftsOnCalendarDay(ctx, date); err != nil {
		return db.SetOutfitDayRow{}, fmt.Errorf("failed to drop superseded trip drafts: %w", err)
	}
	return row, nil
}

type keptEntry struct {
	existing db.GetCalendarEntryForOutfitRow
	status   service.OutfitDayStatus
}

func keepCalendarOutfit(ctx context.Context, q *db.Queries, in keptEntry) (db.SetOutfitDayRow, error) {
	if in.existing.Status != string(service.OutfitDayPlanned) || in.status != service.OutfitDayWorn {
		return db.SetOutfitDayRow(in.existing), nil
	}
	row, err := q.ConfirmOutfitDay(ctx, in.existing.ID)
	if err != nil {
		return db.SetOutfitDayRow{}, err
	}
	return db.SetOutfitDayRow(row), nil
}

func (s *WearStore) SetCalendarEntryPieces(ctx context.Context, in service.SetCalendarEntryPiecesInput) (service.OutfitDay, error) {
	var row db.RepointCalendarEntryRow
	err := s.writeCalendarEntry(ctx, calendarEntryWrite{ref: in.Ref, apply: func(q *db.Queries, id uuid.UUID) error {
		outfitID, err := outfitForPieces(ctx, q, entryPieces{entryID: id, itemIDs: in.ItemIDs, name: in.Name})
		if err != nil {
			return err
		}
		row, err = q.RepointCalendarEntry(ctx, db.RepointCalendarEntryParams{EntryID: id, OutfitID: outfitID})
		return err
	}})
	if err != nil {
		return service.OutfitDay{}, fmt.Errorf("failed to set calendar entry pieces: %w", err)
	}
	return outfitEntryFromWrite(db.SetOutfitDayRow(row)), nil
}

type entryPieces struct {
	entryID uuid.UUID
	itemIDs []uuid.UUID
	name    string
}

func outfitForPieces(ctx context.Context, q *db.Queries, in entryPieces) (uuid.UUID, error) {
	current, err := q.GetCalendarEntryOutfit(ctx, in.entryID)
	if err != nil {
		return uuid.Nil, err
	}
	if err := ownPieces(ctx, q, in.itemIDs); err != nil {
		return uuid.Nil, err
	}
	currentIDs, err := q.ListOutfitItemIDs(ctx, current.OutfitID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to list outfit items: %w", err)
	}
	if sameIDSet(currentIDs, in.itemIDs) {
		return current.OutfitID, nil
	}
	return piecesOutfit(ctx, q, piecesOutfitInput{owner: current.UserID, itemIDs: in.itemIDs, name: in.name, seasons: current.Seasons, tags: current.Tags})
}

func ownPieces(ctx context.Context, q *db.Queries, itemIDs []uuid.UUID) error {
	own, err := q.CountOwnItems(ctx, itemIDs)
	if err != nil {
		return fmt.Errorf("failed to check pieces: %w", err)
	}
	if len(itemIDs) == 0 || int(own) != len(itemIDs) {
		return service.ErrNotFound
	}
	return nil
}

type piecesOutfitInput struct {
	owner   uuid.UUID
	itemIDs []uuid.UUID
	name    string
	seasons []string
	tags    []string
}

func piecesOutfit(ctx context.Context, q *db.Queries, in piecesOutfitInput) (uuid.UUID, error) {
	existing, err := q.FindOutfitWithItems(ctx, db.FindOutfitWithItemsParams{ItemIds: in.itemIDs, UserID: in.owner, IncludeUnsaved: true})
	switch {
	case err == nil:
		return existing.ID, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, fmt.Errorf("failed to find outfit with pieces: %w", err)
	}
	created, err := q.CreateOutfit(ctx, db.CreateOutfitParams{
		UserID: in.owner, Name: in.name, Seasons: nonNil(in.seasons), Tags: nonNil(in.tags), ItemIds: in.itemIDs, Unsaved: true,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to create outfit for pieces: %w", err)
	}
	return created.ID, nil
}

func (s *WearStore) AddCalendarPieces(ctx context.Context, in service.AddCalendarPiecesInput) (service.OutfitDay, error) {
	date := pgtype.Date{Time: in.Day, Valid: true}
	var row db.SetOutfitDayRow
	var mainID uuid.UUID
	err := s.writeCalendarDay(ctx, calendarDayWrite{date: date, apply: func(q *db.Queries) error {
		if err := ownPieces(ctx, q, in.ItemIDs); err != nil {
			return err
		}
		outfitID, err := piecesOutfit(ctx, q, piecesOutfitInput{owner: in.Owner, itemIDs: in.ItemIDs, name: in.Name, tags: in.Tags})
		if err != nil {
			return err
		}
		if row, err = setCalendarOutfit(ctx, q, service.SetOutfitDayParams{Day: in.Day, OutfitID: outfitID, Status: in.Status, Append: true}); err != nil {
			return err
		}
		if len(in.OccasionIDs) > 0 {
			if err := q.DeleteOutfitDayOccasions(ctx, row.ID); err != nil {
				return err
			}
			if err := q.InsertOutfitDayOccasions(ctx, db.InsertOutfitDayOccasionsParams{EntryID: row.ID, OccasionIds: in.OccasionIDs}); err != nil {
				return err
			}
		}
		mainID, err = q.ResolveCalendarEntry(ctx, db.ResolveCalendarEntryParams{WornOn: date})
		return err
	}})
	if err != nil {
		return service.OutfitDay{}, fmt.Errorf("failed to add calendar pieces: %w", mapNotFound(err))
	}
	od := outfitEntryFromWrite(row)
	od.Main = od.ID == mainID
	return od, nil
}

// A worn day must show what was logged, so it moves to the outfit of its remaining wears.
func followLoggedPieces(ctx context.Context, q *db.Queries, entryID uuid.UUID) error {
	rows, err := q.ListEntryWornItems(ctx, entryID)
	if err != nil {
		return fmt.Errorf("failed to list logged pieces: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	items := make([]service.Item, len(rows))
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
		items[i] = service.Item{
			ID: r.ID, Name: r.Name, Category: r.Category, AccessoryType: ptrToString(r.AccessoryType),
			OuterwearType: ptrToString(r.OuterwearType), OutdoorLayer: r.OutdoorLayer,
		}
	}
	outfitID, err := outfitForPieces(ctx, q, entryPieces{entryID: entryID, itemIDs: ids, name: service.DefaultOutfitName(items)})
	if err != nil {
		return err
	}
	_, err = q.RepointCalendarEntry(ctx, db.RepointCalendarEntryParams{EntryID: entryID, OutfitID: outfitID})
	return err
}

func sameIDSet(a, b []uuid.UUID) bool {
	seen := make(map[uuid.UUID]bool, len(a))
	for _, id := range a {
		seen[id] = true
	}
	other := make(map[uuid.UUID]bool, len(b))
	for _, id := range b {
		if !seen[id] {
			return false
		}
		other[id] = true
	}
	return len(other) == len(seen)
}

func (s *WearStore) ConfirmOutfitDay(ctx context.Context, day time.Time) (service.OutfitDay, error) {
	return s.ConfirmCalendarEntry(ctx, service.ConfirmCalendarEntryInput{Ref: service.EntryRef{Day: day}})
}

func (s *WearStore) ConfirmCalendarEntry(ctx context.Context, in service.ConfirmCalendarEntryInput) (service.OutfitDay, error) {
	var row db.ConfirmOutfitDayRow
	err := s.writeCalendarEntry(ctx, calendarEntryWrite{ref: in.Ref, key: in.IdempotencyKey, apply: func(q *db.Queries, id uuid.UUID) error {
		var err error
		row, err = q.ConfirmOutfitDay(ctx, id)
		return err
	}})
	if err != nil {
		return service.OutfitDay{}, fmt.Errorf("failed to confirm outfit day: %w", err)
	}
	return outfitEntryFromWrite(db.SetOutfitDayRow(row)), nil
}

func (s *WearStore) ClearOutfitDay(ctx context.Context, day time.Time) error {
	return s.ClearCalendarEntry(ctx, service.EntryRef{Day: day})
}

func (s *WearStore) ClearCalendarEntry(ctx context.Context, ref service.EntryRef) error {
	err := s.writeCalendarEntry(ctx, calendarEntryWrite{ref: ref, apply: func(q *db.Queries, id uuid.UUID) error {
		return q.ClearOutfitDay(ctx, id)
	}})
	if err != nil && (ref.ID != uuid.Nil || !errors.Is(err, service.ErrNotFound)) {
		return fmt.Errorf("failed to clear outfit day: %w", err)
	}
	return nil
}

func (s *WearStore) SetOutfitDayOccasions(ctx context.Context, day time.Time, occasionIDs []uuid.UUID) error {
	return s.SetCalendarEntryOccasions(ctx, service.SetCalendarEntryOccasionsInput{Ref: service.EntryRef{Day: day}, OccasionIDs: occasionIDs})
}

func (s *WearStore) SetCalendarEntryOccasions(ctx context.Context, in service.SetCalendarEntryOccasionsInput) error {
	err := s.writeCalendarEntry(ctx, calendarEntryWrite{ref: in.Ref, apply: func(q *db.Queries, id uuid.UUID) error {
		if err := q.DeleteOutfitDayOccasions(ctx, id); err != nil {
			return err
		}
		return q.InsertOutfitDayOccasions(ctx, db.InsertOutfitDayOccasionsParams{EntryID: id, OccasionIds: in.OccasionIDs})
	}})
	if err != nil {
		return fmt.Errorf("failed to set outfit day occasions: %w", err)
	}
	return nil
}

type calendarDayWrite struct {
	date  pgtype.Date
	key   uuid.UUID
	apply func(*db.Queries) error
}

func (s *WearStore) writeCalendarDay(ctx context.Context, write calendarDayWrite) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		if err := q.LockCalendarDay(ctx, write.date); err != nil {
			return fmt.Errorf("failed to lock calendar day: %w", err)
		}
		if err := claimIdempotencyKey(ctx, q, write.key); err != nil {
			return err
		}
		// Use a fresh snapshot after acquiring the lock.
		return write.apply(q)
	})
}

type calendarEntryWrite struct {
	ref   service.EntryRef
	key   uuid.UUID
	apply func(*db.Queries, uuid.UUID) error
}

func calendarNullableID(id uuid.UUID) uuid.NullUUID {
	return uuid.NullUUID{UUID: id, Valid: id != uuid.Nil}
}

func (s *WearStore) writeCalendarEntry(ctx context.Context, in calendarEntryWrite) error {
	date := pgtype.Date{Time: in.ref.Day, Valid: true}
	err := s.writeCalendarDay(ctx, calendarDayWrite{date: date, key: in.key, apply: func(q *db.Queries) error {
		id, err := q.ResolveCalendarEntry(ctx, db.ResolveCalendarEntryParams{WornOn: date, EntryID: calendarNullableID(in.ref.ID)})
		if err != nil {
			return err
		}
		return in.apply(q, id)
	}})
	return mapNotFound(err)
}

func (s *WearStore) UnlogCalendarEntry(ctx context.Context, ref service.EntryRef) (service.UnlogOutcome, error) {
	var outcome service.UnlogOutcome
	err := s.writeCalendarEntry(ctx, calendarEntryWrite{ref: ref, apply: func(q *db.Queries, id uuid.UUID) error {
		state, err := q.GetOutfitDayLogState(ctx, id)
		if err != nil {
			return err
		}
		switch {
		case state.Status != string(service.OutfitDayWorn):
			return service.ErrOutfitDayNotWorn
		case state.LoggedFromPlan:
			outcome = service.UnlogBackToPlanned
			return q.RevertOutfitDayToPlanned(ctx, id)
		default:
			outcome = service.UnlogRemoved
			return q.ClearOutfitDay(ctx, id)
		}
	}})
	if err != nil {
		return 0, fmt.Errorf("failed to unlog outfit day: %w", err)
	}
	return outcome, nil
}

func (s *WearStore) SetCalendarEntryMain(ctx context.Context, ref service.EntryRef) error {
	err := s.writeCalendarEntry(ctx, calendarEntryWrite{ref: ref, apply: func(q *db.Queries, id uuid.UUID) error {
		if err := q.ClearCalendarDayMain(ctx, pgtype.Date{Time: ref.Day, Valid: true}); err != nil {
			return err
		}
		return q.SetCalendarEntryMain(ctx, id)
	}})
	if err != nil {
		return fmt.Errorf("failed to set main calendar entry: %w", err)
	}
	return nil
}

func (s *WearStore) SetOutfitDayPhoto(ctx context.Context, day time.Time, photoURL string) error {
	return s.SetCalendarEntryPhoto(ctx, service.SetCalendarEntryPhotoInput{Ref: service.EntryRef{Day: day}, PhotoURL: photoURL})
}

func (s *WearStore) SetCalendarEntryPhoto(ctx context.Context, in service.SetCalendarEntryPhotoInput) error {
	err := s.writeCalendarEntry(ctx, calendarEntryWrite{ref: in.Ref, apply: func(q *db.Queries, id uuid.UUID) error {
		_, err := q.SetOutfitDayPhoto(ctx, db.SetOutfitDayPhotoParams{EntryID: id, PhotoUrl: in.PhotoURL})
		return err
	}})
	if err != nil {
		return fmt.Errorf("failed to set outfit day photo: %w", err)
	}
	return nil
}

func (s *WearStore) ClearOutfitDayPhoto(ctx context.Context, day time.Time) error {
	return s.ClearCalendarEntryPhoto(ctx, service.EntryRef{Day: day})
}

func (s *WearStore) ClearCalendarEntryPhoto(ctx context.Context, ref service.EntryRef) error {
	err := s.writeCalendarEntry(ctx, calendarEntryWrite{ref: ref, apply: func(q *db.Queries, id uuid.UUID) error {
		return q.ClearOutfitDayPhoto(ctx, id)
	}})
	if err != nil && (ref.ID != uuid.Nil || !errors.Is(err, service.ErrNotFound)) {
		return fmt.Errorf("failed to clear outfit day photo: %w", err)
	}
	return nil
}

func (s *WearStore) ListItemWearsSince(ctx context.Context, from time.Time) ([]service.ItemWear, error) {
	rows, err := s.queries.ListItemWearsSince(ctx, pgtype.Date{Time: from, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("failed to list item wears: %w", err)
	}
	out := make([]service.ItemWear, 0, len(rows))
	for _, r := range rows {
		out = append(out, service.ItemWear{ItemID: r.ItemID, WornOn: r.WornOn.Time})
	}
	return out, nil
}

func (s *WearStore) ListOutfitWearsSince(ctx context.Context, from time.Time) ([]service.OutfitWear, error) {
	rows, err := s.queries.ListOutfitWearsSince(ctx, pgtype.Date{Time: from, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("failed to list outfit wears: %w", err)
	}
	var out []service.OutfitWear
	for _, r := range rows {
		out = append(out, service.OutfitWear{OutfitID: r.OutfitID, WornOn: r.WornOn.Time})
	}
	return out, nil
}
