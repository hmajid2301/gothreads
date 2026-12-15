package handlers

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/gofrs/uuid/v5"
)

func safeReturnTo(raw string) (string, bool) {
	u, segments, ok := parseLocalPath(raw)
	if !ok {
		return "", false
	}
	if id, ok := outfitEditID(segments); ok && u.RawQuery == "" && !u.ForceQuery {
		return fmt.Sprintf("/outfits/%s/edit", id), true
	}
	if id, ok := itemEditID(segments); ok {
		query, err := url.ParseQuery(u.RawQuery)
		if err != nil || len(query) != 1 || len(query["return_to"]) != 1 {
			return "", false
		}
		inner, innerSegments, ok := parseLocalPath(query.Get("return_to"))
		if !ok || inner.RawQuery != "" || inner.ForceQuery {
			return "", false
		}
		outfitID, ok := outfitEditID(innerSegments)
		if !ok {
			return "", false
		}
		return fmt.Sprintf("/items/%s/edit?return_to=%s", id, url.QueryEscape(fmt.Sprintf("/outfits/%s/edit", outfitID))), true
	}
	return "", false
}

func safeOutfitReturnTo(raw string) (string, bool) {
	returnTo, ok := safeReturnTo(raw)
	if !ok || !strings.HasPrefix(returnTo, "/outfits/") {
		return "", false
	}
	return returnTo, true
}

func parseLocalPath(raw string) (*url.URL, []string, bool) {
	if raw == "" || strings.ContainsAny(raw, `\#`) {
		return nil, nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" || u.RawPath != "" {
		return nil, nil, false
	}
	segments := strings.Split(u.Path, "/")
	if len(segments) < 2 || segments[0] != "" {
		return nil, nil, false
	}
	return u, segments[1:], true
}

func outfitEditID(segments []string) (uuid.UUID, bool) {
	if len(segments) != 3 || segments[0] != "outfits" || segments[2] != "edit" {
		return uuid.Nil, false
	}
	return parseCanonicalUUID(segments[1])
}

func itemEditID(segments []string) (uuid.UUID, bool) {
	if len(segments) != 3 || segments[0] != "items" || segments[2] != "edit" {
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
