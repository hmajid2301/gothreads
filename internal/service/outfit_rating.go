package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service/ai"
	"gothreads/internal/store/db"
)

const (
	outfitRatingVersion  = 2
	outfitRatingResource = "outfit"
)

var (
	errUnknownOutfitRatingVersion = errors.New("unknown outfit rating version")
	ErrInvalidOutfitRating        = errors.New("outfit rating must be between 0 and 10")
)

const (
	minOutfitRating = 0
	maxOutfitRating = 10
)

type SetManualRatingInput struct {
	OutfitID uuid.UUID
	Score    *int
}

type OutfitRatingResult struct {
	V            int         `json:"v"`
	Score        int         `json:"score"`
	Feedback     string      `json:"feedback"`
	Strengths    []string    `json:"strengths"`
	Improvements []string    `json:"improvements"`
	ItemIDs      []uuid.UUID `json:"item_ids,omitempty"`
	PhotoCount   int            `json:"photo_count,omitempty"`
	Harmony      *OutfitHarmony `json:"harmony,omitempty"`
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
		if rating, ok := usableOutfitRating(job.Result); ok {
			out.Rating = &rating
			break
		}
	}
	return out, nil
}

func usableOutfitRating(result []byte) (OutfitRatingResult, bool) {
	rating, err := decodeOutfitRatingResult(result)
	if err != nil || rating.Feedback == "Unable to rate outfit" {
		return OutfitRatingResult{}, false
	}
	return rating, rating.Score >= minOutfitRating && rating.Score <= maxOutfitRating
}

func (s *OutfitService) SetManualRating(ctx context.Context, in SetManualRatingInput) error {
	params := db.SetOutfitManualRatingParams{OutfitID: in.OutfitID, Owner: identity.GetFromContext(ctx).UserID}
	if in.Score != nil {
		if *in.Score < minOutfitRating || *in.Score > maxOutfitRating {
			return ErrInvalidOutfitRating
		}
		score := int16(*in.Score)
		params.Score = &score
	}
	n, err := s.queries.SetOutfitManualRating(ctx, params)
	if err != nil {
		return fmt.Errorf("failed to set outfit manual rating: %w", err)
	}
	if n == 0 {
		return ErrOutfitNotFound
	}
	return nil
}

func (s *OutfitService) attachOutfitRatings(ctx context.Context, outfits []Outfit) error {
	if s.jobs == nil || len(outfits) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(outfits))
	for i, o := range outfits {
		ids[i] = o.ID
	}
	jobs, err := s.jobs.ListCompletedRatingsForOutfits(ctx, identity.GetFromContext(ctx).UserID, ids)
	if err != nil {
		return fmt.Errorf("failed to list outfit ratings: %w", err)
	}
	scores := make(map[uuid.UUID]int, len(outfits))
	for _, job := range jobs {
		if _, seen := scores[job.ResourceID]; seen {
			continue
		}
		if rating, ok := usableOutfitRating(job.Result); ok {
			scores[job.ResourceID] = rating.Score
		}
	}
	for i := range outfits {
		if score, ok := scores[outfits[i].ID]; ok {
			outfits[i].AIRatingScore = &score
		}
	}
	return nil
}
