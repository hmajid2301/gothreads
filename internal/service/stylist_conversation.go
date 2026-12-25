package service

import (
	"context"
	"errors"
	"time"

	"github.com/gofrs/uuid/v5"
)

var ErrConversationNotFound = errors.New("conversation not found")

type StylistRole string

const (
	StylistRoleUser      StylistRole = "user"
	StylistRoleAssistant StylistRole = "assistant"
)

type StylistPartKind string

const (
	StylistPartProse  StylistPartKind = "prose"
	StylistPartOutfit StylistPartKind = "outfit"
)

type StylistPart struct {
	Kind    StylistPartKind `json:"kind"`
	Text    string          `json:"text,omitempty"`
	ItemIDs []uuid.UUID     `json:"item_ids,omitempty"`
}

type StylistMessage struct {
	ID             uuid.UUID
	ConversationID uuid.UUID
	Role           StylistRole
	Parts          []StylistPart
	CreatedAt      time.Time
}

type StylistConversation struct {
	ID        uuid.UUID
	Title     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type ListConversationsInput struct {
	UserID uuid.UUID
	Query  string
	Limit  int
}

type RenameConversationInput struct {
	UserID uuid.UUID
	ID     uuid.UUID
	Title  string
}

type AddStylistMessageInput struct {
	UserID         uuid.UUID
	ConversationID uuid.UUID
	Role           StylistRole
	Parts          []StylistPart
}

type ListStylistMessagesInput struct {
	UserID         uuid.UUID
	ConversationID uuid.UUID
	Limit          int
}

type StylistStore interface {
	CreateConversation(ctx context.Context, userID uuid.UUID, title string) (StylistConversation, error)
	GetConversation(ctx context.Context, userID, id uuid.UUID) (StylistConversation, error)
	LatestConversation(ctx context.Context, userID uuid.UUID) (StylistConversation, error)
	ListConversations(ctx context.Context, in ListConversationsInput) ([]StylistConversation, error)
	RenameConversation(ctx context.Context, in RenameConversationInput) (StylistConversation, error)
	DeleteConversation(ctx context.Context, userID, id uuid.UUID) error
	AddMessage(ctx context.Context, in AddStylistMessageInput) (StylistMessage, error)
	ListMessages(ctx context.Context, in ListStylistMessagesInput) ([]StylistMessage, error)
}
