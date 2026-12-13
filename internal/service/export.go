package service

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

const ExportVersion = 1

type Export struct {
	Version     int                 `json:"version"`
	ExportedAt  time.Time           `json:"exported_at"`
	User        ExportUser          `json:"user"`
	Settings    ExportSettings      `json:"settings"`
	Items       []ExportItem        `json:"items"`
	Outfits     []ExportOutfit      `json:"outfits"`
	WearHistory []ExportWear        `json:"wear_history"`
	Calendar    []ExportCalendarDay `json:"calendar"`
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
}

type ExportLocation struct {
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type ExportItem struct {
	ID               uuid.UUID    `json:"id"`
	Name             string       `json:"name"`
	Description      string       `json:"description,omitempty"`
	Category         string       `json:"category"`
	AccessoryType    string       `json:"accessory_type,omitempty"`
	Brand            string       `json:"brand,omitempty"`
	Color            string       `json:"color,omitempty"`
	Size             string       `json:"size,omitempty"`
	Materials        []Material   `json:"materials,omitempty"`
	WashingDetails   string       `json:"washing_details,omitempty"`
	Price            *ExportMoney `json:"price"`
	SourceURL        string       `json:"source_url,omitempty"`
	AcquiredOn       string       `json:"acquired_on,omitempty"`
	WearCount        int          `json:"wear_count"`
	WearsSinceWash   int          `json:"wears_since_wash"`
	LaundryThreshold *int         `json:"laundry_threshold,omitempty"`
	OutdoorLayer     *bool        `json:"outdoor_layer,omitempty"`
	Favourite        bool         `json:"favourite,omitempty"`
	Seasons          []string     `json:"seasons,omitempty"`
	Image            *ExportImage `json:"image"`
	ArchivedAt       *time.Time   `json:"archived_at"`
	CreatedAt        time.Time    `json:"created_at"`
	UpdatedAt        time.Time    `json:"updated_at"`
}

type ExportMoney struct {
	Minor    int64  `json:"minor"`
	Currency string `json:"currency"`
}

type ExportImage struct {
	Key string `json:"key"`
	URL string `json:"url"`
}

type ExportOutfit struct {
	ID          uuid.UUID   `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Tags        []string    `json:"tags,omitempty"`
	Favourite   bool        `json:"favourite,omitempty"`
	Seasons     []string    `json:"seasons,omitempty"`
	ItemIDs     []uuid.UUID `json:"item_ids"`
	CreatedAt   time.Time   `json:"created_at"`
}

type ExportWear struct {
	ItemID    uuid.UUID `json:"item_id"`
	WornOn    string    `json:"worn_on"`
	Source    string    `json:"source"`
	Notes     string    `json:"notes,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type ExportCalendarDay struct {
	Date     string      `json:"date"`
	OutfitID uuid.UUID   `json:"outfit_id"`
	Status   string      `json:"status"`
	ItemIDs  []uuid.UUID `json:"item_ids,omitempty"`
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
