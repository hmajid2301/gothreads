package processors

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/jobpayloads"
	"gothreads/internal/service"
	storequeue "gothreads/internal/store/queue"
)

const TasteProfileRefreshUserKind = "taste_profile_refresh.user"

type TasteProfileFanOutInput struct {
	Users  ActiveUserLister
	Queue  UserJobEnqueuer
	Logger *slog.Logger
}

func NewTasteProfileFanOut(in TasteProfileFanOutInput) *UserFanOut {
	return &UserFanOut{
		Kind: TasteProfileRefreshUserKind, Users: in.Users, Queue: in.Queue, Logger: in.Logger,
		Options: storequeue.EnqueueOptions{Queue: "ai", MaxAttempts: 1, UniquePeriod: 24 * time.Hour},
	}
}

type TasteProfileRefresher interface {
	Refresh(ctx context.Context, force bool) (bool, error)
}

type TasteProfileRefresh struct {
	Svc    TasteProfileRefresher
	Logger *slog.Logger
}

func (p *TasteProfileRefresh) Process(ctx context.Context, _ json.RawMessage) error {
	refreshed, err := p.Svc.Refresh(ctx, false)
	if err != nil {
		return fmt.Errorf("failed to refresh taste profile: %w", err)
	}
	if refreshed {
		p.Logger.InfoContext(ctx, "refreshed taste profile")
		return nil
	}
	p.Logger.DebugContext(ctx, "taste profile unchanged")
	return nil
}

type TasteRefreshJobService interface {
	ProcessRefreshJob(ctx context.Context, jobID uuid.UUID) error
}

type TasteRefreshNow struct {
	Svc TasteRefreshJobService
}

func (p *TasteRefreshNow) Process(ctx context.Context, raw json.RawMessage) error {
	var payload jobpayloads.TasteRefreshJob
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("failed to unmarshal taste refresh payload: %w", err)
	}
	return p.Svc.ProcessRefreshJob(ctx, payload.JobID)
}

func (d *JobEnqueuer) EnqueueTasteRefresh(ctx context.Context, input service.EnqueueTasteRefreshInput) (service.JobSnapshot, error) {
	input.Job.Kind = service.TasteProfileRefreshJobKind
	return d.dispatch(ctx, dispatchInput{job: input.Job, args: func(jobID uuid.UUID) storequeue.EnqueueInput {
		return storequeue.EnqueueInput{
			Payload: jobpayloads.TasteRefreshJob{JobID: jobID},
			Options: storequeue.EnqueueOptions{Queue: "ai", MaxAttempts: 1},
		}
	}})
}
