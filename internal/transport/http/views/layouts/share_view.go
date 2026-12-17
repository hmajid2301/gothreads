package layouts

import (
	"strings"

	"github.com/gofrs/uuid/v5"
)

type ShareView struct {
	Token     string
	OwnerName string
	OutfitID  *uuid.UUID
	ShowSizes bool
}

func OwnerLabel(name string) string {
	name = strings.TrimSpace(name)
	if strings.Contains(name, "@") {
		return ""
	}
	return name
}
