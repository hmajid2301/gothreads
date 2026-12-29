package jobpayloads

import (
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"
)

type AnalyzeUploadJob struct {
	JobID             uuid.UUID  `json:"job_id"`
	SourceImageKey    string     `json:"source_image_key"`
	SourceContentType string     `json:"source_content_type,omitempty"`
	SourceFilename    string     `json:"source_filename,omitempty"`
	KeepBackground    bool       `json:"keep_background,omitempty"`
	OutfitID          *uuid.UUID `json:"outfit_id,omitempty"`
	CategoryHint      string     `json:"category_hint,omitempty"`
}

type OutfitSuggestJob struct {
	JobID       uuid.UUID   `json:"job_id"`
	Tags        []string    `json:"tags"`
	Occasion    string      `json:"occasion,omitempty"`
	KeepItemIDs []uuid.UUID `json:"keep_item_ids,omitempty"`
	Category    string      `json:"category,omitempty"`
	Brief       string      `json:"brief,omitempty"`
	Timezone    string      `json:"timezone,omitempty"`
	OutfitSuggestTrip
}

type OutfitSuggestTrip struct {
	Context     string      `json:"trip_context,omitempty"`
	Weather     string      `json:"trip_weather,omitempty"`
	Season      string      `json:"season,omitempty"`
	OnlyItemIDs []uuid.UUID `json:"only_item_ids,omitempty"`
	Day         string      `json:"trip_day,omitempty"`
}

func (j OutfitSuggestJob) AllTags() []string {
	if len(j.Tags) == 0 && j.Occasion != "" {
		return []string{j.Occasion}
	}
	return j.Tags
}

type OutfitSuggestState struct {
	Tags        []string          `json:"tags"`
	KeepItemIDs []uuid.UUID       `json:"keep_item_ids,omitempty"`
	Category    string            `json:"category,omitempty"`
	Brief       string            `json:"brief,omitempty"`
	Trip        OutfitSuggestTrip `json:"trip,omitempty"`
}

type TripSuggestJob struct {
	JobID    uuid.UUID `json:"job_id"`
	Timezone string    `json:"timezone,omitempty"`
}

type TripSuggestState struct {
	TripID      uuid.UUID `json:"trip_id"`
	PlanVersion int64     `json:"plan_version"`
}

type OutfitRateJob struct {
	JobID   uuid.UUID   `json:"job_id"`
	ItemIDs []uuid.UUID `json:"item_ids"`
}

type OutfitRateState struct {
	ItemIDs []uuid.UUID `json:"item_ids"`
}

type AnalyzeUploadState struct {
	BatchID           string `json:"batch_id"`
	SourceFilename    string `json:"source_filename"`
	SourceImageKey    string `json:"source_image_key"`
	SourceContentType string `json:"source_content_type"`
	OutfitID          string `json:"outfit_id,omitempty"`
	KeepBackground    bool   `json:"keep_background,omitempty"`
	CategoryHint      string `json:"category_hint,omitempty"`
	RetriedAs         string `json:"retried_as,omitempty"`
}

func MarshalAnalyzeUploadState(state AnalyzeUploadState) ([]byte, error) {
	payload, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal analyze upload state: %w", err)
	}

	return payload, nil
}

func UnmarshalAnalyzeUploadState(payload []byte) (AnalyzeUploadState, error) {
	var state AnalyzeUploadState
	if len(payload) == 0 {
		return state, nil
	}

	if err := json.Unmarshal(payload, &state); err != nil {
		return AnalyzeUploadState{}, fmt.Errorf("failed to unmarshal analyze upload state: %w", err)
	}

	return state, nil
}

func MarshalOutfitSuggestJob(payload OutfitSuggestJob) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal outfit suggest payload: %w", err)
	}

	return body, nil
}

func MarshalOutfitSuggestState(payload OutfitSuggestState) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal outfit suggest state: %w", err)
	}

	return body, nil
}

func MarshalOutfitRateJob(payload OutfitRateJob) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal outfit rate payload: %w", err)
	}

	return body, nil
}

func MarshalOutfitRateState(payload OutfitRateState) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal outfit rate state: %w", err)
	}

	return body, nil
}

type WardrobeAnalyzeJob struct {
	JobID uuid.UUID `json:"job_id"`
}

type OutfitGapsRankJob struct {
	JobID uuid.UUID `json:"job_id"`
}

type TasteRefreshJob struct {
	JobID uuid.UUID `json:"job_id"`
}

type FormalityBackfillJob struct {
	JobID uuid.UUID `json:"job_id"`
}

type WantFitJob struct {
	JobID  uuid.UUID `json:"job_id"`
	WantID uuid.UUID `json:"want_id"`
}

type AccountPurgeStorageJob struct {
	UserID uuid.UUID `json:"user_id"`
}

type AccountPurgeKeysJob struct {
	Keys []string `json:"keys"`
}

type AccountImportJob struct {
	UserID   uuid.UUID `json:"user_id"`
	ImportID uuid.UUID `json:"import_id"`
}

type ImportLinkJob struct {
	JobID     uuid.UUID  `json:"job_id"`
	SourceURL string     `json:"source_url"`
	PageHTML  string     `json:"page_html,omitempty"`
	OutfitID  *uuid.UUID `json:"outfit_id,omitempty"`
}

type ImportLinkState struct {
	BatchID       string `json:"batch_id"`
	SourceURL     string `json:"source_url"`
	OutfitID      string `json:"outfit_id,omitempty"`
	CategoryHint  string `json:"category_hint,omitempty"`
	Stage         string `json:"stage"`
	RetriedAs     string `json:"retried_as,omitempty"`
	CreatedItemID string `json:"created_item_id,omitempty"`
	Pasted        bool   `json:"pasted,omitempty"`
	FailReason    string `json:"fail_reason,omitempty"`
	PhotoMissing  bool   `json:"photo_missing,omitempty"`
}

func MarshalImportLinkState(state ImportLinkState) ([]byte, error) {
	payload, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal import link state: %w", err)
	}

	return payload, nil
}

func UnmarshalImportLinkState(payload []byte) (ImportLinkState, error) {
	var state ImportLinkState
	if len(payload) == 0 {
		return state, nil
	}

	if err := json.Unmarshal(payload, &state); err != nil {
		return ImportLinkState{}, fmt.Errorf("failed to unmarshal import link state: %w", err)
	}

	return state, nil
}

type BuyCheckJob struct {
	JobID  uuid.UUID `json:"job_id"`
	WantID uuid.UUID `json:"want_id"`
}

type ItemFitJob struct {
	JobID   uuid.UUID `json:"job_id"`
	CheckID uuid.UUID `json:"check_id"`
}

type FitRulesJob struct {
	JobID    uuid.UUID `json:"job_id"`
	GuideID  uuid.UUID `json:"guide_id"`
	Category string    `json:"category"`
}

type ItemEmbedJob struct {
	JobID  uuid.UUID `json:"job_id"`
	ItemID uuid.UUID `json:"item_id"`
}

type ItemPhotoJob struct {
	JobID          uuid.UUID `json:"job_id"`
	ItemID         uuid.UUID `json:"item_id"`
	SourceImageKey string    `json:"source_image_key"`
	KeepBackground bool      `json:"keep_background,omitempty"`
	MakeCover      bool      `json:"make_cover,omitempty"`
}

type ItemPhotoState struct {
	ItemID            string `json:"item_id"`
	ItemName          string `json:"item_name"`
	SourceFilename    string `json:"source_filename"`
	SourceImageKey    string `json:"source_image_key"`
	SourceContentType string `json:"source_content_type"`
	KeepBackground    bool   `json:"keep_background,omitempty"`
	MakeCover         bool   `json:"make_cover,omitempty"`
	RetriedAs         string `json:"retried_as,omitempty"`
	FailReason        string `json:"fail_reason,omitempty"`
	ExistingPhotoURL  string `json:"existing_photo_url,omitempty"`
	BackgroundBatchID string `json:"background_batch_id,omitempty"`
}

type ItemPhotoResult struct {
	PhotoURL       string `json:"photo_url"`
	Cover          bool   `json:"cover,omitempty"`
	BackgroundKept bool   `json:"background_kept,omitempty"`
}

func MarshalItemPhotoState(state ItemPhotoState) ([]byte, error) {
	payload, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal item photo state: %w", err)
	}
	return payload, nil
}

func UnmarshalItemPhotoState(payload []byte) (ItemPhotoState, error) {
	var state ItemPhotoState
	if len(payload) == 0 {
		return state, nil
	}
	if err := json.Unmarshal(payload, &state); err != nil {
		return ItemPhotoState{}, fmt.Errorf("failed to unmarshal item photo state: %w", err)
	}
	return state, nil
}
