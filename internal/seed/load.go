package seed

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
	"gothreads/internal/store/s3"
)

const clearDraftLimit int32 = 1_000_000

type PhotoStore interface {
	UploadImage(ctx context.Context, userID uuid.UUID, data []byte, key string, contentType string) error
}

func Load(ctx context.Context, pool *pgxpool.Pool, photos PhotoStore, userID uuid.UUID) error {
	if photos == nil {
		return fmt.Errorf("failed to load seed dataset: photo store is nil")
	}
	if err := Validate(); err != nil {
		return fmt.Errorf("failed to validate seed dataset: %w", err)
	}
	items, err := resolveItems()
	if err != nil {
		return fmt.Errorf("failed to resolve seed items: %w", err)
	}
	images, err := loadImages(items)
	if err != nil {
		return fmt.Errorf("failed to load seed images: %w", err)
	}
	ctx = identity.SetInContext(ctx, identity.User{UserID: userID, IsAuthenticated: true})
	queries := db.New(pool)
	if err := clearUserData(ctx, queries); err != nil {
		return err
	}
	itemIDs, err := insertItems(ctx, insertItemsInput{Queries: queries, Photos: photos, UserID: userID, Images: images, Seeds: items, Cutouts: true})
	if err != nil {
		return err
	}
	outfits, err := resolveOutfits()
	if err != nil {
		return fmt.Errorf("failed to resolve seed outfits: %w", err)
	}
	outfitIDs, err := insertOutfits(ctx, insertOutfitsInput{Queries: queries, UserID: userID, ItemIDs: itemIDs, Seeds: outfits})
	if err != nil {
		return err
	}
	occasionIDs, err := insertOccasions(ctx, store.NewOccasionStore(pool))
	if err != nil {
		return err
	}
	if err := insertColourOverrides(ctx, store.NewColourOverrideStore(pool), userID); err != nil {
		return err
	}
	if err := insertWants(ctx, store.NewWishlistStore(pool)); err != nil {
		return err
	}
	today := dateOnly(time.Now())
	archivedIDs, err := insertArchived(ctx, insertArchivedInput{Pool: pool, Photos: photos, UserID: userID, Today: today})
	if err != nil {
		return err
	}
	maps.Copy(itemIDs, archivedIDs)
	if err := insertRepairs(ctx, insertRepairsInput{Queries: queries, Photos: photos, UserID: userID, ItemIDs: itemIDs, Today: today}); err != nil {
		return err
	}
	if err := insertCollections(ctx, store.NewCollectionStore(pool), userID, itemIDs); err != nil {
		return err
	}
	if err := store.NewSizesStore(pool).SetMeasurements(ctx, userID, Measurements); err != nil {
		return fmt.Errorf("failed to seed measurements: %w", err)
	}
	return logCalendar(ctx, logCalendarInput{
		WearStore:   store.NewWearStore(pool),
		OutfitIDs:   outfitIDs,
		OccasionIDs: occasionIDs,
		Today:       today,
	})
}

type insertArchivedInput struct {
	Pool   *pgxpool.Pool
	Photos PhotoStore
	UserID uuid.UUID
	Today  time.Time
}

func insertArchived(ctx context.Context, input insertArchivedInput) (map[string]uuid.UUID, error) {
	seeds := make([]ItemSeed, len(Archived))
	for i, archived := range Archived {
		seeds[i] = archived.Item
	}
	images, err := loadImages(seeds)
	if err != nil {
		return nil, fmt.Errorf("failed to load archived seed images: %w", err)
	}
	queries := db.New(input.Pool)
	ids, err := insertItems(ctx, insertItemsInput{Queries: queries, Photos: input.Photos, UserID: input.UserID, Images: images, Seeds: seeds})
	if err != nil {
		return nil, err
	}
	for _, archived := range Archived {
		id := ids[archived.Item.Key]
		leftOn := input.Today.AddDate(0, 0, -archived.LeftDaysAgo)
		acquiredOn := leftOn.AddDate(0, 0, -archived.KeptDays)
		if _, err := input.Pool.Exec(ctx, `UPDATE items SET acquired_on = $2, wear_count = $3 WHERE id = $1`, id, acquiredOn, archived.Wears); err != nil {
			return nil, fmt.Errorf("failed to backdate archived item %q: %w", archived.Item.Key, err)
		}
		params := db.SetItemArchivedParams{
			ID: id, Archived: true, Note: stringPtr(archived.Note), Destination: stringPtr(archived.Destination), Why: stringPtr(archived.Why),
			LeftOn: pgtype.Date{Time: leftOn, Valid: true},
		}
		if archived.Amount != "" {
			minor, err := parsePriceMinor(archived.Amount)
			if err != nil {
				return nil, fmt.Errorf("failed to parse amount for archived item %q: %w", archived.Item.Key, err)
			}
			currency := "GBP"
			params.AmountMinor, params.Currency = &minor, &currency
		}
		if _, err := queries.SetItemArchived(ctx, params); err != nil {
			return nil, fmt.Errorf("failed to archive item %q: %w", archived.Item.Key, err)
		}
	}
	return ids, nil
}

type insertRepairsInput struct {
	Queries *db.Queries
	Photos  PhotoStore
	UserID  uuid.UUID
	ItemIDs map[string]uuid.UUID
	Today   time.Time
}

func insertRepairs(ctx context.Context, input insertRepairsInput) error {
	for _, seedRepair := range Repairs {
		params := db.CreateRepairParams{
			ItemID: input.ItemIDs[seedRepair.ItemKey], Kind: seedRepair.Kind, Description: seedRepair.Description,
			DoneBy:    stringPtr(seedRepair.DoneBy),
			DroppedOn: pgtype.Date{Time: input.Today.AddDate(0, 0, -seedRepair.DroppedAgo), Valid: true},
		}
		if seedRepair.DueIn != nil {
			params.DueOn = pgtype.Date{Time: input.Today.AddDate(0, 0, *seedRepair.DueIn), Valid: true}
		}
		if seedRepair.DoneAgo != nil {
			params.DoneOn = pgtype.Date{Time: input.Today.AddDate(0, 0, -*seedRepair.DoneAgo), Valid: true}
		}
		if seedRepair.Cost != "" {
			minor, currency, err := parseSeedMoney(seedRepair.Cost)
			if err != nil {
				return fmt.Errorf("failed to parse cost for repair on %q: %w", seedRepair.ItemKey, err)
			}
			params.CostMinor, params.Currency = &minor, &currency
		}
		repair, err := input.Queries.CreateRepair(ctx, params)
		if err != nil {
			return fmt.Errorf("failed to create repair on %q: %w", seedRepair.ItemKey, err)
		}
		for _, photo := range seedRepair.Photos {
			if err := insertRepairPhoto(ctx, input, repair.ID, photo); err != nil {
				return fmt.Errorf("failed to add repair photo on %q: %w", seedRepair.ItemKey, err)
			}
		}
	}
	return nil
}

func insertRepairPhoto(ctx context.Context, input insertRepairsInput, repairID uuid.UUID, photo RepairPhotoSeed) error {
	data, err := readImage(photo.Image)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", photo.Image, err)
	}
	key := fmt.Sprintf("items/%s/repairs/%s/%s.jpg", input.UserID, repairID, uuid.Must(uuid.NewV7()))
	if err := input.Photos.UploadImage(ctx, input.UserID, data, key, "image/jpeg"); err != nil {
		return fmt.Errorf("failed to upload %s: %w", photo.Image, err)
	}
	_, err = input.Queries.CreateRepairPhoto(ctx, db.CreateRepairPhotoParams{
		RepairID: repairID, Stage: photo.Stage, ImageUrl: fmt.Sprintf("/images/%s", key), MaxPhotos: int32(service.MaxRepairPhotos),
	})
	if err != nil {
		return fmt.Errorf("failed to insert photo row: %w", err)
	}
	return nil
}

func insertOccasions(ctx context.Context, occasions *store.OccasionStore) (map[string]uuid.UUID, error) {
	ids := make(map[string]uuid.UUID, len(Occasions))
	for _, name := range Occasions {
		occasion, err := occasions.EnsureOccasion(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("failed to insert occasion %q: %w", name, err)
		}
		ids[name] = occasion.ID
	}
	return ids, nil
}

func insertColourOverrides(ctx context.Context, overrides *store.ColourOverrideStore, userID uuid.UUID) error {
	for _, o := range ColourOverrides {
		if err := overrides.UpsertColourOverride(ctx, userID, service.ColourOverride{A: o.A, B: o.B, Verdict: o.Verdict}); err != nil {
			return fmt.Errorf("failed to insert colour override %s + %s: %w", o.A, o.B, err)
		}
	}
	return nil
}

func insertCollections(ctx context.Context, collections *store.CollectionStore, userID uuid.UUID, itemIDs map[string]uuid.UUID) error {
	for _, c := range Collections {
		ids := make([]uuid.UUID, 0, len(c.ItemKeys))
		for _, key := range c.ItemKeys {
			ids = append(ids, itemIDs[key])
		}
		if _, err := collections.CreateCollection(ctx, service.CollectionWrite{UserID: userID, Name: c.Name, Season: c.Season, Target: c.Target, ItemIDs: ids}); err != nil {
			return fmt.Errorf("failed to insert collection %q: %w", c.Name, err)
		}
	}
	return nil
}

func insertWants(ctx context.Context, wants *store.WishlistStore) error {
	for _, w := range Wants {
		if _, err := wants.CreateWant(ctx, service.CreateWantInput{
			Kind: service.WantStyle, Name: w.Name, Category: w.Category, Swatch: w.Swatch, Formality: w.Formality, Notes: w.Notes,
		}); err != nil {
			return fmt.Errorf("failed to insert want %q: %w", w.Name, err)
		}
	}
	return nil
}

func clearUserData(ctx context.Context, queries *db.Queries) error {
	collections, err := queries.ListCollections(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to list collections: %w", err)
	}
	for _, c := range collections {
		if _, err := queries.DeleteCollection(ctx, c.Collection.ID); err != nil {
			return fmt.Errorf("failed to delete collection %s: %w", c.Collection.ID, err)
		}
	}

	outfits, err := queries.ListOutfits(ctx, db.ListOutfitsParams{})
	if err != nil {
		return fmt.Errorf("failed to list outfits: %w", err)
	}
	drafts, err := queries.ListDraftOutfits(ctx, clearDraftLimit)
	if err != nil {
		return fmt.Errorf("failed to list draft outfits: %w", err)
	}
	for _, outfit := range append(outfits, drafts...) {
		if _, err := queries.DeleteOutfit(ctx, outfit.ID); err != nil {
			return fmt.Errorf("failed to delete outfit %s: %w", outfit.ID, err)
		}
	}

	if err := queries.DeleteOccasions(ctx); err != nil {
		return fmt.Errorf("failed to delete occasions: %w", err)
	}
	if err := queries.DeleteColourOverrides(ctx); err != nil {
		return fmt.Errorf("failed to delete colour overrides: %w", err)
	}
	if err := queries.WipeUserInsightStates(ctx); err != nil {
		return fmt.Errorf("failed to delete insight states: %w", err)
	}
	wants, err := queries.ListWants(ctx)
	if err != nil {
		return fmt.Errorf("failed to list wants: %w", err)
	}
	for _, want := range wants {
		if _, err := queries.DeleteWant(ctx, want.ID); err != nil {
			return fmt.Errorf("failed to delete want %s: %w", want.ID, err)
		}
	}

	for _, archived := range []bool{false, true} {
		items, err := queries.ListItems(ctx, archived)
		if err != nil {
			return fmt.Errorf("failed to list items: %w", err)
		}
		for _, item := range items {
			if err := queries.DeleteItem(ctx, item.Item.ID); err != nil {
				return fmt.Errorf("failed to delete item %s: %w", item.Item.ID, err)
			}
		}
	}
	return nil
}

func resolveItems(keys ...string) ([]ItemSeed, error) {
	if len(keys) == 0 {
		return Items, nil
	}
	byKey := make(map[string]ItemSeed, len(Items))
	for _, item := range Items {
		byKey[item.Key] = item
	}
	resolved := make([]ItemSeed, 0, len(keys))
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		if seen[key] {
			continue
		}
		item, ok := byKey[key]
		if !ok {
			return nil, fmt.Errorf("failed to resolve item %q: unknown key", key)
		}
		seen[key] = true
		resolved = append(resolved, item)
	}
	return resolved, nil
}

func resolveOutfits(keys ...string) ([]OutfitSeed, error) {
	if len(keys) == 0 {
		return Outfits, nil
	}
	byKey := make(map[string]OutfitSeed, len(Outfits))
	for _, outfit := range Outfits {
		byKey[outfit.Key] = outfit
	}
	resolved := make([]OutfitSeed, 0, len(keys))
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		if seen[key] {
			continue
		}
		outfit, ok := byKey[key]
		if !ok {
			return nil, fmt.Errorf("failed to resolve outfit %q: unknown key", key)
		}
		seen[key] = true
		resolved = append(resolved, outfit)
	}
	return resolved, nil
}

func loadImages(items []ItemSeed) (map[string][]byte, error) {
	images := make(map[string][]byte, len(items))
	for _, item := range items {
		data, err := readImage(item.Image)
		if err != nil {
			return nil, fmt.Errorf("failed to read photo for item %q: %w", item.Key, err)
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("failed to read photo for item %q: empty file", item.Key)
		}
		images[item.Key] = data
	}
	return images, nil
}

type insertItemsInput struct {
	Queries *db.Queries
	Photos  PhotoStore
	UserID  uuid.UUID
	Images  map[string][]byte
	Seeds   []ItemSeed
	Cutouts bool
}

func insertItems(ctx context.Context, input insertItemsInput) (map[string]uuid.UUID, error) {
	itemIDs := make(map[string]uuid.UUID, len(input.Seeds))
	for _, seedItem := range input.Seeds {
		data, ok := input.Images[seedItem.Key]
		if !ok || len(data) == 0 {
			return nil, fmt.Errorf("failed to read photo for item %q: missing image", seedItem.Key)
		}
		photo, err := seedPhoto(seedItem, data, input.Cutouts)
		if err != nil {
			return nil, err
		}
		key := s3.GenerateItemKey(input.UserID, photo.ext)
		if err := input.Photos.UploadImage(ctx, input.UserID, photo.data, key, photo.contentType); err != nil {
			return nil, fmt.Errorf("failed to upload photo for item %q: %w", seedItem.Key, err)
		}

		priceMinor, err := parsePriceMinor(seedItem.Price)
		if err != nil {
			return nil, fmt.Errorf("failed to parse price for item %q: %w", seedItem.Key, err)
		}
		currency := "GBP"
		imageURL := fmt.Sprintf("/images/%s", key)
		var threshold *int32
		if seedItem.Threshold > 0 {
			threshold = new(int32(seedItem.Threshold))
		}
		materials := []byte("[]")
		if len(seedItem.Materials) > 0 {
			if materials, err = json.Marshal(seedItem.Materials); err != nil {
				return nil, fmt.Errorf("failed to encode materials for item %q: %w", seedItem.Key, err)
			}
		}
		seasons := seedItem.Seasons
		if seasons == nil {
			seasons = []string{}
		}
		var sizeSystem, sizeValue *string
		if seedItem.Size != nil {
			sizeSystem, sizeValue = stringPtr(string(seedItem.Size.System)), stringPtr(seedItem.Size.Value)
		}

		item, err := input.Queries.CreateItem(ctx, db.CreateItemParams{
			UserID:                input.UserID,
			Name:                  seedItem.Name,
			Category:              seedItem.Category,
			Brand:                 stringPtr(seedItem.Brand),
			ImageUrl:              &imageURL,
			PriceMinor:            &priceMinor,
			Currency:              &currency,
			Materials:             materials,
			SizeSystem:            sizeSystem,
			SizeValue:             sizeValue,
			SizeExtra:             []byte("[]"),
			LaundryThreshold:      threshold,
			Seasons:               seasons,
			AccessoryType:         stringPtr(seedItem.Accessory),
			OuterwearType:         stringPtr(seedItem.Outerwear),
			Formality:             stringPtr(seedItem.Formality),
			ColorSwatch:           stringPtr(seedItem.Swatch),
			Pattern:               stringPtr(seedItem.Pattern),
			Retailer:              stringPtr(seedItem.Retailer),
			ImageLuminance:        photo.luminance,
			ImageLuminanceChecked: photo.luminance != nil,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create item %q: %w", seedItem.Key, err)
		}
		if seedItem.Favourite {
			if _, err := input.Queries.SetItemFavourite(ctx, db.SetItemFavouriteParams{ID: item.ID, Favourite: true}); err != nil {
				return nil, fmt.Errorf("failed to favourite item %q: %w", seedItem.Key, err)
			}
		}
		itemIDs[seedItem.Key] = item.ID
	}
	return itemIDs, nil
}

type seedPhotoFile struct {
	data        []byte
	ext         string
	contentType string
	luminance   *float32
}

func seedPhoto(item ItemSeed, photo []byte, cutouts bool) (seedPhotoFile, error) {
	plain := seedPhotoFile{data: photo, ext: "jpg", contentType: "image/jpeg"}
	if !cutouts {
		return plain, nil
	}
	cutout, ok, err := readCutout(item.Image)
	if err != nil || !ok {
		return plain, err
	}
	luminance, measured, err := imageprocessing.MeasureLuminance(cutout)
	if err != nil {
		return plain, fmt.Errorf("failed to measure cut-out for item %q: %w", item.Key, err)
	}
	if !measured {
		return plain, fmt.Errorf("failed to measure cut-out for item %q: no transparent background", item.Key)
	}
	return seedPhotoFile{data: cutout, ext: "webp", contentType: "image/webp", luminance: new(float32(luminance))}, nil
}

type insertOutfitsInput struct {
	Queries *db.Queries
	UserID  uuid.UUID
	ItemIDs map[string]uuid.UUID
	Seeds   []OutfitSeed
}

func insertOutfits(ctx context.Context, input insertOutfitsInput) (map[string]uuid.UUID, error) {
	outfitIDs := make(map[string]uuid.UUID, len(input.Seeds))
	for _, seedOutfit := range input.Seeds {
		itemIDs := make([]uuid.UUID, 0, len(seedOutfit.ItemKeys))
		for _, key := range seedOutfit.ItemKeys {
			itemID, ok := input.ItemIDs[key]
			if !ok {
				return nil, fmt.Errorf("failed to create outfit %q: unknown item %q", seedOutfit.Key, key)
			}
			itemIDs = append(itemIDs, itemID)
		}
		seasons := seedOutfit.Seasons
		if seasons == nil {
			seasons = []string{}
		}
		tags := seedOutfit.Tags
		if tags == nil {
			tags = []string{}
		}
		outfit, err := input.Queries.CreateOutfit(ctx, db.CreateOutfitParams{
			UserID:  input.UserID,
			Name:    seedOutfit.Name,
			Seasons: seasons,
			Tags:    tags,
			ItemIds: itemIDs,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create outfit %q: %w", seedOutfit.Key, err)
		}
		if seedOutfit.Favourite {
			if _, err := input.Queries.SetOutfitFavourite(ctx, db.SetOutfitFavouriteParams{ID: outfit.ID, Favourite: true}); err != nil {
				return nil, fmt.Errorf("failed to favourite outfit %q: %w", seedOutfit.Key, err)
			}
		}
		outfitIDs[seedOutfit.Key] = outfit.ID
	}
	return outfitIDs, nil
}

type logCalendarInput struct {
	WearStore   *store.WearStore
	OutfitIDs   map[string]uuid.UUID
	OccasionIDs map[string]uuid.UUID
	Today       time.Time
}

func logCalendar(ctx context.Context, input logCalendarInput) error {
	occasionsByOutfit := make(map[string][]uuid.UUID, len(Outfits))
	for _, outfit := range Outfits {
		for _, name := range outfit.Occasions {
			occasionsByOutfit[outfit.Key] = append(occasionsByOutfit[outfit.Key], input.OccasionIDs[name])
		}
	}
	for _, day := range Calendar {
		outfitID, ok := input.OutfitIDs[day.OutfitKey]
		if !ok {
			return fmt.Errorf("failed to plan calendar day %d days ago: unknown outfit %q", day.DaysAgo, day.OutfitKey)
		}
		wornOn := input.Today.AddDate(0, 0, -day.DaysAgo)
		if _, err := input.WearStore.SetOutfitDay(ctx, service.SetOutfitDayParams{
			Day:      wornOn,
			OutfitID: outfitID,
			Status:   service.OutfitDayPlanned,
		}); err != nil {
			return fmt.Errorf("failed to plan calendar day %d days ago: %w", day.DaysAgo, err)
		}
		if ids := occasionsByOutfit[day.OutfitKey]; len(ids) > 0 {
			if err := input.WearStore.SetOutfitDayOccasions(ctx, wornOn, ids); err != nil {
				return fmt.Errorf("failed to tag calendar day %d days ago: %w", day.DaysAgo, err)
			}
		}
		if !day.Worn {
			continue
		}
		if _, err := input.WearStore.ConfirmOutfitDay(ctx, wornOn); err != nil {
			return fmt.Errorf("failed to mark calendar day %d days ago worn: %w", day.DaysAgo, err)
		}
	}
	for _, day := range Planned {
		plannedOn := input.Today.AddDate(0, 0, day.DaysAhead)
		if _, err := input.WearStore.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: plannedOn, OutfitID: input.OutfitIDs[day.OutfitKey], Status: service.OutfitDayPlanned}); err != nil {
			return fmt.Errorf("failed to plan %q %d days ahead: %w", day.OutfitKey, day.DaysAhead, err)
		}
		if ids := occasionsByOutfit[day.OutfitKey]; len(ids) > 0 {
			if err := input.WearStore.SetOutfitDayOccasions(ctx, plannedOn, ids); err != nil {
				return fmt.Errorf("failed to tag %q %d days ahead: %w", day.OutfitKey, day.DaysAhead, err)
			}
		}
	}
	return nil
}

func logCalendarExtras(ctx context.Context, input logCalendarInput) error {
	occasionsByOutfit := make(map[string][]uuid.UUID, len(Outfits))
	for _, outfit := range Outfits {
		for _, name := range outfit.Occasions {
			occasionsByOutfit[outfit.Key] = append(occasionsByOutfit[outfit.Key], input.OccasionIDs[name])
		}
	}
	for _, day := range YearExtras {
		wornOn := input.Today.AddDate(0, 0, -day.DaysAgo)
		entry, err := input.WearStore.SetOutfitDay(ctx, service.SetOutfitDayParams{
			Day: wornOn, OutfitID: input.OutfitIDs[day.OutfitKey], Status: service.OutfitDayWorn, Append: true,
		})
		if err != nil {
			return fmt.Errorf("failed to add %q %d days ago: %w", day.OutfitKey, day.DaysAgo, err)
		}
		ref := service.EntryRef{Day: wornOn, ID: entry.ID}
		if err := input.WearStore.SetCalendarEntryOccasions(ctx, service.SetCalendarEntryOccasionsInput{Ref: ref, OccasionIDs: occasionsByOutfit[day.OutfitKey]}); err != nil {
			return fmt.Errorf("failed to tag %q %d days ago: %w", day.OutfitKey, day.DaysAgo, err)
		}
	}
	return nil
}

var seedCurrencies = []struct{ symbol, code string }{{"£", "GBP"}, {"€", "EUR"}}

func parseSeedMoney(amount string) (int64, string, error) {
	for _, c := range seedCurrencies {
		if value, ok := strings.CutPrefix(amount, c.symbol); ok {
			minor, err := parseMinor(amount, value)
			return minor, c.code, err
		}
	}
	return 0, "", fmt.Errorf("invalid amount %q", amount)
}

func parsePriceMinor(price string) (int64, error) {
	value, ok := strings.CutPrefix(price, "£")
	if !ok {
		return 0, fmt.Errorf("invalid price %q", price)
	}
	return parseMinor(price, value)
}

func parseMinor(price, value string) (int64, error) {
	if value == "" {
		return 0, fmt.Errorf("invalid price %q", price)
	}
	whole, fraction, hasFraction := strings.Cut(value, ".")
	pounds, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid price %q: %w", price, err)
	}
	var pence int64
	if hasFraction {
		if len(fraction) == 1 {
			fraction = fmt.Sprintf("%s0", fraction)
		}
		if len(fraction) != 2 {
			return 0, fmt.Errorf("invalid price %q", price)
		}
		pence, err = strconv.ParseInt(fraction, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid price %q: %w", price, err)
		}
	}
	return pounds*100 + pence, nil
}

func stringPtr(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func dateOnly(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
