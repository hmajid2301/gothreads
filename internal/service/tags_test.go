package service_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitNormalizeTags(t *testing.T) {
	t.Parallel()

	nine := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}

	tests := []struct {
		name    string
		raw     []string
		want    []string
		wantErr bool
	}{
		{name: "nil stays nil", raw: nil, want: nil},
		{name: "trims, lowercases, collapses spaces and dedupes in order", raw: []string{" Work ", "work", "WORK", "", "rainy  day"}, want: []string{"work", "rainy day"}},
		{name: "only blanks", raw: []string{" ", ""}, want: nil},
		{name: "eight is the limit", raw: nine[:8], want: nine[:8]},
		{name: "nine is too many", raw: nine, wantErr: true},
		{name: "duplicates do not count towards the limit", raw: append(append([]string{}, nine[:8]...), "A", "b"), want: nine[:8]},
		{name: "24 runes is fine", raw: []string{strings.Repeat("é", 24)}, want: []string{strings.Repeat("é", 24)}},
		{name: "25 runes is too long", raw: []string{strings.Repeat("a", 25)}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := service.NormalizeTags(tt.raw)
			if tt.wantErr {
				require.ErrorIs(t, err, service.ErrInvalidOutfit)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
