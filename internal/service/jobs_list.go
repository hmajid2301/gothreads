package service

import (
	"context"
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gothreads/internal/store/db"
)

type JobListRow struct {
	ID           uuid.UUID
	UserID       uuid.UUID
	Kind         string
	Label        string
	Status       string
	RiverJobID   pgtype.Int8
	Payload      []byte
	Result       []byte
	ErrorMessage string
	ResourceID   uuid.NullUUID
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (s *OutfitService) ListRecentJobsByKind(ctx context.Context, userID uuid.UUID, kind string, limit int32) ([]JobListRow, error) {
	if limit <= 0 {
		limit = 10
	}

	rows, err := s.jobs.ListRecentJobsByKind(ctx, db.ListRecentJobsByKindParams{UserID: userID, Kind: kind, Limit: limit})
	if err != nil {
		return nil, fmt.Errorf("failed to list jobs by kind %q: %w", kind, err)
	}

	out := make([]JobListRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, JobListRow{
			ID:           row.ID,
			UserID:       row.UserID,
			Kind:         row.Kind,
			Label:        row.Label,
			Status:       string(row.Status),
			RiverJobID:   row.RiverJobID,
			Payload:      row.Payload,
			Result:       row.Result,
			ErrorMessage: row.ErrorMessage.String,
			ResourceID:   row.ResourceID,
			CreatedAt:    row.CreatedAt.Time,
			UpdatedAt:    row.UpdatedAt.Time,
		})
	}

	return out, nil
}
