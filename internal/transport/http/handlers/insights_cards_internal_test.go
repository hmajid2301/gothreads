package handlers

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnitSafeNext(t *testing.T) {
	t.Parallel()

	tests := []struct {
		raw    string
		wantOK bool
	}{
		{raw: "/outfits/new?items=0193c0de-0000-7000-8000-000000000001", wantOK: true},
		{raw: "/calendar?date=2026-12-31", wantOK: true},
		{raw: "/wardrobe", wantOK: true},
		{raw: ""},
		{raw: "calendar"},
		{raw: "//evil.example/x"},
		{raw: "///evil.com"},
		{raw: "////evil.com"},
		{raw: "/calendar//evil.com", wantOK: true},
		{raw: "https://evil.example/x"},
		{raw: "/\\evil.example"},
		{raw: "javascript:alert(1)"},
		{raw: "/calendar#top"},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			t.Parallel()

			got, ok := safeNext(tt.raw)

			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.Equal(t, tt.raw, got)
			}
		})
	}
}
