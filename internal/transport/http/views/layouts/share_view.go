package layouts

import "github.com/gofrs/uuid/v5"

type ShareView struct {
	Token     string
	OwnerName string
	OutfitID  *uuid.UUID
	ShowSizes bool
}
