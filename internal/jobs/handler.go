package jobs

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	storequeue "gothreads/internal/store/queue"
)

type JobProcessor interface {
	Process(ctx context.Context, payload json.RawMessage) error
}

type JobHandler struct {
	processors map[string]JobProcessor
	system     map[string]bool
}

func NewJobHandler() *JobHandler {
	return &JobHandler{
		processors: make(map[string]JobProcessor),
		system:     make(map[string]bool),
	}
}

func (h *JobHandler) Register(kind string, processor JobProcessor) {
	if _, exists := h.processors[kind]; exists {
		panic(fmt.Sprintf("jobs: processor already registered for kind %q", kind))
	}
	h.processors[kind] = processor
}

func (h *JobHandler) RegisterSystem(kind string, processor JobProcessor) {
	h.Register(kind, processor)
	h.system[kind] = true
}

func (h *JobHandler) Work(ctx context.Context, args storequeue.JobArgs) error {
	processor, ok := h.processors[args.JobKind]
	if !ok {
		return fmt.Errorf("failed to find processor for job kind %q", args.JobKind)
	}

	jobCtx := ctx
	if !h.system[args.JobKind] {
		var err error
		jobCtx, err = contextWithJobUser(ctx, args.UserID)
		if err != nil {
			return fmt.Errorf("failed to set job auth context: %w", err)
		}
	}

	if err := processor.Process(jobCtx, args.Payload); err != nil {
		return fmt.Errorf("failed to process job kind %q: %w", args.JobKind, err)
	}

	return nil
}

func contextWithJobUser(ctx context.Context, userID string) (context.Context, error) {
	if userID == "" {
		return nil, fmt.Errorf("failed to get job user ID: value is empty")
	}

	parsedUserID, err := uuid.FromString(userID)
	if err != nil {
		return nil, fmt.Errorf("failed to parse job user ID %q: %w", userID, err)
	}

	return identity.SetInContext(ctx, identity.User{UserID: parsedUserID, IsAuthenticated: true}), nil
}
