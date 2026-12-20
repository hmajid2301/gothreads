package service

import (
	"time"

	"github.com/gofrs/uuid/v5"
)

type ItemWear struct {
	ItemID uuid.UUID
	WornOn time.Time
}

type OutfitWear struct {
	OutfitID uuid.UUID
	WornOn   time.Time
}
