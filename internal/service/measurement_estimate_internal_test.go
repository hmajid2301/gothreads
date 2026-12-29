package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnitUKShoeFor(t *testing.T) {
	t.Parallel()

	sizes := map[string]ShoeSizes{
		"6":   {EU: "39", US: "7"},
		"6.5": {EU: "40", US: "7.5"},
		"7":   {EU: "40", US: "8"},
		"9":   {EU: "43", US: "11"},
		"10":  {EU: "44.5", US: "11"},
	}
	eu := func(s ShoeSizes) string { return s.EU }
	us := func(s ShoeSizes) string { return s.US }

	tests := []struct {
		name   string
		value  string
		pick   func(ShoeSizes) string
		want   string
		wantOK bool
	}{
		{name: "unique EU size", value: "39", pick: eu, want: "6", wantOK: true},
		{name: "shared EU size takes the smaller UK size", value: "40", pick: eu, want: "6.5", wantOK: true},
		{name: "shared US size compares UK sizes as numbers", value: "11", pick: us, want: "9", wantOK: true},
		{name: "unknown size", value: "52", pick: eu},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for range 20 {
				got, ok := ukShoeFor(sizes, tt.value, tt.pick)

				assert.Equal(t, tt.wantOK, ok)
				assert.Equal(t, tt.want, got)
			}
		})
	}
}
