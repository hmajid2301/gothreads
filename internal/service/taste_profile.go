package service

import (
	"context"
	"errors"
	"time"
)

type TasteProfile struct {
	Summary        string
	PendingSummary string
	Facts          TasteFacts
	SignalCount    int
	GeneratedAt    *time.Time
	EditedAt       *time.Time
}

type TasteSignalStats struct {
	Count    int
	LatestAt *time.Time
}

type SaveGeneratedTasteInput struct {
	Summary     string
	Facts       TasteFacts
	SignalCount int
	LatestAt    time.Time
}

var ErrTasteSignalsForgotten = errors.New("taste signals were forgotten")

type TasteProfileStore interface {
	GetTasteProfile(ctx context.Context) (TasteProfile, error)
	GetTasteSignalStats(ctx context.Context) (TasteSignalStats, error)
	ListTasteSignalData(ctx context.Context) (TasteSignalData, error)
	SaveGeneratedTasteProfile(ctx context.Context, in SaveGeneratedTasteInput) (TasteProfile, error)
	SaveTasteSummary(ctx context.Context, summary string) (TasteProfile, error)
	AcceptPendingTasteSummary(ctx context.Context) (bool, error)
	DismissPendingTasteSummary(ctx context.Context) (bool, error)
	ForgetTaste(ctx context.Context) error
}
