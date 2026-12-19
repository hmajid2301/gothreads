package service

import (
	"encoding/json"
	"errors"
	"fmt"

	"gothreads/internal/service/ai"
)

const outfitRatingVersion = 1

var errUnknownOutfitRatingVersion = errors.New("unknown outfit rating version")

type OutfitRatingResult struct {
	V            int      `json:"v"`
	Score        int      `json:"score"`
	Feedback     string   `json:"feedback"`
	Strengths    []string `json:"strengths"`
	Improvements []string `json:"improvements"`
}

func newOutfitRatingResult(r ai.OutfitRating) OutfitRatingResult {
	return OutfitRatingResult{
		V:            outfitRatingVersion,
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
		r.V = outfitRatingVersion
	}
	if r.V != outfitRatingVersion {
		return OutfitRatingResult{}, fmt.Errorf("failed to decode outfit rating v%d: %w", r.V, errUnknownOutfitRatingVersion)
	}
	return r, nil
}
