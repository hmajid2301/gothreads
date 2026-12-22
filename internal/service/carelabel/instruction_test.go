package carelabel

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitNormalize(t *testing.T) {
	thirty, tooHot := 30, 999
	for _, tt := range []struct {
		name    string
		in      Instruction
		want    Instruction
		invalid bool
	}{
		{name: "explicit maximum", in: Instruction{Kind: "machine_wash", Text: " Wash inside out at max 30°C ", MaxTempC: &thirty}, want: Instruction{Kind: "machine_wash", Text: "Wash inside out at max 30°C", MaxTempC: &thirty}},
		{name: "combined drying", in: Instruction{Kind: "dry_flat", Text: "Dry flat in shade", Shade: true}, want: Instruction{Kind: "dry_flat", Text: "Dry flat in shade", Shade: true}},
		{name: "unknown directive text", in: Instruction{Kind: "other", Text: "Close zips"}, want: Instruction{Kind: "other", Text: "Close zips"}},
		{name: "leather specialist", in: Instruction{Kind: "leather_specialist", Text: "Leather specialist clean only"}, want: Instruction{Kind: "leather_specialist", Text: "Leather specialist clean only"}},
		{name: "unknown kind", in: Instruction{Kind: "guess", Text: "Do not wash"}, invalid: true},
		{name: "blank", in: Instruction{Kind: "iron", Text: " "}, invalid: true},
		{name: "implausible maximum", in: Instruction{Kind: "machine_wash", Text: "Hot wash", MaxTempC: &tooHot}, invalid: true},
		{name: "incompatible modifier", in: Instruction{Kind: "do_not_tumble_dry", Text: "Do not tumble dry", Heat: "low"}, invalid: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Normalize([]Instruction{tt.in})

			if tt.invalid {
				require.ErrorIs(t, err, ErrInvalid)
				return
			}
			require.NoError(t, err)
			require.Equal(t, []Instruction{tt.want}, got)
		})
	}
}
