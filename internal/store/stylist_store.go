package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"

	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

type StylistStore struct {
	queries *db.Queries
}

func NewStylistStore(queries *db.Queries) *StylistStore {
	return &StylistStore{queries: queries}
}

func (s *StylistStore) CreateConversation(ctx context.Context, userID uuid.UUID, title string) (service.StylistConversation, error) {
	row, err := s.queries.CreateStylistConversation(ctx, db.CreateStylistConversationParams{UserID: userID, Title: title})
	if err != nil {
		return service.StylistConversation{}, fmt.Errorf("failed to create stylist conversation: %w", err)
	}
	return toStylistConversation(row), nil
}

func (s *StylistStore) GetConversation(ctx context.Context, userID, id uuid.UUID) (service.StylistConversation, error) {
	row, err := s.queries.GetStylistConversation(ctx, db.GetStylistConversationParams{ID: id, UserID: userID})
	if err != nil {
		return service.StylistConversation{}, fmt.Errorf("failed to get stylist conversation: %w", mapConversationErr(err))
	}
	return toStylistConversation(row), nil
}

func (s *StylistStore) LatestConversation(ctx context.Context, userID uuid.UUID) (service.StylistConversation, error) {
	row, err := s.queries.LatestStylistConversation(ctx, userID)
	if err != nil {
		return service.StylistConversation{}, fmt.Errorf("failed to get latest stylist conversation: %w", mapConversationErr(err))
	}
	return toStylistConversation(row), nil
}

func (s *StylistStore) ListConversations(ctx context.Context, in service.ListConversationsInput) ([]service.StylistConversation, error) {
	var pattern *string
	if q := strings.TrimSpace(in.Query); q != "" {
		pattern = toPtr(fmt.Sprintf("%%%s%%", likeEscaper.Replace(q)))
	}
	rows, err := s.queries.ListStylistConversations(ctx, db.ListStylistConversationsParams{
		UserID: in.UserID, Pattern: pattern, RowLimit: int32(in.Limit), //nolint:gosec // callers pass small page sizes
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list stylist conversations: %w", err)
	}
	out := make([]service.StylistConversation, 0, len(rows))
	for _, row := range rows {
		out = append(out, toStylistConversation(row))
	}
	return out, nil
}

func (s *StylistStore) RenameConversation(ctx context.Context, in service.RenameConversationInput) (service.StylistConversation, error) {
	row, err := s.queries.RenameStylistConversation(ctx, db.RenameStylistConversationParams{Title: in.Title, ID: in.ID, UserID: in.UserID})
	if err != nil {
		return service.StylistConversation{}, fmt.Errorf("failed to rename stylist conversation: %w", mapConversationErr(err))
	}
	return toStylistConversation(row), nil
}

func (s *StylistStore) DeleteConversation(ctx context.Context, userID, id uuid.UUID) error {
	n, err := s.queries.DeleteStylistConversation(ctx, db.DeleteStylistConversationParams{ID: id, UserID: userID})
	if err != nil {
		return fmt.Errorf("failed to delete stylist conversation: %w", err)
	}
	if n == 0 {
		return service.ErrConversationNotFound
	}
	return nil
}

func (s *StylistStore) AddMessage(ctx context.Context, in service.AddStylistMessageInput) (service.StylistMessage, error) {
	parts, err := json.Marshal(in.Parts)
	if err != nil {
		return service.StylistMessage{}, fmt.Errorf("failed to encode stylist message parts: %w", err)
	}
	row, err := s.queries.AddStylistMessage(ctx, db.AddStylistMessageParams{
		Role: string(in.Role), Parts: parts, ConversationID: in.ConversationID, UserID: in.UserID,
	})
	if err != nil {
		return service.StylistMessage{}, fmt.Errorf("failed to add stylist message: %w", mapConversationErr(err))
	}
	return toStylistMessage(row)
}

func (s *StylistStore) ListMessages(ctx context.Context, in service.ListStylistMessagesInput) ([]service.StylistMessage, error) {
	rows, err := s.queries.ListStylistMessages(ctx, db.ListStylistMessagesParams{
		ConversationID: in.ConversationID, UserID: in.UserID, RowLimit: int32(in.Limit), //nolint:gosec // callers pass small page sizes
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list stylist messages: %w", err)
	}
	out := make([]service.StylistMessage, 0, len(rows))
	for _, row := range rows {
		msg, err := toStylistMessage(row)
		if err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	return out, nil
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func toStylistConversation(row db.StylistConversation) service.StylistConversation {
	return service.StylistConversation{
		ID:        row.ID,
		Title:     row.Title,
		CreatedAt: timeFromTimestamptz(row.CreatedAt),
		UpdatedAt: timeFromTimestamptz(row.UpdatedAt),
	}
}

func toStylistMessage(row db.StylistMessage) (service.StylistMessage, error) {
	var parts []service.StylistPart
	if err := json.Unmarshal(row.Parts, &parts); err != nil {
		return service.StylistMessage{}, fmt.Errorf("failed to decode stylist message parts: %w", err)
	}
	return service.StylistMessage{
		ID:             row.ID,
		ConversationID: row.ConversationID,
		Role:           service.StylistRole(row.Role),
		Parts:          parts,
		CreatedAt:      timeFromTimestamptz(row.CreatedAt),
	}, nil
}

func mapConversationErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) || isRLSViolation(err) {
		return service.ErrConversationNotFound
	}
	return err
}
