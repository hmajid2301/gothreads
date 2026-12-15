package handlers

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/gofrs/uuid/v5"
)

func safeReturnTo(raw string) (string, bool) {
	if raw == "" || strings.ContainsAny(raw, `\#`) {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" || u.RawPath != "" {
		return "", false
	}
	segments := strings.Split(u.Path, "/")
	if len(segments) < 2 || segments[0] != "" {
		return "", false
	}
	if id, ok := outfitEditID(segments[1:]); ok && u.RawQuery == "" && !u.ForceQuery {
		return fmt.Sprintf("/outfits/%s/edit", id), true
	}
	return "", false
}

func outfitEditID(segments []string) (uuid.UUID, bool) {
	if len(segments) != 3 || segments[0] != "outfits" || segments[2] != "edit" {
		return uuid.Nil, false
	}
	return parseCanonicalUUID(segments[1])
}

// uuid.FromString also accepts braced, urn and unhyphenated forms; only the canonical form is allowed here.
func parseCanonicalUUID(s string) (uuid.UUID, bool) {
	id, err := uuid.FromString(s)
	if err != nil || !strings.EqualFold(id.String(), s) {
		return uuid.Nil, false
	}
	return id, true
}
