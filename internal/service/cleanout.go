package service

import (
	"context"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	CleanoutKeep   = "keep"
	CleanoutSell   = "sell"
	CleanoutDonate = "donate"
	CleanoutRepair = "repair"
	CleanoutSkip   = "skip"

	CleanoutNotWornMonths = 6
)

var CleanoutDecisions = []string{CleanoutKeep, CleanoutSell, CleanoutDonate, CleanoutRepair, CleanoutSkip}

type CleanoutScope struct {
	Category      string `json:"category,omitempty"`
	NotWornMonths int    `json:"not_worn_months,omitempty"`
}

type CleanoutDecision struct {
	ItemID    uuid.UUID
	Decision  string
	DecidedAt time.Time
}

type CleanoutSession struct {
	ID        uuid.UUID
	Scope     CleanoutScope
	StartedAt time.Time
	Decisions []CleanoutDecision
}

type CleanoutDecisionInput struct {
	SessionID uuid.UUID
	ItemID    uuid.UUID
	Decision  string
}

type CleanoutStore interface {
	OpenCleanoutSession(ctx context.Context) (CleanoutSession, error)
	CreateCleanoutSession(ctx context.Context, scope CleanoutScope) (CleanoutSession, error)
	UpsertCleanoutDecision(ctx context.Context, in CleanoutDecisionInput) error
	UndoCleanoutDecision(ctx context.Context, sessionID uuid.UUID) (uuid.UUID, error)
	DiscardCleanoutSession(ctx context.Context, sessionID uuid.UUID) error
}
