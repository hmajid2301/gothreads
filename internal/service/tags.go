package service

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	MaxTags   = 8
	MaxTagLen = 24
)

var SuggestedTags = []string{"casual", "business casual", "date night", "formal", "athletic", "weekend", "travel"}

func NormalizeTags(raw []string) ([]string, error) {
	var out []string
	for _, r := range raw {
		tag := strings.ToLower(strings.Join(strings.Fields(r), " "))
		if tag == "" || slices.Contains(out, tag) {
			continue
		}
		if utf8.RuneCountInString(tag) > MaxTagLen {
			return nil, fmt.Errorf("failed to normalize tags: tag %q is longer than %d characters: %w", tag, MaxTagLen, ErrInvalidOutfit)
		}
		out = append(out, tag)
	}
	if len(out) > MaxTags {
		return nil, fmt.Errorf("failed to normalize tags: more than %d tags: %w", MaxTags, ErrInvalidOutfit)
	}
	return out, nil
}
