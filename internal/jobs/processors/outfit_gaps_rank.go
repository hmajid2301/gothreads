package processors

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

type OutfitGapsRankService interface {
	ProcessRanking(ctx context.Context, jobID uuid.UUID) error
}

type OutfitGapsRank struct {
	Svc OutfitGapsRankService
}

func (p *OutfitGapsRank) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.OutfitGapsRankJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal outfit gaps rank payload: %w", err)
	}
	return p.Svc.ProcessRanking(ctx, payload.JobID)
}

func (d *JobEnqueuer) EnqueueGapRanking(ctx context.Context, input service.EnqueueGapRankingInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.OutfitGapsRankJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.OutfitGapsRankJob{JobID: jobID},
			Options: storequeue.EnqueueOptions{
				Queue:       "ai",
				MaxAttempts: 1,
			},
		}
	}})
}
