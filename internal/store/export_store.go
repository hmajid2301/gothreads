package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type ExportStore struct {
	pool *pgxpool.Pool
}

func NewExportStore(pool *pgxpool.Pool) *ExportStore {
	return &ExportStore{pool: pool}
}

func (s *ExportStore) Export(ctx context.Context) (service.Export, error) {
	var export service.Export
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := db.New(tx)
		var err error
		if export.User, export.Settings, err = exportUser(ctx, q); err != nil {
			return err
		}
		if export.Sizes, err = exportSizes(ctx, q); err != nil {
			return err
		}
		if export.Items, err = exportItems(ctx, q); err != nil {
			return err
		}
		if export.Outfits, err = exportOutfits(ctx, q); err != nil {
			return err
		}
		if export.WearHistory, err = exportWearHistory(ctx, q); err != nil {
			return err
		}
		if export.WashEvents, err = exportWashEvents(ctx, q); err != nil {
			return err
		}
		if export.Calendar, err = exportCalendar(ctx, q); err != nil {
			return err
		}
		if export.Occasions, err = exportOccasions(ctx, q); err != nil {
			return err
		}
		return exportSections(ctx, q, &export)
	})
	if err != nil {
		return service.Export{}, err
	}
	return export, nil
}

func exportUser(ctx context.Context, q *db.Queries) (service.ExportUser, service.ExportSettings, error) {
	user, err := q.ExportUser(ctx)
	if err != nil {
		return service.ExportUser{}, service.ExportSettings{}, fmt.Errorf("failed to export user: %w", err)
	}
	settings := service.ExportSettings{LaundryThreshold: int(user.LaundryThreshold), CategoryLaundryThresholds: map[string]int{}, BuilderHideAccessories: true, MinFit: int(service.FitWearable), TasteEnabled: new(true)}

	overrides, err := q.ListCategoryLaundryThresholds(ctx)
	if err != nil {
		return service.ExportUser{}, service.ExportSettings{}, fmt.Errorf("failed to export category laundry thresholds: %w", err)
	}
	for _, o := range overrides {
		settings.CategoryLaundryThresholds[o.Category] = int(o.Threshold)
	}

	rows, err := q.ExportSettings(ctx)
	if err != nil {
		return service.ExportUser{}, service.ExportSettings{}, fmt.Errorf("failed to export settings: %w", err)
	}
	if len(rows) > 0 {
		settings.BuilderHideAccessories = rows[0].BuilderHideAccessories
		settings.MinFit = int(rows[0].MinFit)
		settings.TasteEnabled = &rows[0].TasteEnabled
	}
	if len(rows) > 0 && rows[0].LocationName != nil && rows[0].Latitude != nil && rows[0].Longitude != nil {
		settings.Location = &service.ExportLocation{Name: *rows[0].LocationName, Latitude: *rows[0].Latitude, Longitude: *rows[0].Longitude}
		if rows[0].LocationTimezone != nil {
			settings.Location.Timezone = *rows[0].LocationTimezone
		}
	}
	return service.ExportUser{Email: user.Email, Name: user.Name}, settings, nil
}

func exportItems(ctx context.Context, q *db.Queries) ([]service.ExportItem, error) {
	rows, err := q.ExportItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export items: %w", err)
	}
	items := make([]service.ExportItem, len(rows))
	for i, row := range rows {
		item := service.ExportItem{
			ID:               row.ID,
			Name:             row.Name,
			Description:      ptrToString(row.Description),
			Category:         row.Category,
			AccessoryType:    ptrToString(row.AccessoryType),
			OuterwearType:    ptrToString(row.OuterwearType),
			Brand:            ptrToString(row.Brand),
			Color:            ptrToString(row.Color),
			ColorSwatch:      ptrToString(row.ColorSwatch),
			Materials:        unmarshalMaterials(row.Materials),
			WashingDetails:   ptrToString(row.WashingDetails),
			CareInstructions: service.ItemCareFromJSON(row.CareInstructions),
			SourceURL:        ptrToString(row.SourceUrl),
			Retailer:         ptrToString(row.Retailer),
			WearCount:        int(row.WearCount),
			WearsSinceWash:   int(row.WearsSinceWash),
			LaundryThreshold: intFromInt32Ptr(row.LaundryThreshold),
			OutdoorLayer:     row.OutdoorLayer,
			Favourite:        row.Favourite,
			Seasons:          service.NormalizeSeasons(row.Seasons),
			IsDraft:          row.IsDraft,
			Image:            exportImage(ptrToString(row.ImageUrl)),
			CreatedAt:        timeFromTimestamptz(row.CreatedAt),
			UpdatedAt:        timeFromTimestamptz(row.UpdatedAt),
		}
		if size := service.ItemFromRow(row).Size; size.Main != nil {
			item.Size = &service.ExportSize{
				System:  string(size.Main.System),
				Value:   size.Main.Value,
				Extra:   size.Extra,
				Fit:     string(size.Fit),
				FitNote: size.FitNote,
			}
		}
		if row.PriceMinor != nil && row.Currency != nil {
			item.Price = &service.ExportMoney{Minor: *row.PriceMinor, Currency: *row.Currency}
		}
		if row.AcquiredOn.Valid {
			item.AcquiredOn = row.AcquiredOn.Time.Format(time.DateOnly)
		}
		if row.ArchivedAt.Valid {
			archived := row.ArchivedAt.Time
			item.ArchivedAt = &archived
		}
		exportItemLifecycle(&item, row)
		if fit := service.ItemFromRow(row).Fit; fit.Level.Valid() {
			item.Fit = &service.ExportFit{Level: int(fit.Level), Label: fit.Level.Label(), SetBy: string(fit.SetBy), SetAt: fit.SetAt}
		}
		items[i] = item
	}

	photos, err := q.ExportItemPhotos(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export item photos: %w", err)
	}
	index := make(map[uuid.UUID]int, len(items))
	for i, item := range items {
		index[item.ID] = i
	}
	for _, p := range photos {
		if i, ok := index[p.ItemID]; ok {
			img := exportImage(p.ImageUrl)
			img.ID = p.ID
			items[i].Photos = append(items[i].Photos, *img)
		}
	}
	fitPhotos, err := q.ExportFitPhotos(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export fit photos: %w", err)
	}
	for _, p := range fitPhotos {
		if i, ok := index[p.ItemID]; ok {
			items[i].FitPhotos = append(items[i].FitPhotos, service.ExportFitPhoto{Pose: p.Pose, Image: service.ExportImage{Key: p.ImageKey, URL: fmt.Sprintf("/images/%s", p.ImageKey)}})
		}
	}
	return items, nil
}

func exportImage(url string) *service.ExportImage {
	if url == "" {
		return nil
	}
	key, _ := strings.CutPrefix(url, "/images/")
	return &service.ExportImage{Key: key, URL: url}
}

func exportOutfits(ctx context.Context, q *db.Queries) ([]service.ExportOutfit, error) {
	rows, err := q.ExportOutfits(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export outfits: %w", err)
	}
	outfits := make([]service.ExportOutfit, len(rows))
	for i, row := range rows {
		outfits[i] = service.ExportOutfit{
			ID:           row.ID,
			Name:         row.Name,
			Description:  ptrToString(row.Description),
			Tags:         row.Tags,
			Favourite:    row.Favourite,
			ManualRating: optionalInt(row.ManualRating),
			Seasons:      service.NormalizeSeasons(row.Seasons),
			IsDraft:      row.IsDraft,
			Unsaved:      !row.Saved,
			CreatedAt:    timeFromTimestamptz(row.CreatedAt),
		}
	}

	index := make(map[uuid.UUID]int, len(outfits))
	for i, o := range outfits {
		index[o.ID] = i
		outfits[i].Items = []service.ExportOutfitItem{}
	}
	outfitItems, err := q.ExportOutfitItems(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export outfit items: %w", err)
	}
	for _, oi := range outfitItems {
		if i, ok := index[oi.OutfitID]; ok {
			outfits[i].Items = append(outfits[i].Items, service.ExportOutfitItem{ItemID: oi.ItemID, Position: int(oi.Position)})
		}
	}
	ratings, err := q.ExportOutfitRatings(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export outfit ratings: %w", err)
	}
	for _, r := range ratings {
		if i, ok := index[r.ResourceID.UUID]; ok && r.ResourceID.Valid {
			outfits[i].AIRating = r.Result
		}
	}

	photos, err := q.ExportOutfitPhotos(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export outfit photos: %w", err)
	}
	for _, p := range photos {
		if i, ok := index[p.OutfitID]; ok {
			img := exportImage(p.ImageUrl)
			img.ID = p.ID
			outfits[i].Photos = append(outfits[i].Photos, *img)
		}
	}
	return outfits, nil
}

func exportWashEvents(ctx context.Context, q *db.Queries) ([]service.ExportWash, error) {
	rows, err := q.ExportWashEvents(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export wash events: %w", err)
	}
	washes := make([]service.ExportWash, len(rows))
	for i, row := range rows {
		washes[i] = service.ExportWash{
			ID:          row.ID,
			ItemID:      row.ItemID,
			WashedOn:    row.WashedOn.Time.Format(time.DateOnly),
			WearsBefore: int(row.WearsBefore),
			CreatedAt:   timeFromTimestamptz(row.CreatedAt),
		}
	}
	return washes, nil
}

func exportWearHistory(ctx context.Context, q *db.Queries) ([]service.ExportWear, error) {
	rows, err := q.ExportWearHistory(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export wear history: %w", err)
	}
	wears := make([]service.ExportWear, len(rows))
	for i, row := range rows {
		wears[i] = service.ExportWear{
			ID:              row.ID,
			CalendarEntryID: uuidPtr(row.CalendarEntryID),
			ItemID:          row.ItemID,
			WornOn:          row.WornOn.Time.Format(time.DateOnly),
			Source:          row.Source,
			Notes:           ptrToString(row.Notes),
			CreatedAt:       timeFromTimestamptz(row.CreatedAt),
		}
	}
	return wears, nil
}

func exportCalendar(ctx context.Context, q *db.Queries) ([]service.ExportCalendarDay, error) {
	rows, err := q.ExportOutfitDays(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export calendar: %w", err)
	}
	days := make([]service.ExportCalendarDay, len(rows))
	for i, row := range rows {
		days[i] = service.ExportCalendarDay{ID: row.ID, Label: ptrToString(row.Label), Date: row.WornOn.Time.Format(time.DateOnly), OutfitID: row.OutfitID, Status: row.Status, Photo: exportImage(ptrToString(row.PhotoUrl)), Main: row.IsMain, CreatedAt: timeFromTimestamptz(row.CreatedAt)}
		if len(row.ItemIds) > 0 {
			days[i].ItemIDs = row.ItemIds
		}
		if len(row.OccasionIds) > 0 {
			days[i].OccasionIDs = row.OccasionIds
		}
	}
	return days, nil
}

func exportOccasions(ctx context.Context, q *db.Queries) ([]service.ExportOccasion, error) {
	rows, err := q.ExportOccasions(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to export occasions: %w", err)
	}
	out := make([]service.ExportOccasion, len(rows))
	for i, r := range rows {
		out[i] = service.ExportOccasion{ID: r.ID, Name: r.Name, Archived: r.ArchivedAt.Valid}
	}
	return out, nil
}

func exportSizes(ctx context.Context, q *db.Queries) (service.ExportSizes, error) {
	sizes := service.ExportSizes{Units: string(service.UnitsMetric), Measurements: []service.ExportMeasurement{}, MySizes: []service.ExportMySize{}}

	units, err := q.ExportUnits(ctx)
	if err != nil {
		return service.ExportSizes{}, fmt.Errorf("failed to export units: %w", err)
	}
	if len(units) > 0 {
		sizes.Units = units[0]
	}

	measurements, err := q.ListBodyMeasurements(ctx)
	if err != nil {
		return service.ExportSizes{}, fmt.Errorf("failed to export measurements: %w", err)
	}
	for _, m := range measurements {
		unit := "mm"
		if service.MeasurementKind(m.Kind) == service.MeasureWeight {
			unit = "g"
		}
		sizes.Measurements = append(sizes.Measurements, service.ExportMeasurement{Kind: m.Kind, Value: int(m.Value), Unit: unit, UpdatedAt: timeFromTimestamptz(m.UpdatedAt)})
	}
	order := func(kind string) int {
		return slices.Index(service.MeasurementKinds, service.MeasurementKind(kind))
	}
	slices.SortFunc(sizes.Measurements, func(a, b service.ExportMeasurement) int { return order(a.Kind) - order(b.Kind) })

	mySizes, err := q.ListMySizes(ctx)
	if err != nil {
		return service.ExportSizes{}, fmt.Errorf("failed to export my sizes: %w", err)
	}
	for _, m := range mySizes {
		sizes.MySizes = append(sizes.MySizes, service.ExportMySize{Category: m.Category, Brand: m.Brand, System: m.SizeSystem, Value: m.SizeValue})
	}
	return sizes, nil
}

func optionalInt(v *int16) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}
