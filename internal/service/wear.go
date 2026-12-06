package service

import (
	"time"

	"github.com/gofrs/uuid/v5"
)

// WearSource records how a wear event was logged.
type WearSource string

const (
	WearSourceManual   WearSource = "manual"
	WearSourceCalendar WearSource = "calendar"
)

// WearEvent is one append-only, item-level wear record. Wear history is the
// source of truth; Item.WearCount is a cached derivative of it.
type WearEvent struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	ItemID    uuid.UUID
	WornOn    time.Time
	Source    WearSource
	Notes     string
	CreatedAt time.Time
}

type CreateWearEventInput struct {
	ItemID uuid.UUID
	WornOn time.Time
	Source WearSource
	Notes  string
}
