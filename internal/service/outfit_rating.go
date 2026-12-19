package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/ai"
)

const (
	outfitRatingVersion  = 2
	outfitRatingResource = "outfit"
)

var errUnknownOutfitRatingVersion = errors.New("unknown outfit rating version")

type OutfitRatingResult struct {
	V            int         `json:"v"`
	Score        int         `json:"score"`
	Feedback     string      `json:"feedback"`
	Strengths    []string    `json:"strengths"`
	Improvements []string    `json:"improvements"`
	ItemIDs      []uuid.UUID `json:"item_ids,omitempty"`
	PhotoCount   int         `json:"photo_count,omitempty"`
}

func newOutfitRatingResult(r ai.OutfitRating) OutfitRatingResult {
	return OutfitRatingResult{
		V:            1,
		Score:        r.Score,
		Feedback:     r.Feedback,
		Strengths:    r.Strengths,
		Improvements: r.Improvements,
	}
}

func decodeOutfitRatingResult(data []byte) (OutfitRatingResult, error) {
	var r OutfitRatingResult
	if err := json.Unmarshal(data, &r); err != nil {
		return OutfitRatingResult{}, fmt.Errorf("failed to decode outfit rating: %w", err)
	}
	// Ratings stored before versioning have no "v".
	if r.V == 0 {
		r.V = 1
	}
	if r.V != 1 && r.V != outfitRatingVersion {
		return OutfitRatingResult{}, fmt.Errorf("failed to decode outfit rating v%d: %w", r.V, errUnknownOutfitRatingVersion)
	}
	if strings.TrimSpace(r.Feedback) == "" || (r.V == outfitRatingVersion && len(r.ItemIDs) == 0) {
		return OutfitRatingResult{}, errors.New("failed to decode incomplete outfit rating")
	}
	return r, nil
}

type OutfitRatingActivity struct {
	OutfitID  uuid.UUID
	Name      string
	IsDraft   bool
	Status    string
	UpdatedAt time.Time
}

type OutfitRatingState struct {
	Attempt *JobSnapshot
	Rating  *OutfitRatingResult
}

func (s *OutfitService) OutfitRatingState(ctx context.Context, userID, outfitID uuid.UUID) (OutfitRatingState, error) {
	if err := s.checkRatingOutfitOwner(ctx, userID, outfitID); err != nil {
		return OutfitRatingState{}, err
	}
	attempt, err := s.jobs.GetCurrentOutfitRatingAttempt(ctx, userID, outfitID)
	if errors.Is(err, ErrNotFound) {
		return OutfitRatingState{}, nil
	}
	if err != nil {
		return OutfitRatingState{}, fmt.Errorf("failed to get current outfit rating attempt: %w", err)
	}
	if attempt.Status == JobStatusFailed && attempt.ErrorMessage == "" {
		attempt.ErrorMessage = outfitRateFailedMessage
	}
	results, err := s.jobs.ListCompletedOutfitRatings(ctx, userID, outfitID)
	if err != nil {
		return OutfitRatingState{}, fmt.Errorf("failed to list completed outfit ratings: %w", err)
	}
	out := OutfitRatingState{Attempt: &attempt}
	for _, job := range results {
		rating, err := decodeOutfitRatingResult(job.Result)
		if err == nil && rating.Feedback != "Unable to rate outfit" {
			out.Rating = &rating
			break
		}
	}
	return out, nil
}
