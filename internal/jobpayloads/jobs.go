package jobpayloads

import (
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"
)

type AnalyzeUploadJob struct {
	JobID             uuid.UUID `json:"job_id"`
	SourceImageKey    string    `json:"source_image_key"`
	SourceContentType string    `json:"source_content_type,omitempty"`
	SourceFilename    string    `json:"source_filename,omitempty"`
	KeepBackground    bool      `json:"keep_background,omitempty"`
}

type OutfitSuggestJob struct {
	JobID    uuid.UUID `json:"job_id"`
	Tags     []string  `json:"tags"`
	Occasion string    `json:"occasion,omitempty"`
}

func (j OutfitSuggestJob) AllTags() []string {
	if len(j.Tags) == 0 && j.Occasion != "" {
		return []string{j.Occasion}
	}
	return j.Tags
}

type OutfitSuggestState struct {
	Tags []string `json:"tags"`
}

type TripSuggestJob struct {
	JobID uuid.UUID `json:"job_id"`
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

type AccountPurgeStorageJob struct {
	UserID uuid.UUID `json:"user_id"`
}
