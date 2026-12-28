package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	"gothreads/internal/store/db"
	storequeue "gothreads/internal/store/queue"
)

type ImportStore struct {
	pool  *pgxpool.Pool
	queue *storequeue.Store
}

func NewImportStore(pool *pgxpool.Pool, queue *storequeue.Store) *ImportStore {
	return &ImportStore{pool: pool, queue: queue}
}

func (s *ImportStore) CreateImport(ctx context.Context, in service.CreateImportInput) (service.Import, error) {
	summary, err := json.Marshal(in.Summary)
	if err != nil {
		return service.Import{}, fmt.Errorf("failed to encode import summary: %w", err)
	}
	row, err := db.New(s.pool).CreateImport(ctx, db.CreateImportParams{ID: in.ID, ZipKey: in.ZipKey, Summary: summary})
	if err != nil {
		return service.Import{}, fmt.Errorf("failed to insert import: %w", err)
	}
	return toImport(row)
}

func (s *ImportStore) GetImport(ctx context.Context, id uuid.UUID) (service.Import, error) {
	row, err := db.New(s.pool).GetImport(ctx, id)
	if err != nil {
		return service.Import{}, mapNotFound(err)
	}
	return toImport(row)
}

func (s *ImportStore) ListImportBackups(ctx context.Context) ([]service.Import, error) {
	rows, err := db.New(s.pool).ListImportBackups(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list import backups: %w", err)
	}
	out := make([]service.Import, 0, len(rows))
	for _, row := range rows {
		imp, err := toImport(row)
		if err != nil {
			return nil, err
		}
		out = append(out, imp)
	}
	return out, nil
}

func (s *ImportStore) StartImport(ctx context.Context, id uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		row, err := q.GetImport(ctx, id)
		if err != nil {
			return mapNotFound(err)
		}
		n, err := q.StartImport(ctx, id)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return service.ErrImportRunning
			}
			return fmt.Errorf("failed to lock import: %w", err)
		}
		if n == 0 {
			return service.ErrImportNotReady
		}
		_, err = s.queue.EnqueueTx(ctx, tx, storequeue.EnqueueInput{
			Kind:    service.ImportJobKind,
			Payload: jobpayloads.AccountImportJob{UserID: row.UserID, ImportID: id},
			UserID:  row.UserID.String(),
			Options: storequeue.EnqueueOptions{MaxAttempts: 1},
		})
		if err != nil {
			return fmt.Errorf("failed to enqueue import: %w", err)
		}
		return nil
	})
}

func (s *ImportStore) SetImportStage(ctx context.Context, id uuid.UUID, step service.ImportStep) error {
	n, err := db.New(s.pool).SetImportStage(ctx, db.SetImportStageParams{ID: id, Stage: string(step)})
	if err != nil {
		return fmt.Errorf("failed to set import stage: %w", err)
	}
	if n == 0 {
		return service.ErrImportNotRunning
	}
	return nil
}

func (s *ImportStore) SetImportBackup(ctx context.Context, in service.SetImportBackupInput) error {
	err := db.New(s.pool).SetImportBackup(ctx, db.SetImportBackupParams{
		ID: in.ID, BackupKey: in.Key, BackupExpiresAt: pgtype.Timestamptz{Time: in.ExpiresAt, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("failed to set import backup: %w", err)
	}
	return nil
}

func (s *ImportStore) FinishImport(ctx context.Context, in service.FinishImportInput) error {
	n, err := db.New(s.pool).FinishImport(ctx, db.FinishImportParams{
		ID: in.ID, Status: string(in.Status), Stage: string(in.Stage), Error: in.Error, ZipKey: in.ZipKey,
	})
	if err != nil {
		return fmt.Errorf("failed to finish import: %w", err)
	}
	if n == 0 {
		return service.ErrImportNotRunning
	}
	return nil
}

func (s *ImportStore) ImportRunning(ctx context.Context) (bool, error) {
	running, err := db.New(s.pool).ImportRunning(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to check for a running import: %w", err)
	}
	return running, nil
}

func (s *ImportStore) ImageKeys(ctx context.Context) ([]string, error) {
	return imageKeys(ctx, db.New(s.pool))
}

var importKeepJobKinds = []string{service.ImportJobKind, service.AccountPurgeKeysJobKind, service.AccountPurgeStorageJobKind}

func (s *ImportStore) CancelUserJobs(ctx context.Context, userID uuid.UUID) (int, error) {
	ids, err := db.New(s.pool).ListUserActiveRiverJobs(ctx, db.ListUserActiveRiverJobsParams{UserID: userID.String(), KeepKinds: importKeepJobKinds})
	if err != nil {
		return 0, fmt.Errorf("failed to list active jobs: %w", err)
	}
	for _, id := range ids {
		if _, err := s.queue.Cancel(ctx, id); err != nil {
			return 0, fmt.Errorf("failed to cancel job %d: %w", id, err)
		}
	}
	return len(ids), nil
}

func (s *ImportStore) ListImportCleanup(ctx context.Context, batch int) ([]service.ImportCleanupTask, error) {
	rows, err := db.New(s.pool).ListImportCleanup(ctx, int32(batch))
	if err != nil {
		return nil, fmt.Errorf("failed to list import cleanup: %w", err)
	}
	out := make([]service.ImportCleanupTask, len(rows))
	for i, r := range rows {
		out[i] = service.ImportCleanupTask{ID: r.ID, UserID: r.UserID, Work: service.ImportCleanupWork(r.Work)}
	}
	return out, nil
}

func (s *ImportStore) DeleteStaleImport(ctx context.Context, id uuid.UUID) error {
	if err := db.New(s.pool).DeleteStaleImport(ctx, id); err != nil {
		return fmt.Errorf("failed to delete stale import: %w", err)
	}
	return nil
}

func (s *ImportStore) ClearImportBackup(ctx context.Context, id uuid.UUID) error {
	if err := db.New(s.pool).ClearImportBackup(ctx, id); err != nil {
		return fmt.Errorf("failed to clear import backup: %w", err)
	}
	return nil
}

func (s *ImportStore) FailStuckImport(ctx context.Context, id uuid.UUID) (bool, error) {
	n, err := db.New(s.pool).FailStuckImport(ctx, id)
	if err != nil {
		return false, fmt.Errorf("failed to fail stuck import: %w", err)
	}
	return n > 0, nil
}

func toImport(row db.Import) (service.Import, error) {
	imp := service.Import{
		ID: row.ID, Status: service.ImportStatus(row.Status), Stage: service.ImportStep(row.Stage),
		ZipKey: row.ZipKey, BackupKey: row.BackupKey, Error: row.Error, CreatedAt: timeFromTimestamptz(row.CreatedAt),
		FinishedAt: timePtr(row.FinishedAt), BackupExpiresAt: timePtr(row.BackupExpiresAt),
	}
	if len(row.Summary) > 0 {
		if err := json.Unmarshal(row.Summary, &imp.Summary); err != nil {
			return service.Import{}, fmt.Errorf("failed to decode import summary: %w", err)
		}
	}
	return imp, nil
}

func (s *ImportStore) ReplaceAccount(ctx context.Context, in service.ReplaceAccountInput) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		r := &replacer{q: db.New(tx), e: &in.Export}
		if err := r.run(ctx); err != nil {
			return err
		}
		return enqueuePurgeKeys(ctx, tx, s.queue, enqueuePurgeKeysInput{UserID: in.UserID, Keys: in.PurgeKeys})
	})
}

type replacer struct {
	q            *db.Queries
	e            *service.Export
	tasteEnabled bool
}

func (r *replacer) run(ctx context.Context) error {
	steps := []struct {
		name string
		fn   func(context.Context) error
	}{
		{"wipe", r.wipe},
		{"settings", r.settings},
		{"occasions", r.occasions},
		{"items", r.items},
		{"item photos", r.itemPhotos},
		{"fit", r.fit},
		{"item links", r.itemLinks},
		{"repairs", r.repairs},
		{"outfits", r.outfits},
		{"calendar", r.calendar},
		{"wear history", r.wears},
		{"wash events", r.washes},
		{"colour overrides", r.colourOverrides},
		{"insight states", r.insightStates},
		{"duplicate dismissals", r.dismissals},
		{"collections", r.collections},
		{"trips", r.trips},
		{"wishlist", r.wishlist},
		{"ai ratings", r.ratings},
		{"wear counts", func(ctx context.Context) error { return r.q.RecomputeWearCounts(ctx) }},
	}
	for _, st := range steps {
		if err := st.fn(ctx); err != nil {
			return fmt.Errorf("failed to import %s: %w", st.name, err)
		}
	}
	return nil
}

func (r *replacer) wipe(ctx context.Context) error {
	q := r.q
	if err := q.LockUserSettingsForReplace(ctx); err != nil {
		return fmt.Errorf("failed to lock settings: %w", err)
	}
	current, err := q.GetTastePrompt(ctx)
	if err != nil {
		return fmt.Errorf("failed to read taste setting: %w", err)
	}
	r.tasteEnabled = current.Enabled
	for _, wipe := range []func(context.Context) error{
		q.WipeUserShareLinks, q.WipeUserWashEvents, q.WipeUserWearHistory, q.WipeUserOutfitDayOccasions, q.WipeUserOutfitDayItems,
		q.WipeUserOutfitDays, q.WipeUserTrips, q.WipeUserWants, q.WipeUserCollectionItems, q.WipeUserCollections,
		q.WipeUserColourOverrides, q.WipeUserInsightStates, q.WipeUserRepairPhotos, q.WipeUserRepairs, q.WipeUserFitEvents, q.WipeUserFitPhotos,
		q.WipeUserFitRules, q.WipeUserFitChecks, q.WipeUserFitGuides, q.WipeUserItemPhotos, q.WipeUserOutfitPhotos,
		q.WipeUserOutfitTags, q.WipeUserOutfits, q.WipeUserItemEmbeddings, q.WipeUserItems, q.WipeUserOccasions,
		q.WipeUserJobs, q.WipeUserBodyMeasurements, q.WipeUserMySizes, q.WipeUserCategoryLaundryThresholds, q.WipeUserSettings, q.WipeUserDayWeather, q.WipeUserWeatherArchiveAttempts,
	} {
		if err := wipe(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (r *replacer) settings(ctx context.Context) error {
	s := r.e.Settings
	if err := r.q.ImportUserLaundryThreshold(ctx, int32(max(s.LaundryThreshold, 1))); err != nil {
		return err
	}
	units := r.e.Sizes.Units
	if units == "" {
		units = string(service.UnitsMetric)
	}
	params := db.ImportUserSettingsParams{BuilderHideAccessories: s.BuilderHideAccessories, Units: units, MinFit: int16(s.MinFit)}
	if r.e.Version < 2 {
		params.BuilderHideAccessories = true
	}
	if r.e.Version < 3 {
		params.MinFit = int16(service.FitWearable)
	}
	params.TasteEnabled = r.tasteEnabled
	if s.TasteEnabled != nil {
		params.TasteEnabled = *s.TasteEnabled
	}
	if s.Location != nil {
		params.LocationName, params.Latitude, params.Longitude = &s.Location.Name, &s.Location.Latitude, &s.Location.Longitude
		params.LocationTimezone = optionalString(s.Location.Timezone)
	}
	if err := r.q.ImportUserSettings(ctx, params); err != nil {
		return err
	}
	for category, threshold := range s.CategoryLaundryThresholds {
		if err := r.q.ImportCategoryLaundryThreshold(ctx, db.ImportCategoryLaundryThresholdParams{Category: category, Threshold: int32(threshold)}); err != nil {
			return err
		}
	}
	for _, m := range r.e.Sizes.Measurements {
		if err := r.q.ImportBodyMeasurement(ctx, db.ImportBodyMeasurementParams{Kind: m.Kind, Value: int32(m.Value), UpdatedAt: tsOrNow(m.UpdatedAt)}); err != nil {
			return err
		}
	}
	for _, m := range r.e.Sizes.MySizes {
		if err := r.q.ImportMySize(ctx, db.ImportMySizeParams{Category: m.Category, SizeSystem: m.System, SizeValue: m.Value, Brand: m.Brand}); err != nil {
			return err
		}
	}
	return nil
}

func (r *replacer) occasions(ctx context.Context) error {
	for _, o := range r.e.Occasions {
		params := db.ImportOccasionParams{ID: o.ID, Name: o.Name}
		if o.Archived {
			params.ArchivedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
		}
		if err := r.q.ImportOccasion(ctx, params); err != nil {
			return err
		}
	}
	return nil
}

func (r *replacer) items(ctx context.Context) error {
	for _, it := range r.e.Items {
		materials, err := json.Marshal(nonNil(it.Materials))
		if err != nil {
			return err
		}
		care, err := json.Marshal(nonNil(it.CareInstructions))
		if err != nil {
			return err
		}
		params := db.ImportItemParams{
			ID: it.ID, Name: it.Name, Description: firstNonEmptyPtr(it.Description), Category: it.Category,
			AccessoryType: firstNonEmptyPtr(it.AccessoryType), OuterwearType: firstNonEmptyPtr(it.OuterwearType),
			Brand: firstNonEmptyPtr(it.Brand), Color: firstNonEmptyPtr(it.Color), ColorSwatch: firstNonEmptyPtr(it.ColorSwatch),
			SizeExtra: []byte("[]"), Materials: materials, WashingDetails: firstNonEmptyPtr(it.WashingDetails),
			CareInstructions: care, CareAi: firstNonEmptyPtr(it.CareAI), SourceUrl: firstNonEmptyPtr(it.SourceURL),
			Retailer:   firstNonEmptyPtr(it.Retailer),
			AcquiredOn: dateParam(it.AcquiredOn), WearsSinceWash: int32(it.WearsSinceWash), OutdoorLayer: it.OutdoorLayer,
			Favourite: it.Favourite, Seasons: nonNil(it.Seasons), IsDraft: it.IsDraft, InWash: it.InWash, InWashSince: tsPtr(it.InWashSince),
			ArchivedAt: tsPtr(it.ArchivedAt), ArchivedNote: firstNonEmptyPtr(it.ArchivedNote),
			ArchiveDestination: firstNonEmptyPtr(it.ArchiveDestination), ArchiveWhy: firstNonEmptyPtr(it.ArchiveWhy),
			LeftOn: dateParam(it.LeftOn), Formality: firstNonEmptyPtr(it.Formality), FormalityReviewedAt: tsPtr(it.FormalityReviewedAt),
			CreatedAt: tsOrNow(it.CreatedAt), UpdatedAt: tsOrNow(it.UpdatedAt),
		}
		if it.Image != nil && it.Image.Key != "" {
			params.ImageUrl = toPtr(fmt.Sprintf("/images/%s", it.Image.Key))
		}
		if it.Size != nil {
			params.SizeSystem, params.SizeValue = &it.Size.System, &it.Size.Value
			params.SizeFit, params.SizeFitNote = firstNonEmptyPtr(it.Size.Fit), firstNonEmptyPtr(it.Size.FitNote)
			if params.SizeExtra, err = json.Marshal(nonNil(it.Size.Extra)); err != nil {
				return err
			}
		}
		if it.Price != nil {
			params.PriceMinor, params.Currency = &it.Price.Minor, &it.Price.Currency
		}
		if it.ArchiveAmount != nil {
			params.ArchiveAmountMinor, params.ArchiveCurrency = &it.ArchiveAmount.Minor, &it.ArchiveAmount.Currency
		}
		if it.LaundryThreshold != nil {
			params.LaundryThreshold = toPtr(int32(*it.LaundryThreshold))
		}
		if it.Fit != nil {
			params.FitLevel, params.FitSetBy = toPtr(int16(it.Fit.Level)), &it.Fit.SetBy
			params.FitSetAt = tsOrNow(it.Fit.SetAt)
		}
		if err := r.q.ImportItem(ctx, params); err != nil {
			return err
		}
	}
	return nil
}

func (r *replacer) itemPhotos(ctx context.Context) error {
	for _, it := range r.e.Items {
		for _, p := range it.Photos {
			if p.Key == "" {
				continue
			}
			if err := r.q.ImportItemPhoto(ctx, db.ImportItemPhotoParams{ID: p.ID, ItemID: it.ID, ImageUrl: fmt.Sprintf("/images/%s", p.Key)}); err != nil {
				return err
			}
		}
		for _, p := range it.FitPhotos {
			if p.Image.Key == "" {
				continue
			}
			if err := r.q.ImportFitPhoto(ctx, db.ImportFitPhotoParams{ItemID: it.ID, Pose: p.Pose, ImageKey: p.Image.Key}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *replacer) fit(ctx context.Context) error {
	f := r.e.Fit
	kept := map[uuid.UUID]bool{}
	for _, g := range f.Guides {
		params := db.ImportFitGuideParams{
			ID: g.ID, Category: g.Category, ItemID: nullUUID(g.ItemID), Kind: g.Kind, Url: firstNonEmptyPtr(g.URL),
			Title: g.Title, Content: firstNonEmptyPtr(g.Content), CreatedAt: tsOrNow(g.CreatedAt),
		}
		if g.Image != nil && g.Image.Key != "" {
			params.ImageKey = &g.Image.Key
		}
		if g.Kind == "photo" && params.ImageKey == nil {
			continue
		}
		kept[g.ID] = true
		if err := r.q.ImportFitGuide(ctx, params); err != nil {
			return err
		}
	}
	for _, rule := range f.Rules {
		guide := rule.GuideID
		if guide != nil && !kept[*guide] {
			guide = nil
		}
		if err := r.q.ImportFitRule(ctx, db.ImportFitRuleParams{
			ID: rule.ID, Category: rule.Category, Position: int32(rule.Position), Name: rule.Name, Rule: rule.Rule,
			GuideID: nullUUID(guide), CreatedAt: tsOrNow(rule.CreatedAt),
		}); err != nil {
			return err
		}
	}
	for _, c := range f.Checks {
		if err := r.q.ImportFitCheck(ctx, db.ImportFitCheckParams{
			ID: c.ID, ItemID: c.ItemID, Status: c.Status, Level: int16Ptr(c.Level), Verdict: firstNonEmptyPtr(c.Verdict),
			Tip: firstNonEmptyPtr(c.Tip), Findings: jsonOr(c.Findings, "[]"), Rules: jsonOr(c.Rules, "[]"),
			SavedLevel: int16Ptr(c.SavedLevel), CreatedAt: tsOrNow(c.CreatedAt), FinishedAt: tsPtr(c.FinishedAt),
		}); err != nil {
			return err
		}
	}
	for _, ev := range f.Events {
		if err := r.q.ImportFitEvent(ctx, db.ImportFitEventParams{
			ID: ev.ID, ItemID: ev.ItemID, Level: int16Ptr(ev.Level), SetBy: firstNonEmptyPtr(ev.SetBy),
			CheckID: nullUUID(ev.CheckID), CreatedAt: tsOrNow(ev.CreatedAt),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *replacer) itemLinks(ctx context.Context) error {
	for _, it := range r.e.Items {
		if it.GroupID == nil && it.FitCheckID == nil {
			continue
		}
		if err := r.q.ImportItemLinks(ctx, db.ImportItemLinksParams{ID: it.ID, GroupID: nullUUID(it.GroupID), FitCheckID: nullUUID(it.FitCheckID)}); err != nil {
			return err
		}
	}
	return nil
}

func (r *replacer) repairs(ctx context.Context) error {
	for _, rp := range r.e.Repairs {
		params := db.ImportRepairParams{
			ID: rp.ID, ItemID: rp.ItemID, Kind: rp.Kind, Description: rp.Description, DoneBy: firstNonEmptyPtr(rp.DoneBy),
			DroppedOn: dateParam(rp.DroppedOn), DueOn: dateParam(rp.DueOn), DoneOn: dateParam(rp.DoneOn),
			CreatedAt: tsOrNow(rp.CreatedAt), UpdatedAt: tsOrNow(rp.UpdatedAt),
		}
		if rp.Cost != nil {
			params.CostMinor, params.Currency = &rp.Cost.Minor, &rp.Cost.Currency
		}
		if err := r.q.ImportRepair(ctx, params); err != nil {
			return err
		}
		for _, p := range rp.Photos {
			if p.Image.Key == "" {
				continue
			}
			if err := r.q.ImportRepairPhoto(ctx, db.ImportRepairPhotoParams{ID: p.Image.ID, RepairID: rp.ID, Stage: p.Stage, ImageUrl: fmt.Sprintf("/images/%s", p.Image.Key)}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *replacer) outfits(ctx context.Context) error {
	for _, o := range r.e.Outfits {
		var rating *int16
		if o.ManualRating != nil {
			rating = toPtr(int16(*o.ManualRating))
		}
		if err := r.q.ImportOutfit(ctx, db.ImportOutfitParams{
			ID: o.ID, Name: o.Name, Description: firstNonEmptyPtr(o.Description), Favourite: o.Favourite,
			Seasons: nonNil(o.Seasons), IsDraft: o.IsDraft, ManualRating: rating, CreatedAt: tsOrNow(o.CreatedAt),
		}); err != nil {
			return err
		}
		for _, it := range o.Items {
			if err := r.q.ImportOutfitItem(ctx, db.ImportOutfitItemParams{OutfitID: o.ID, ItemID: it.ItemID, Position: int32(it.Position)}); err != nil {
				return err
			}
		}
		for _, tag := range o.Tags {
			if err := r.q.ImportOutfitTag(ctx, db.ImportOutfitTagParams{OutfitID: o.ID, Tag: tag}); err != nil {
				return err
			}
		}
		for _, p := range o.Photos {
			if p.Key == "" {
				continue
			}
			if err := r.q.ImportOutfitPhoto(ctx, db.ImportOutfitPhotoParams{ID: p.ID, OutfitID: o.ID, ImageUrl: fmt.Sprintf("/images/%s", p.Key)}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *replacer) calendar(ctx context.Context) error {
	base := time.Now()
	for i, d := range r.e.Calendar {
		params := db.ImportOutfitDayParams{
			ID: d.ID, WornOn: dateParam(d.Date), OutfitID: d.OutfitID, Status: d.Status, Label: firstNonEmptyPtr(d.Label),
			IsMain: d.Main, CreatedAt: calendarCreatedAt(d.CreatedAt, base, i),
		}
		if d.Photo != nil && d.Photo.Key != "" {
			params.PhotoUrl = toPtr(fmt.Sprintf("/images/%s", d.Photo.Key))
		}
		if err := r.q.ImportOutfitDay(ctx, params); err != nil {
			return err
		}
		for pos, itemID := range d.ItemIDs {
			if err := r.q.ImportOutfitDayItem(ctx, db.ImportOutfitDayItemParams{EntryID: d.ID, ItemID: itemID, Position: int32(pos)}); err != nil {
				return err
			}
		}
		for _, occasionID := range d.OccasionIDs {
			if err := r.q.ImportOutfitDayOccasion(ctx, db.ImportOutfitDayOccasionParams{EntryID: d.ID, OccasionID: occasionID}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *replacer) wears(ctx context.Context) error {
	for _, w := range r.e.WearHistory {
		if err := r.q.ImportWear(ctx, db.ImportWearParams{
			ID: w.ID, ItemID: w.ItemID, WornOn: dateParam(w.WornOn), Source: w.Source, Notes: firstNonEmptyPtr(w.Notes),
			CalendarEntryID: nullUUID(w.CalendarEntryID), CreatedAt: tsOrNow(w.CreatedAt),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *replacer) washes(ctx context.Context) error {
	for _, w := range r.e.WashEvents {
		if err := r.q.ImportWashEvent(ctx, db.ImportWashEventParams{
			ID: w.ID, ItemID: w.ItemID, WashedOn: dateParam(w.WashedOn), WearsBefore: int32(w.WearsBefore), CreatedAt: tsOrNow(w.CreatedAt),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *replacer) insightStates(ctx context.Context) error {
	for _, st := range r.e.InsightStates {
		if err := r.q.ImportInsightState(ctx, db.ImportInsightStateParams{
			InsightKey: st.Key, Rule: st.Rule, State: st.State, Action: optionalString(st.Action), SnoozeUntil: dateParam(st.SnoozeUntil),
			CreatedAt: tsOrNow(st.CreatedAt), UpdatedAt: tsOrNow(st.UpdatedAt),
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *replacer) dismissals(ctx context.Context) error {
	for _, d := range r.e.Dismissals {
		if err := r.q.ImportDuplicateDismissal(ctx, db.ImportDuplicateDismissalParams{ItemID: d.ItemID, OtherItemID: d.OtherItemID, CreatedAt: tsOrNow(d.CreatedAt)}); err != nil {
			return fmt.Errorf("failed to import duplicate dismissal: %w", err)
		}
	}
	return nil
}

func (r *replacer) colourOverrides(ctx context.Context) error {
	for _, o := range r.e.ColourOverrides {
		if err := r.q.ImportColourOverride(ctx, db.ImportColourOverrideParams{SwatchA: o.SwatchA, SwatchB: o.SwatchB, Verdict: o.Verdict, CreatedAt: tsOrNow(o.CreatedAt)}); err != nil {
			return err
		}
	}
	return nil
}

func (r *replacer) collections(ctx context.Context) error {
	for _, c := range r.e.Collections {
		var target *int32
		if c.TargetCount != nil {
			target = toPtr(int32(*c.TargetCount))
		}
		if err := r.q.ImportCollection(ctx, db.ImportCollectionParams{
			ID: c.ID, Name: c.Name, Description: c.Description, Season: firstNonEmptyPtr(c.Season), TargetCount: target,
			CreatedAt: tsOrNow(c.CreatedAt), UpdatedAt: tsOrNow(c.UpdatedAt),
		}); err != nil {
			return err
		}
		for _, it := range c.Items {
			if err := r.q.ImportCollectionItem(ctx, db.ImportCollectionItemParams{CollectionID: c.ID, ItemID: it.ItemID, AddedAt: tsOrNow(it.AddedAt)}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *replacer) trips(ctx context.Context) error {
	for _, t := range r.e.Trips {
		params := db.ImportTripParams{
			ID: t.ID, Destination: t.Destination, DepartOn: dateParam(t.DepartOn), ReturnOn: dateParam(t.ReturnOn), Bag: t.Bag,
			ShoeCap: t.ShoeCap, Prompt: t.Prompt, PlanVersion: max(t.PlanVersion, 1), WashPromptDismissed: t.WashPromptDismissed,
		}
		if t.Location != nil {
			params.Latitude, params.Longitude = &t.Location.Latitude, &t.Location.Longitude
		}
		if err := r.q.ImportTrip(ctx, params); err != nil {
			return err
		}
		for _, it := range t.Items {
			if err := r.q.ImportTripItem(ctx, db.ImportTripItemParams{TripID: t.ID, ItemID: it.ItemID, Extra: it.Extra, Worn: it.Worn, Packed: it.Packed, LaundryIgnored: it.LaundryIgnored}); err != nil {
				return err
			}
		}
		for _, l := range t.Looks {
			if err := r.q.ImportTripLook(ctx, db.ImportTripLookParams{TripID: t.ID, LookDate: dateParam(l.Date), Title: l.Title}); err != nil {
				return err
			}
			for _, itemID := range l.ItemIDs {
				if err := r.q.ImportTripLookItem(ctx, db.ImportTripLookItemParams{TripID: t.ID, LookDate: dateParam(l.Date), ItemID: itemID}); err != nil {
					return err
				}
			}
		}
		for _, d := range t.DayDrafts {
			if err := r.q.ImportTripDayDraft(ctx, db.ImportTripDayDraftParams{TripID: t.ID, Day: dateParam(d.Day), OutfitID: d.OutfitID}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *replacer) wishlist(ctx context.Context) error {
	for _, w := range r.e.Wishlist {
		params := db.ImportWantParams{
			ID: w.ID, Kind: w.Kind, Name: w.Name, Notes: w.Notes, Brand: firstNonEmptyPtr(w.Brand), Category: firstNonEmptyPtr(w.Category),
			SizeSystem: firstNonEmptyPtr(w.SizeSystem), SizeValue: firstNonEmptyPtr(w.SizeValue), FitLine: firstNonEmptyPtr(w.FitLine),
			Swatch: w.Swatch, Formality: w.Formality, CreatedAt: tsOrNow(w.CreatedAt),
		}
		if err := r.q.ImportWant(ctx, params); err != nil {
			return err
		}
		for _, l := range w.Links {
			link := db.ImportWantLinkParams{
				ID: l.ID, WantID: w.ID, Url: l.URL, CheckedAt: tsPtr(l.CheckedAt), PreviewTitle: firstNonEmptyPtr(l.PreviewTitle),
				HasPreviewImage: l.HasPreviewImage && l.PreviewImage != nil, Brand: firstNonEmptyPtr(l.Brand), CreatedAt: tsOrNow(l.CreatedAt),
			}
			if l.Price != nil {
				link.PriceMinor, link.Currency = &l.Price.Minor, &l.Price.Currency
			}
			if err := r.q.ImportWantLink(ctx, link); err != nil {
				return err
			}
			if l.PreviewImage != nil && len(l.PreviewImage.Data) > 0 {
				if err := r.q.ImportWantLinkImage(ctx, db.ImportWantLinkImageParams{LinkID: l.ID, Data: l.PreviewImage.Data, ContentType: l.PreviewImage.ContentType}); err != nil {
					return err
				}
			}
		}
		for _, p := range w.Photos {
			if len(p.Image.Data) == 0 {
				continue
			}
			if err := r.q.ImportWantPhoto(ctx, db.ImportWantPhotoParams{ID: p.Image.ID, WantID: w.ID, LinkID: nullUUID(p.LinkID), Data: p.Image.Data, ContentType: p.Image.ContentType}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *replacer) ratings(ctx context.Context) error {
	for _, o := range r.e.Outfits {
		if len(o.AIRating) == 0 {
			continue
		}
		if err := r.q.ImportOutfitRating(ctx, db.ImportOutfitRatingParams{Label: o.Name, OutfitID: uuid.NullUUID{UUID: o.ID, Valid: true}, Result: o.AIRating}); err != nil {
			return err
		}
	}
	return nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// Older exports have no entry times; spacing them by position keeps the export's order.
func calendarCreatedAt(t, base time.Time, i int) pgtype.Timestamptz {
	if t.IsZero() {
		t = base.Add(time.Duration(i) * time.Microsecond)
	}
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func tsOrNow(t time.Time) pgtype.Timestamptz {
	if t.IsZero() {
		t = time.Now()
	}
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func tsPtr(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

func dateParam(s string) pgtype.Date {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: t, Valid: true}
}

func int16Ptr(v *int) *int16 {
	if v == nil {
		return nil
	}
	n := int16(*v)
	return &n
}

func jsonOr(raw json.RawMessage, fallback string) []byte {
	if len(raw) == 0 {
		return []byte(fallback)
	}
	return raw
}
