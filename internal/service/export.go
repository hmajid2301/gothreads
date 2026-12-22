package service

import (
	"gothreads/internal/service/carelabel"

	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

const ExportVersion = 3

type Export struct {
	Version      int                 `json:"version"`
	ExportedAt   time.Time           `json:"exported_at"`
	User         ExportUser          `json:"user"`
	Settings     ExportSettings      `json:"settings"`
	Sizes        ExportSizes         `json:"sizes"`
	Items        []ExportItem        `json:"items"`
	Outfits      []ExportOutfit      `json:"outfits"`
	WearHistory  []ExportWear        `json:"wear_history"`
	Calendar     []ExportCalendarDay `json:"calendar"`
	Occasions    []ExportOccasion    `json:"occasions"`
	MissingFiles []string            `json:"missing_files,omitempty"`
}

type ExportUser struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

type ExportSettings struct {
	LaundryThreshold          int             `json:"laundry_threshold"`
	CategoryLaundryThresholds map[string]int  `json:"category_laundry_thresholds"`
	Location                  *ExportLocation `json:"location"`
	BuilderHideAccessories    bool            `json:"builder_hide_accessories"`
	MinFit                    int             `json:"min_fit"`
}

type ExportLocation struct {
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type ExportSizes struct {
	Units        string              `json:"units"`
	Measurements []ExportMeasurement `json:"measurements"`
	MySizes      []ExportMySize      `json:"my_sizes"`
}

type ExportMeasurement struct {
	Kind      string    `json:"kind"`
	Value     int       `json:"value"`
	Unit      string    `json:"unit"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ExportMySize struct {
	Category string `json:"category"`
	Brand    string `json:"brand,omitempty"`
	System   string `json:"system"`
	Value    string `json:"value"`
}

type ExportSize struct {
	System  string `json:"system"`
	Value   string `json:"value"`
	Extra   []Size `json:"extra,omitempty"`
	Fit     string `json:"fit,omitempty"`
	FitNote string `json:"fit_note,omitempty"`
}

type ExportItem struct {
	ID               uuid.UUID               `json:"id"`
	Name             string                  `json:"name"`
	Description      string                  `json:"description,omitempty"`
	Category         string                  `json:"category"`
	AccessoryType    string                  `json:"accessory_type,omitempty"`
	OuterwearType    string                  `json:"outerwear_type,omitempty"`
	Brand            string                  `json:"brand,omitempty"`
	Color            string                  `json:"color,omitempty"`
	ColorSwatch      string                  `json:"color_swatch,omitempty"`
	Size             *ExportSize             `json:"size,omitempty"`
	Materials        []Material              `json:"materials,omitempty"`
	WashingDetails   string                  `json:"washing_details,omitempty"`
	CareInstructions []carelabel.Instruction `json:"care_instructions,omitempty"`
	Price            *ExportMoney            `json:"price"`
	SourceURL        string                  `json:"source_url,omitempty"`
	AcquiredOn       string                  `json:"acquired_on,omitempty"`
	WearCount        int                     `json:"wear_count"`
	WearsSinceWash   int                     `json:"wears_since_wash"`
	LaundryThreshold *int                    `json:"laundry_threshold,omitempty"`
	OutdoorLayer     *bool                   `json:"outdoor_layer,omitempty"`
	Favourite        bool                    `json:"favourite,omitempty"`
	Seasons          []string                `json:"seasons,omitempty"`
	IsDraft          bool                    `json:"is_draft,omitempty"`
	Image            *ExportImage            `json:"image"`
	Photos           []ExportImage           `json:"photos,omitempty"`
	Fit              *ExportFit              `json:"fit,omitempty"`
	FitPhotos        []ExportFitPhoto        `json:"fit_photos,omitempty"`
	ArchivedAt       *time.Time              `json:"archived_at"`
	CreatedAt        time.Time               `json:"created_at"`
	UpdatedAt        time.Time               `json:"updated_at"`
}

type ExportMoney struct {
	Minor    int64  `json:"minor"`
	Currency string `json:"currency"`
}

type ExportFit struct {
	Level int       `json:"level"`
	Label string    `json:"label"`
	SetBy string    `json:"set_by"`
	SetAt time.Time `json:"set_at"`
}

type ExportFitPhoto struct {
	Pose  string      `json:"pose"`
	Image ExportImage `json:"image"`
}

type ExportImage struct {
	ID   uuid.UUID `json:"id,omitzero"`
	Key  string    `json:"key"`
	URL  string    `json:"url"`
	File string    `json:"file,omitempty"`
}

type ExportOutfit struct {
	ID           uuid.UUID     `json:"id"`
	Name         string        `json:"name"`
	Description  string        `json:"description,omitempty"`
	Tags         []string      `json:"tags,omitempty"`
	Favourite    bool          `json:"favourite,omitempty"`
	ManualRating *int          `json:"manual_rating,omitempty"`
	Seasons      []string      `json:"seasons,omitempty"`
	ItemIDs      []uuid.UUID   `json:"item_ids"`
	Photos       []ExportImage `json:"photos,omitempty"`
	IsDraft      bool          `json:"is_draft,omitempty"`
	CreatedAt    time.Time     `json:"created_at"`
}

type ExportWear struct {
	ItemID    uuid.UUID `json:"item_id"`
	WornOn    string    `json:"worn_on"`
	Source    string    `json:"source"`
	Notes     string    `json:"notes,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type ExportCalendarDay struct {
	ID          uuid.UUID    `json:"id"`
	Label       string       `json:"label,omitempty"`
	Date        string       `json:"date"`
	OutfitID    uuid.UUID    `json:"outfit_id"`
	Status      string       `json:"status"`
	ItemIDs     []uuid.UUID  `json:"item_ids,omitempty"`
	OccasionIDs []uuid.UUID  `json:"occasion_ids,omitempty"`
	Photo       *ExportImage `json:"photo,omitempty"`
}

type ExportOccasion struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Archived bool      `json:"archived,omitempty"`
}

type ExportStore interface {
	Export(ctx context.Context) (Export, error)
}

type ExportService struct {
	store ExportStore
	now   func() time.Time
}

func NewExportService(store ExportStore) *ExportService {
	return &ExportService{store: store, now: time.Now}
}

func (s *ExportService) Export(ctx context.Context) (Export, error) {
	export, err := s.store.Export(ctx)
	if err != nil {
		return Export{}, fmt.Errorf("failed to export account data: %w", err)
	}
	export.Version = ExportVersion
	export.ExportedAt = s.now().UTC()
	return export, nil
}
