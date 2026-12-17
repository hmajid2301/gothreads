package handlers

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"gothreads/internal/telemetry"
)

const healthCheckTimeout = 2 * time.Second

type DBPinger interface {
	Ping(ctx context.Context) error
}

type BacklogReader interface {
	Backlog(ctx context.Context) ([]telemetry.QueueBacklog, error)
}

type NewHealthHandlerInput struct {
	Logger  *slog.Logger
	DB      DBPinger
	Backlog BacklogReader
	Build   HealthBuild
}

type HealthBuild struct {
	Version string
	Commit  string
	Date    string
}

type HealthHandler struct {
	logger  *slog.Logger
	db      DBPinger
	backlog BacklogReader
	build   HealthBuild
}

func NewHealthHandler(in NewHealthHandlerInput) *HealthHandler {
	return &HealthHandler{logger: in.Logger, db: in.DB, backlog: in.Backlog, build: in.Build}
}

type healthQueue struct {
	Available        int64   `json:"available"`
	Running          int64   `json:"running"`
	Retryable        int64   `json:"retryable"`
	Scheduled        int64   `json:"scheduled"`
	OldestAvailableS float64 `json:"oldest_available_seconds"`
}

type healthResponse struct {
	Status   string                 `json:"status"`
	Version  string                 `json:"version"`
	Commit   string                 `json:"commit"`
	Date     string                 `json:"date"`
	Database string                 `json:"database"`
	Queues   map[string]healthQueue `json:"queues,omitempty"`
}

func (h *HealthHandler) Health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), healthCheckTimeout)
	defer cancel()

	resp := healthResponse{Status: "ok", Version: h.build.Version, Commit: h.build.Commit, Date: h.build.Date, Database: "ok"}
	status := http.StatusOK
	if err := h.db.Ping(ctx); err != nil {
		h.logger.ErrorContext(ctx, "health check failed to ping database", slog.Any("error", err))
		resp.Status, resp.Database = "unavailable", "unavailable"
		status = http.StatusServiceUnavailable
	} else if backlog, err := h.backlog.Backlog(ctx); err != nil {
		h.logger.WarnContext(ctx, "health check failed to read river backlog", slog.Any("error", err))
	} else {
		resp.Queues = queueSummary(backlog)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		h.logger.ErrorContext(ctx, "failed to encode health response", slog.Any("error", err))
	}
}

func queueSummary(backlog []telemetry.QueueBacklog) map[string]healthQueue {
	out := map[string]healthQueue{}
	for _, b := range backlog {
		q := out[b.Queue]
		switch b.State {
		case "available":
			q.Available = b.Jobs
			q.OldestAvailableS = b.OldestSeconds
		case "running":
			q.Running = b.Jobs
		case "retryable":
			q.Retryable = b.Jobs
		case "scheduled":
			q.Scheduled = b.Jobs
		}
		out[b.Queue] = q
	}
	return out
}
