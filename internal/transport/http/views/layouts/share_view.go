package layouts

import (
	"fmt"

	"github.com/gofrs/uuid/v5"
)

type ShareView struct {
	Token     string
	OwnerName string
	OutfitID  *uuid.UUID
}

func (v ShareView) Shared() bool { return v.Token != "" }

func (v ShareView) OutfitOnly() bool { return v.OutfitID != nil }

func (v ShareView) URL(path string) string {
	if !v.Shared() {
		return path
	}
	return fmt.Sprintf("/s/%s%s", v.Token, path)
}
