package service

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gofrs/uuid/v5"
)

type MySize struct {
	ID       uuid.UUID
	Category string
	Brand    string
	Size     Size
}

type OwnedSize struct {
	Category  string
	Brand     string
	Size      Size
	Count     int
	RunsSmall int
	RunsLarge int
}

type SizeHint struct {
	Category string
	Brand    string
	Size     Size
	Count    int
	Text     string
}

type SizesPage struct {
	Units        Units
	Measurements []Measurement
	Estimates    map[MeasurementKind]MeasurementEstimate
	MySizes      []MySize
	Hints        []SizeHint
	Rows         []SizeRow
	Other        []MySize
}

type SizesStore interface {
	ListMeasurements(ctx context.Context) ([]Measurement, error)
	SetMeasurements(ctx context.Context, userID uuid.UUID, values map[MeasurementKind]int) error
	ListMySizes(ctx context.Context) ([]MySize, error)
	UpsertMySize(ctx context.Context, userID uuid.UUID, s MySize) (MySize, error)
	DeleteMySize(ctx context.Context, id uuid.UUID) error
	ListOwnedSizes(ctx context.Context) ([]OwnedSize, error)
}

type SizesService struct {
	store    SizesStore
	settings SettingsStore
}

type NewSizesServiceInput struct {
	Store    SizesStore
	Settings SettingsStore
}

func NewSizesService(in NewSizesServiceInput) *SizesService {
	return &SizesService{store: in.Store, settings: in.Settings}
}

func (s *SizesService) Page(ctx context.Context) (SizesPage, error) {
	settings, err := s.settings.GetSettings(ctx)
	if err != nil {
		return SizesPage{}, fmt.Errorf("failed to get settings: %w", err)
	}
	measurements, err := s.store.ListMeasurements(ctx)
	if err != nil {
		return SizesPage{}, fmt.Errorf("failed to list measurements: %w", err)
	}
	mine, err := s.store.ListMySizes(ctx)
	if err != nil {
		return SizesPage{}, fmt.Errorf("failed to list my sizes: %w", err)
	}
	owned, err := s.store.ListOwnedSizes(ctx)
	if err != nil {
		return SizesPage{}, fmt.Errorf("failed to list owned sizes: %w", err)
	}
	rows, other := SizeRows(owned, mine)
	return SizesPage{
		Units:        settings.Units,
		Measurements: measurements,
		Estimates:    EstimateMeasurements(owned, measurements),
		MySizes:      mine,
		Hints:        SizeHints(owned, mine),
		Rows:         rows,
		Other:        other,
	}, nil
}

type SetMeasurementsInput struct {
	UserID uuid.UUID
	Units  Units
	Values map[MeasurementKind]string
}

func (s *SizesService) SetMeasurements(ctx context.Context, in SetMeasurementsInput) error {
	units := in.Units
	if units == "" {
		settings, err := s.settings.GetSettings(ctx)
		if err != nil {
			return fmt.Errorf("failed to get settings: %w", err)
		}
		units = settings.Units
	}
	inputs := in.Values
	for _, kind := range slices.Sorted(maps.Keys(inputs)) {
		if !kind.known() {
			return MeasurementError{Kind: kind}
		}
	}
	values := make(map[MeasurementKind]int, len(inputs))
	for _, kind := range MeasurementKinds {
		input, ok := inputs[kind]
		if !ok {
			continue
		}
		v, err := ParseMeasurement(kind, input, units)
		if err != nil {
			return err
		}
		values[kind] = v
	}
	if err := s.store.SetMeasurements(ctx, in.UserID, values); err != nil {
		return fmt.Errorf("failed to save measurements: %w", err)
	}
	return nil
}

func (s *SizesService) SaveMySize(ctx context.Context, userID uuid.UUID, in MySize) (MySize, error) {
	size, err := NormalizeSize(in.Category, in.Size)
	if err != nil {
		return MySize{}, err
	}
	in.Size = size
	in.Brand = strings.TrimSpace(in.Brand)
	saved, err := s.store.UpsertMySize(ctx, userID, in)
	if err != nil {
		return MySize{}, fmt.Errorf("failed to save my size: %w", err)
	}
	return saved, nil
}

func (s *SizesService) DeleteMySize(ctx context.Context, id uuid.UUID) error {
	if err := s.store.DeleteMySize(ctx, id); err != nil {
		return fmt.Errorf("failed to delete my size: %w", err)
	}
	return nil
}

type hintKey struct {
	category string
	brand    string
	size     Size
}

func SizeHints(owned []OwnedSize, mine []MySize) []SizeHint {
	saved := make(map[hintKey]bool, len(mine))
	for _, m := range mine {
		saved[hintKey{m.Category, strings.ToLower(m.Brand), m.Size}] = true
	}

	type agg struct {
		brand               string
		count, small, large int
	}
	grouped := map[hintKey]*agg{}
	add := func(key hintKey, brand string, o OwnedSize) {
		a, ok := grouped[key]
		if !ok {
			a = &agg{brand: brand}
			grouped[key] = a
		}
		a.count += o.Count
		a.small += o.RunsSmall
		a.large += o.RunsLarge
	}
	for _, o := range owned {
		brand := strings.TrimSpace(o.Brand)
		if brand != "" {
			add(hintKey{o.Category, strings.ToLower(brand), o.Size}, brand, o)
		}
		add(hintKey{o.Category, "", o.Size}, "", o)
	}

	hints := make([]SizeHint, 0, len(grouped))
	for key, a := range grouped {
		if saved[key] {
			continue
		}
		text := fmt.Sprintf("You own %d %s%s in %s", a.count, brandPrefix(a.brand), CategoryNoun(key.category, a.count), key.size)
		text += fitSuffix(a.small, a.large)
		hints = append(hints, SizeHint{Category: key.category, Brand: a.brand, Size: key.size, Count: a.count, Text: text})
	}
	slices.SortFunc(hints, func(a, b SizeHint) int {
		return cmp.Or(
			cmp.Compare(b.Count, a.Count),
			cmp.Compare(a.Category, b.Category),
			cmp.Compare(strings.ToLower(a.Brand), strings.ToLower(b.Brand)),
			cmp.Compare(a.Size.Key(), b.Size.Key()),
		)
	})
	return hints
}

func CategoryNoun(category string, count int) string {
	singular, plural := strings.ToLower(category), strings.ToLower(category)
	switch category {
	case "Tops":
		singular = "top"
	case "Bottoms":
		singular = "bottom"
	case "Shoes":
		singular, plural = "pair of shoes", "pairs of shoes"
	case "Outerwear":
		singular, plural = "outerwear piece", "outerwear pieces"
	case "Accessories":
		singular = "accessory"
	case "Dresses":
		singular = "dress"
	}
	if count == 1 {
		return singular
	}
	return plural
}

func brandPrefix(brand string) string {
	if brand == "" {
		return ""
	}
	return fmt.Sprintf("%s ", brand)
}

func fitSuffix(small, large int) string {
	var parts []string
	if small > 0 {
		parts = append(parts, fmt.Sprintf("%d runs small", small))
	}
	if large > 0 {
		parts = append(parts, fmt.Sprintf("%d runs large", large))
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf(" (%s)", strings.Join(parts, ", "))
}
