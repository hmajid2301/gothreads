package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/service/carelabel"
	"gothreads/internal/service/colours"
	"gothreads/internal/store/db"
)

func (s *ItemService) insertItem(ctx context.Context, userID uuid.UUID, input CreateItemInput) (Item, error) {
	params, err := ItemInsertParams(userID, input)
	if err != nil {
		return Item{}, err
	}
	row, err := s.queries.CreateItem(ctx, params)
	if err != nil {
		return Item{}, err
	}
	return ItemFromRow(row), nil
}

func (s *ItemService) listItems(ctx context.Context, archived bool) ([]Item, error) {
	rows, err := s.queries.ListItems(ctx, archived)
	if err != nil {
		return nil, err
	}
	items := make([]Item, len(rows))
	for i, row := range rows {
		items[i] = ItemFromRow(row.Item)
		items[i].Laundry.Threshold = items[i].EffectiveLaundryThreshold(int(row.LaundryThreshold), row.LaundryInherited)
		items[i].Laundry.LastWorn = row.LastWornOn.Time
	}
	return items, nil
}

func ItemInsertParams(userID uuid.UUID, input CreateItemInput) (db.CreateItemParams, error) {
	var care []byte
	if len(input.CareInstructions) > 0 {
		var err error
		care, err = encodeCare(input.CareInstructions)
		if err != nil {
			return db.CreateItemParams{}, err
		}
	}
	materials, err := encodeItemMaterials(input.Materials)
	if err != nil {
		return db.CreateItemParams{}, err
	}
	size, err := itemSizeParams(input.Size)
	if err != nil {
		return db.CreateItemParams{}, err
	}
	minor, currency := itemPriceParams(input.Price)
	var acquired pgtype.Date
	if input.AcquiredOn != nil {
		acquired = pgtype.Date{Time: *input.AcquiredOn, Valid: true}
	}
	return db.CreateItemParams{
		UserID:                userID,
		Name:                  input.Name,
		Description:           optionalStringParam(input.Description),
		Category:              input.Category,
		Brand:                 optionalStringParam(input.Brand),
		Color:                 optionalStringParam(input.Color),
		SizeSystem:            size.system,
		SizeValue:             size.value,
		SizeExtra:             size.extra,
		SizeFit:               size.fit,
		SizeFitNote:           size.fitNote,
		ImageUrl:              optionalStringParam(input.ImageURL),
		PriceMinor:            minor,
		Currency:              currency,
		SourceUrl:             optionalStringParam(input.SourceURL),
		Retailer:              optionalStringParam(strings.TrimSpace(input.Retailer)),
		AccessoryType:         optionalStringParam(input.AccessoryType),
		OuterwearType:         optionalStringParam(input.OuterwearType),
		Formality:             optionalStringParam(input.Formality),
		Pattern:               optionalStringParam(input.Pattern),
		Materials:             materials,
		WashingDetails:        optionalStringParam(input.WashingDetails),
		CareInstructions:      care,
		LaundryThreshold:      itemThresholdParam(input.LaundryThreshold),
		OutdoorLayer:          input.OutdoorLayer,
		Seasons:               NormalizeSeasons(input.Seasons),
		IsDraft:               input.IsDraft,
		ColorSwatch:           optionalStringParam(swatchOrMatch(input.ColorSwatch, input.Color)),
		GroupID:               nullableUUID(input.GroupID),
		AcquiredOn:            acquired,
		ImageLuminance:        input.ImageLuminance,
		ImageLuminanceChecked: input.ImageMeasured,
	}, nil
}

func itemUpdateParams(itemID uuid.UUID, input UpdateItemInput) (db.UpdateItemParams, error) {
	var care []byte
	if input.CareInstructions != nil {
		var err error
		care, err = encodeCare(*input.CareInstructions)
		if err != nil {
			return db.UpdateItemParams{}, err
		}
	}
	materials, err := encodeItemMaterials(input.Materials)
	if err != nil {
		return db.UpdateItemParams{}, err
	}
	size, err := itemSizeParams(input.Size)
	if err != nil {
		return db.UpdateItemParams{}, err
	}
	minor, currency := itemPriceParams(input.Price)
	var acquired pgtype.Date
	if input.AcquiredOn != nil {
		acquired = pgtype.Date{Time: *input.AcquiredOn, Valid: true}
	}
	return db.UpdateItemParams{
		ID:               itemID,
		Name:             input.Name,
		Description:      optionalStringParam(input.Description),
		Category:         input.Category,
		Brand:            optionalStringParam(input.Brand),
		Color:            optionalStringParam(input.Color),
		SizeSystem:       size.system,
		SizeValue:        size.value,
		SizeExtra:        size.extra,
		SizeFit:          size.fit,
		SizeFitNote:      size.fitNote,
		ImageUrl:         optionalStringParam(input.ImageURL),
		PriceMinor:       minor,
		Currency:         currency,
		SourceUrl:        optionalStringParam(input.SourceURL),
		Retailer:         optionalStringParam(strings.TrimSpace(input.Retailer)),
		AccessoryType:    optionalStringParam(input.AccessoryType),
		OuterwearType:    optionalStringParam(input.OuterwearType),
		Formality:        optionalStringParam(input.Formality),
		Pattern:          optionalStringParam(input.Pattern),
		Materials:        materials,
		WashingDetails:   optionalStringParam(input.WashingDetails),
		CareInstructions: care,
		AcquiredOn:       acquired,
		LaundryThreshold: itemThresholdParam(input.LaundryThreshold),
		OutdoorLayer:     input.OutdoorLayer,
		Seasons:          NormalizeSeasons(input.Seasons),
		ColorSwatch:      optionalStringParam(validSwatch(input.ColorSwatch)),
	}, nil
}

func itemSearchParams(filter ItemFilter) db.SearchItemsParams {
	var sizeSystem, sizeValue *string
	if filter.Size != nil {
		sizeSystem = optionalStringParam(string(filter.Size.System))
		sizeValue = optionalStringParam(filter.Size.Value)
	}
	terms := searchTerms(filter.Query)
	return db.SearchItemsParams{
		Terms:        terms,
		Archived:     filter.Archived,
		Category:     optionalStringParam(filter.Category),
		Brand:        optionalStringParam(filter.Brand),
		Color:        optionalStringParam(filter.Color),
		ColorSwatch:  optionalStringParam(validSwatch(filter.Swatch)),
		Material:     optionalStringParam(filter.Material),
		SizeSystem:   sizeSystem,
		SizeValue:    sizeValue,
		Favourite:    filter.Favourite,
		Season:       optionalStringParam(filter.Season),
		DraftsOnly:   filter.DraftsOnly,
		InWash:       filter.InWash,
		AtRepair:     filter.AtRepair,
		CollectionID: nullableUUID(filter.Collection),
		Fit:          optionalStringParam(string(filter.Fit)),
		Destination:  archiveDestinationFilter(filter),
		Formality:    optionalStringParam(formalityFilterParam(filter.Formality)),
		Pattern:      optionalStringParam(patternFilterParam(filter.Pattern)),

		MissingSize:      slices.Contains(filter.Missing, MissingSize),
		MissingPhoto:     slices.Contains(filter.Missing, MissingPhoto),
		MissingMaterials: slices.Contains(filter.Missing, MissingMaterials),
	}
}

func archiveDestinationFilter(filter ItemFilter) *string {
	if !filter.Archived {
		return nil
	}
	if filter.Destination == ArchiveNone || validArchiveOption(ArchiveDestinations, filter.Destination) {
		return optionalStringParam(filter.Destination)
	}
	return nil
}

func searchTerms(query string) []string {
	terms := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if terms == nil {
		return []string{}
	}
	return terms
}

func ItemFromRow(row db.Item) Item {
	item := Item{
		ID:               row.ID,
		UserID:           row.UserID,
		Name:             row.Name,
		Description:      rowString(row.Description),
		Category:         row.Category,
		Brand:            rowString(row.Brand),
		Color:            rowString(row.Color),
		ColorSwatch:      rowString(row.ColorSwatch),
		Size:             itemSizeFromRow(row),
		ImageURL:         rowString(row.ImageUrl),
		ImageLuminance:   row.ImageLuminance,
		WearCount:        int(row.WearCount),
		Laundry:          Laundry{WearsSinceWash: int(row.WearsSinceWash)},
		SourceURL:        rowString(row.SourceUrl),
		Retailer:         rowString(row.Retailer),
		AccessoryType:    rowString(row.AccessoryType),
		OuterwearType:    rowString(row.OuterwearType),
		Formality:        rowString(row.Formality),
		Pattern:          rowString(row.Pattern),
		WashingDetails:   rowString(row.WashingDetails),
		CareInstructions: ItemCareFromJSON(row.CareInstructions),
		OutdoorLayer:     row.OutdoorLayer,
		CareAI:           rowString(row.CareAi),
		Favourite:        row.Favourite,
		InWash:           row.InWash,
		AtRepair:         row.AtRepair,
		RepairDueOn:      dateFromRow(row.RepairDueOn),
		RepairNextDueOn:  dateFromRow(row.RepairNextDueOn),
		IsDraft:          row.IsDraft,
		Seasons:          NormalizeSeasons(row.Seasons),
		Archived:         row.ArchivedAt.Valid,
		ArchivedNote:     rowString(row.ArchivedNote),
		Archive:          archiveDetailsFromRow(row),
		CreatedAt:        rowTimestamp(row.CreatedAt),
	}
	if row.GroupID.Valid {
		groupID := row.GroupID.UUID
		item.GroupID = &groupID
	}
	if row.PriceMinor != nil && row.Currency != nil {
		item.Price = &Money{Minor: *row.PriceMinor, Currency: *row.Currency}
	}
	if row.AcquiredOn.Valid {
		item.AcquiredOn = &row.AcquiredOn.Time
	}
	if row.InWashSince.Valid {
		item.InWashSince = &row.InWashSince.Time
	}
	if row.LaundryThreshold != nil {
		threshold := int(*row.LaundryThreshold)
		item.LaundryThreshold = &threshold
	}
	item.Materials = DecodeMaterials(row.Materials)
	if row.FitLevel != nil {
		item.Fit = ItemFit{Level: FitLevel(*row.FitLevel), SetAt: rowTimestamp(row.FitSetAt), SetBy: FitSetBy(rowString(row.FitSetBy))}
		if row.FitCheckID.Valid {
			item.Fit.CheckID = row.FitCheckID.UUID
		}
	}
	return item
}

func ItemCareFromJSON(raw []byte) []carelabel.Instruction {
	var out []carelabel.Instruction
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func encodeCare(in []carelabel.Instruction) ([]byte, error) {
	rows, err := carelabel.Normalize(in)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return nil, fmt.Errorf("failed to encode care instructions: %w", err)
	}
	return raw, nil
}

func DecodeMaterials(raw []byte) []Material {
	var materials []Material
	if json.Unmarshal(raw, &materials) != nil || len(materials) == 0 {
		return nil
	}
	return materials
}

func encodeItemMaterials(materials []Material) ([]byte, error) {
	if materials == nil {
		materials = []Material{}
	}
	data, err := json.Marshal(materials)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal materials: %w", err)
	}
	return data, nil
}

func rowString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func optionalStringParam(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func nullableUUID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

func itemThresholdParam(threshold *int) *int32 {
	if threshold == nil {
		return nil
	}
	value := int32(*threshold)
	return &value
}

func itemPriceParams(price *Money) (*int64, *string) {
	if price == nil {
		return nil, nil
	}
	return &price.Minor, &price.Currency
}

func rowTimestamp(ts pgtype.Timestamptz) time.Time {
	if !ts.Valid {
		return time.Time{}
	}
	return ts.Time
}

func isRowNotFound(err error) bool {
	var pgErr *pgconn.PgError
	return errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrNotFound) || (errors.As(err, &pgErr) && pgErr.Code == "42501")
}

type itemSizeColumns struct {
	system  *string
	value   *string
	extra   []byte
	fit     *string
	fitNote *string
}

func itemSizeParams(size ItemSize) (itemSizeColumns, error) {
	extra := size.Extra
	if extra == nil {
		extra = []Size{}
	}
	encoded, err := json.Marshal(extra)
	if err != nil {
		return itemSizeColumns{}, fmt.Errorf("failed to marshal extra sizes: %w", err)
	}
	cols := itemSizeColumns{
		extra:   encoded,
		fit:     optionalStringParam(string(size.Fit)),
		fitNote: optionalStringParam(size.FitNote),
	}
	if size.Main != nil {
		cols.system = optionalStringParam(string(size.Main.System))
		cols.value = optionalStringParam(size.Main.Value)
	}
	return cols, nil
}

func itemSizeFromRow(row db.Item) ItemSize {
	size := ItemSize{Fit: Fit(rowString(row.SizeFit)), FitNote: rowString(row.SizeFitNote)}
	if row.SizeSystem != nil && row.SizeValue != nil {
		size.Main = &Size{System: SizeSystem(*row.SizeSystem), Value: *row.SizeValue}
	}
	if err := json.Unmarshal(row.SizeExtra, &size.Extra); err != nil || len(size.Extra) == 0 {
		size.Extra = nil
	}
	return size
}

func validSwatch(name string) string {
	if colours.Valid(name) {
		return name
	}
	return ""
}

func swatchOrMatch(name, color string) string {
	if colours.Valid(name) {
		return name
	}
	return colours.Match(color)
}

func formalityFilterParam(raw string) string {
	if raw == "none" {
		return raw
	}
	v, _ := ParseFormality(raw)
	return v
}

func patternFilterParam(raw string) string {
	v, _ := ParsePattern(raw)
	return v
}
