package service

import (
	"gothreads/internal/service/carelabel"

	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

const ExportVersion = 4

type Export struct {
	Version         int                    `json:"version"`
	ExportedAt      time.Time              `json:"exported_at"`
	User            ExportUser             `json:"user"`
	Settings        ExportSettings         `json:"settings"`
	Sizes           ExportSizes            `json:"sizes"`
	Items           []ExportItem           `json:"items"`
	Outfits         []ExportOutfit         `json:"outfits"`
	WearHistory     []ExportWear           `json:"wear_history"`
	WashEvents      []ExportWash           `json:"wash_events"`
	Calendar        []ExportCalendarDay    `json:"calendar"`
	Occasions       []ExportOccasion       `json:"occasions"`
	Repairs         []ExportRepair         `json:"repairs"`
	ColourOverrides []ExportColourOverride `json:"colour_overrides"`
	InsightStates   []ExportInsightState   `json:"insight_states"`
	Collections     []ExportCollection     `json:"collections"`
	Wishlist        []ExportWant           `json:"wishlist"`
	Trips           []ExportTrip           `json:"trips"`
	Achievements    []ExportAchievement    `json:"achievements"`
	Fit             ExportFitData          `json:"fit"`
	MissingFiles    []string               `json:"missing_files,omitempty"`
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
	Timezone  string  `json:"timezone,omitempty"`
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
	ID                  uuid.UUID               `json:"id"`
	Name                string                  `json:"name"`
	Description         string                  `json:"description,omitempty"`
	Category            string                  `json:"category"`
	AccessoryType       string                  `json:"accessory_type,omitempty"`
	OuterwearType       string                  `json:"outerwear_type,omitempty"`
	Brand               string                  `json:"brand,omitempty"`
	Color               string                  `json:"color,omitempty"`
	ColorSwatch         string                  `json:"color_swatch,omitempty"`
	Size                *ExportSize             `json:"size,omitempty"`
	Materials           []Material              `json:"materials,omitempty"`
	WashingDetails      string                  `json:"washing_details,omitempty"`
	CareInstructions    []carelabel.Instruction `json:"care_instructions,omitempty"`
	Price               *ExportMoney            `json:"price"`
	SourceURL           string                  `json:"source_url,omitempty"`
	Retailer            string                  `json:"retailer,omitempty"`
	AcquiredOn          string                  `json:"acquired_on,omitempty"`
	WearCount           int                     `json:"wear_count"`
	WearsSinceWash      int                     `json:"wears_since_wash"`
	LaundryThreshold    *int                    `json:"laundry_threshold,omitempty"`
	OutdoorLayer        *bool                   `json:"outdoor_layer,omitempty"`
	Favourite           bool                    `json:"favourite,omitempty"`
	Seasons             []string                `json:"seasons,omitempty"`
	IsDraft             bool                    `json:"is_draft,omitempty"`
	Image               *ExportImage            `json:"image"`
	Photos              []ExportImage           `json:"photos,omitempty"`
	Fit                 *ExportFit              `json:"fit,omitempty"`
	FitPhotos           []ExportFitPhoto        `json:"fit_photos,omitempty"`
	ArchivedAt          *time.Time              `json:"archived_at"`
	InWash              bool                    `json:"in_wash,omitempty"`
	InWashSince         *time.Time              `json:"in_wash_since,omitempty"`
	GroupID             *uuid.UUID              `json:"group_id,omitempty"`
	ArchivedNote        string                  `json:"archived_note,omitempty"`
	CareAI              string                  `json:"care_ai,omitempty"`
	FitCheckID          *uuid.UUID              `json:"fit_check_id,omitempty"`
	ArchiveDestination  string                  `json:"archive_destination,omitempty"`
	ArchiveWhy          string                  `json:"archive_why,omitempty"`
	ArchiveAmount       *ExportMoney            `json:"archive_amount,omitempty"`
	LeftOn              string                  `json:"left_on,omitempty"`
	Formality           string                  `json:"formality,omitempty"`
	FormalityReviewedAt *time.Time              `json:"formality_reviewed_at,omitempty"`
	CreatedAt           time.Time               `json:"created_at"`
	UpdatedAt           time.Time               `json:"updated_at"`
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
	ID          uuid.UUID `json:"id,omitzero"`
	Key         string    `json:"key,omitempty"`
	URL         string    `json:"url,omitempty"`
	File        string    `json:"file,omitempty"`
	ContentType string    `json:"content_type,omitempty"`
	// Data holds wishlist images, which live in the database rather than S3.
	Data []byte `json:"-"`
}

type ExportOutfit struct {
	ID           uuid.UUID          `json:"id"`
	Name         string             `json:"name"`
	Description  string             `json:"description,omitempty"`
	Tags         []string           `json:"tags,omitempty"`
	Favourite    bool               `json:"favourite,omitempty"`
	ManualRating *int               `json:"manual_rating,omitempty"`
	Seasons      []string           `json:"seasons,omitempty"`
	Items        []ExportOutfitItem `json:"items"`
	ItemIDs      []uuid.UUID        `json:"item_ids,omitempty"`
	Photos       []ExportImage      `json:"photos,omitempty"`
	IsDraft      bool               `json:"is_draft,omitempty"`
	AIRating     json.RawMessage    `json:"ai_rating,omitempty"`
	CreatedAt    time.Time          `json:"created_at"`
	Occasion     string             `json:"occasion,omitempty"`
}

type ExportOutfitItem struct {
	ItemID   uuid.UUID `json:"item_id"`
	Position int       `json:"position"`
}

type ExportWear struct {
	ID              uuid.UUID  `json:"id,omitzero"`
	CalendarEntryID *uuid.UUID `json:"calendar_entry_id,omitempty"`
	ItemID          uuid.UUID  `json:"item_id"`
	WornOn          string     `json:"worn_on"`
	Source          string     `json:"source"`
	Notes           string     `json:"notes,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

type ExportWash struct {
	ID          uuid.UUID `json:"id"`
	ItemID      uuid.UUID `json:"item_id"`
	WashedOn    string    `json:"washed_on"`
	WearsBefore int       `json:"wears_before"`
	CreatedAt   time.Time `json:"created_at"`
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

type ExportRepair struct {
	ID          uuid.UUID           `json:"id"`
	ItemID      uuid.UUID           `json:"item_id"`
	Kind        string              `json:"kind"`
	Description string              `json:"description"`
	Cost        *ExportMoney        `json:"cost,omitempty"`
	DoneBy      string              `json:"done_by,omitempty"`
	DroppedOn   string              `json:"dropped_on,omitempty"`
	DueOn       string              `json:"due_on,omitempty"`
	DoneOn      string              `json:"done_on,omitempty"`
	Photos      []ExportRepairPhoto `json:"photos,omitempty"`
	CreatedAt   time.Time           `json:"created_at"`
	UpdatedAt   time.Time           `json:"updated_at"`
}

type ExportRepairPhoto struct {
	Stage string      `json:"stage"`
	Image ExportImage `json:"image"`
}

type ExportColourOverride struct {
	SwatchA   string    `json:"swatch_a"`
	SwatchB   string    `json:"swatch_b"`
	Verdict   string    `json:"verdict"`
	CreatedAt time.Time `json:"created_at"`
}

type ExportInsightState struct {
	Key         string    `json:"key"`
	Rule        string    `json:"rule"`
	State       string    `json:"state"`
	Action      string    `json:"action,omitempty"`
	SnoozeUntil string    `json:"snooze_until,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type ExportAchievement struct {
	Kind      string          `json:"kind"`
	RefKey    string          `json:"ref_key,omitempty"`
	ItemID    *uuid.UUID      `json:"item_id,omitempty"`
	OutfitID  *uuid.UUID      `json:"outfit_id,omitempty"`
	TripID    *uuid.UUID      `json:"trip_id,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	EarnedOn  string          `json:"earned_on"`
	SeenAt    *time.Time      `json:"seen_at,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

type ExportCollection struct {
	ID          uuid.UUID              `json:"id"`
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Season      string                 `json:"season,omitempty"`
	TargetCount *int                   `json:"target_count,omitempty"`
	Items       []ExportCollectionItem `json:"items"`
	CreatedAt   time.Time              `json:"created_at"`
	UpdatedAt   time.Time              `json:"updated_at"`
}

type ExportCollectionItem struct {
	ItemID  uuid.UUID `json:"item_id"`
	AddedAt time.Time `json:"added_at"`
}

type ExportWant struct {
	ID         uuid.UUID         `json:"id"`
	Kind       string            `json:"kind"`
	Name       string            `json:"name"`
	Notes      string            `json:"notes,omitempty"`
	Brand      string            `json:"brand,omitempty"`
	Category   string            `json:"category,omitempty"`
	SizeSystem string            `json:"size_system,omitempty"`
	SizeValue  string            `json:"size_value,omitempty"`
	FitLine    string            `json:"fit_line,omitempty"`
	Swatch     string            `json:"swatch,omitempty"`
	Formality  string            `json:"formality,omitempty"`
	Links      []ExportWantLink  `json:"links,omitempty"`
	Photos     []ExportWantPhoto `json:"photos,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
}

type ExportWantLink struct {
	ID              uuid.UUID    `json:"id"`
	URL             string       `json:"url"`
	Price           *ExportMoney `json:"price,omitempty"`
	CheckedAt       *time.Time   `json:"checked_at,omitempty"`
	PreviewTitle    string       `json:"preview_title,omitempty"`
	HasPreviewImage bool         `json:"has_preview_image,omitempty"`
	Brand           string       `json:"brand,omitempty"`
	PreviewImage    *ExportImage `json:"preview_image,omitempty"`
	CreatedAt       time.Time    `json:"created_at"`
}

type ExportWantPhoto struct {
	LinkID *uuid.UUID  `json:"link_id,omitempty"`
	Image  ExportImage `json:"image"`
}

type ExportTrip struct {
	ID                  uuid.UUID            `json:"id"`
	Destination         string               `json:"destination"`
	DepartOn            string               `json:"depart_on"`
	ReturnOn            string               `json:"return_on"`
	Bag                 string               `json:"bag"`
	ShoeCap             *int64               `json:"shoe_cap,omitempty"`
	Prompt              string               `json:"prompt,omitempty"`
	PlanVersion         int64                `json:"plan_version"`
	Location            *ExportTripLocation  `json:"location,omitempty"`
	WashPromptDismissed bool                 `json:"wash_prompt_dismissed,omitempty"`
	Items               []ExportTripItem     `json:"items,omitempty"`
	Looks               []ExportTripLook     `json:"looks,omitempty"`
	DayDrafts           []ExportTripDayDraft `json:"day_drafts,omitempty"`
}

type ExportTripLocation struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type ExportTripItem struct {
	ItemID         uuid.UUID `json:"item_id"`
	Extra          bool      `json:"extra,omitempty"`
	Worn           bool      `json:"worn,omitempty"`
	Packed         bool      `json:"packed,omitempty"`
	LaundryIgnored bool      `json:"laundry_ignored,omitempty"`
}

type ExportTripLook struct {
	Date    string      `json:"date"`
	Title   string      `json:"title,omitempty"`
	ItemIDs []uuid.UUID `json:"item_ids,omitempty"`
}

type ExportTripDayDraft struct {
	Day      string    `json:"day"`
	OutfitID uuid.UUID `json:"outfit_id"`
}

type ExportFitData struct {
	Guides []ExportFitGuide `json:"guides"`
	Rules  []ExportFitRule  `json:"rules"`
	Checks []ExportFitCheck `json:"checks"`
	Events []ExportFitEvent `json:"events"`
}

type ExportFitGuide struct {
	ID        uuid.UUID    `json:"id"`
	Category  string       `json:"category"`
	ItemID    *uuid.UUID   `json:"item_id,omitempty"`
	Kind      string       `json:"kind"`
	URL       string       `json:"url,omitempty"`
	Image     *ExportImage `json:"image,omitempty"`
	Title     string       `json:"title"`
	Content   string       `json:"content,omitempty"`
	CreatedAt time.Time    `json:"created_at"`
}

type ExportFitRule struct {
	ID        uuid.UUID  `json:"id"`
	Category  string     `json:"category"`
	Position  int        `json:"position"`
	Name      string     `json:"name"`
	Rule      string     `json:"rule"`
	GuideID   *uuid.UUID `json:"guide_id,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type ExportFitCheck struct {
	ID         uuid.UUID       `json:"id"`
	ItemID     uuid.UUID       `json:"item_id"`
	Status     string          `json:"status"`
	Level      *int            `json:"level,omitempty"`
	Verdict    string          `json:"verdict,omitempty"`
	Tip        string          `json:"tip,omitempty"`
	Findings   json.RawMessage `json:"findings,omitempty"`
	Rules      json.RawMessage `json:"rules,omitempty"`
	SavedLevel *int            `json:"saved_level,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
}

type ExportFitEvent struct {
	ID        uuid.UUID  `json:"id"`
	ItemID    uuid.UUID  `json:"item_id"`
	Level     *int       `json:"level,omitempty"`
	SetBy     string     `json:"set_by,omitempty"`
	CheckID   *uuid.UUID `json:"check_id,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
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
