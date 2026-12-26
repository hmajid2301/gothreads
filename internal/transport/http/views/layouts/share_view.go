package layouts

import (
	"strings"

	"github.com/gofrs/uuid/v5"
)

type ShareView struct {
	Token        string
	OwnerName    string
	OutfitID     *uuid.UUID
	CollectionID *uuid.UUID
	ShowSizes    bool
	URL          string
	BaseURL      string
}

func OwnerLabel(name string) string {
	name = strings.TrimSpace(name)
	if strings.Contains(name, "@") {
		return ""
	}
	return name
}

func (v ShareView) Kind() string {
	if v.CollectionID != nil {
		return "collection"
	}
	return "outfit"
}
