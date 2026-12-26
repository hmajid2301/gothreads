package components

import (
	"fmt"
	"strings"

	"github.com/gofrs/uuid/v5"
)

// The UUIDv7 prefix is a timestamp shared by outfits made in the same minute, so use the random tail.
func OutfitCode(id uuid.UUID) string {
	hex := id.String()
	return fmt.Sprintf("OUT-%s", strings.ToUpper(hex[len(hex)-8:]))
}
